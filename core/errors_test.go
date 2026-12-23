package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// captureLog points ZLog at a buffer at trace level for one test, with
// NotifyUI recording what the interface was given.
func captureLog(t *testing.T) (*bytes.Buffer, *[]string) {
	t.Helper()
	var buf bytes.Buffer
	var notified []string
	origLog, origNotify, origLevel := ZLog, NotifyUI, zerolog.GlobalLevel()
	t.Cleanup(func() { ZLog, NotifyUI = origLog, origNotify; zerolog.SetGlobalLevel(origLevel) })
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	ZLog = zerolog.New(&buf)
	NotifyUI = func(level, message string) { notified = append(notified, level+"|"+message) }
	return &buf, &notified
}

// logLines decodes the JSON lines in buf.
func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for raw := range strings.SplitSeq(strings.TrimSpace(buf.String()), "\n") {
		if raw == "" {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(raw), &line); err != nil {
			t.Fatalf("log line is not JSON: %s", raw)
		}
		lines = append(lines, line)
	}
	return lines
}

func TestOpErrorIsLoggedAsAnObjectWithItsFieldsAndCause(t *testing.T) {
	buf, _ := captureLog(t)
	cause := errors.New("exit status 1")
	opErr := &OpError{Op: "compose up", Instance: "stg3b", Cmd: "docker compose up -d", ExitCode: 1, Output: "no space left", Err: cause}
	ZLog.Error().Err(ToError("starting stg3b: %w", opErr)).Msg("Failed to start the instance")

	field, ok := logLines(t, buf)[0]["error"].(map[string]any)
	if !ok {
		t.Fatalf("error field is not an object: %s", buf)
	}
	want := map[string]any{
		"message": "starting stg3b: compose up failed for stg3b: exit status 1",
		"op":      "compose up", "instance": "stg3b", "cmd": "docker compose up -d",
		"exit_code": float64(1), "output": "no space left", "cause": "exit status 1",
	}
	for k, v := range want {
		if field[k] != v {
			t.Errorf("error.%s = %v, want %v", k, field[k], v)
		}
	}
	if !errors.Is(opErr, cause) {
		t.Error("OpError does not unwrap to its cause")
	}
}

func TestPlainErrorIsLoggedAsItsText(t *testing.T) {
	buf, _ := captureLog(t)
	ZLog.Warn().Err(errors.New("disk full")).Msg("x")
	if got := logLines(t, buf)[0]["error"]; got != "disk full" {
		t.Errorf("error field = %#v, want the plain string", got)
	}
}

func TestCommandErrorRedactsAndKeepsTheHeadAndTail(t *testing.T) {
	var out strings.Builder
	for n := range OpErrorHeadLines + OpErrorTailLines + 5 {
		out.WriteString(ToSprintf("line %d\n", n))
	}
	out.WriteString("POSTGRES_PASSWORD=hunter2 rejected\n")
	opErr := NewCommandError("compose up", "stg3b", []string{"docker", "run", "-e", "DB_PASSWORD=hunter2", "busybox"}, []byte(out.String()), errors.New("exit status 3"))
	if strings.Contains(opErr.Cmd+opErr.Output, "hunter2") {
		t.Errorf("secret left in the error: cmd %q output %q", opErr.Cmd, opErr.Output)
	}
	// the head, one "lines omitted" line, the tail
	if got := strings.Count(opErr.Output, "\n") + 1; got != OpErrorHeadLines+1+OpErrorTailLines {
		t.Errorf("output keeps %d lines, want %d", got, OpErrorHeadLines+1+OpErrorTailLines)
	}
	if !strings.HasPrefix(opErr.Output, "line 0\n") || !strings.Contains(opErr.Output, "\u2026 6 lines \u2026") || !strings.HasSuffix(opErr.Output, "rejected") {
		t.Errorf("the head, the omitted-lines line or the tail is missing: %q", opErr.Output)
	}
	if ExitCodeOf(opErr) != 3 {
		t.Errorf("exit code = %d, want 3", ExitCodeOf(opErr))
	}
}

func TestFatalKeepsItsCause(t *testing.T) {
	captureLog(t)
	sentinel := errors.New("lock held")
	opErr := &OpError{Op: "compose down", ExitCode: 2, Err: sentinel}
	var err error
	func() {
		defer func() { err = FatalToError(recover()) }()
		LogFatal(ToError("stopping: %w", opErr), "Failed to stop %s", "stg3b")
	}()
	if err == nil {
		t.Fatal("logFatal did not raise a fatal")
	}
	if !errors.Is(err, sentinel) {
		t.Errorf("errors.Is lost the cause through the fatal: %v", err)
	}
	if got, ok := errors.AsType[*OpError](err); !ok || got.ExitCode != 2 {
		t.Errorf("errors.As lost the OpError through the fatal: %v", err)
	}
	if err.Error() != "Failed to stop stg3b: stopping: compose down failed: lock held" {
		t.Errorf("fatal text = %q", err.Error())
	}
}

// LogFatal writes the log line the way the other helpers' lines are
// written: a secret in the message or the cause is not in the log.
func TestLogFatalRedactsTheLog(t *testing.T) {
	buf, _ := captureLog(t)
	func() {
		defer func() { _ = recover() }()
		LogFatal(errors.New("login failed with PASSWORD=FATALfake01"), "Could not sign in with token=FATALfake02")
	}()
	if out := buf.String(); strings.Contains(out, "FATALfake") {
		t.Errorf("a secret reached the log: %s", out)
	}
}

// What LogFatal shows the interface and raises is redacted as the log is,
// while the cause stays whole for errors.Is and As.
func TestLogFatalRedactsTheInterfaceAndTheFatalText(t *testing.T) {
	_, notified := captureLog(t)
	cause := errors.New("login failed with PASSWORD=FATALfake01")
	var err error
	func() {
		defer func() { err = FatalToError(recover()) }()
		LogFatal(cause, "Could not sign in with token=FATALfake02")
	}()
	if err == nil {
		t.Fatal("LogFatal did not raise a fatal")
	}
	if strings.Contains(err.Error(), "FATALfake") {
		t.Errorf("a secret is in the fatal text: %s", err.Error())
	}
	if shown := strings.Join(*notified, "\n"); strings.Contains(shown, "FATALfake") {
		t.Errorf("a secret reached the interface: %s", shown)
	}
	if !errors.Is(err, cause) {
		t.Error("the cause is not kept")
	}
	LogWarn(errors.New("PASSWORD=WARNfake03"), "warn")
	if shown := strings.Join(*notified, "\n"); strings.Contains(shown, "WARNfake") {
		t.Errorf("a secret in a warning's cause reached the interface: %s", shown)
	}
}

func TestHelpersNotifyTheInterfaceOncePerLineAtItsLevel(t *testing.T) {
	buf, notified := captureLog(t)
	LogDebug("debug %d", 1)
	LogInfo("info")
	LogWarn(errors.New("why"), "warn")
	LogWarn(nil, "warn without error")
	func() {
		defer func() { _ = recover() }()
		LogFatal(errors.New("cause"), "fatal")
	}()
	want := []string{"debug|debug 1", "info|info", "warn|warn: why", "warn|warn without error", "error|fatal: cause"}
	if strings.Join(*notified, "\n") != strings.Join(want, "\n") {
		t.Errorf("notified:\n%s\nwant:\n%s", strings.Join(*notified, "\n"), strings.Join(want, "\n"))
	}
	lines := logLines(t, buf)
	if len(lines) != len(want) {
		t.Fatalf("%d log lines, want %d", len(lines), len(want))
	}
	if lines[2]["message"] != "warn" || lines[2]["error"] != "why" {
		t.Errorf("the error belongs in the error field, not the message: %v", lines[2])
	}

	// a level that is not written is not shown either
	*notified = nil
	zerolog.SetGlobalLevel(zerolog.InfoLevel)
	LogDebug("hidden")
	if len(*notified) != 0 {
		t.Errorf("a disabled line reached the interface: %v", *notified)
	}
}

func TestConsoleShowsTheErrorMessage(t *testing.T) {
	var buf bytes.Buffer
	console := NewConsoleWriter(&buf)
	console.NoColor = true
	logger := zerolog.New(console)
	logger.Error().Err(&OpError{Op: "compose up", Instance: "stg3b", Cmd: "docker compose up", Output: "secret-free output", Err: errors.New("exit status 1")}).Msg("Failed to start")
	got := buf.String()
	if !strings.Contains(got, "compose up failed for stg3b: exit status 1") {
		t.Errorf("console lacks the error message: %q", got)
	}
	if strings.Contains(got, "secret-free output") {
		t.Errorf("console shows the error object, not its message: %q", got)
	}
}

func TestHeadAndTailLines(t *testing.T) {
	if got := HeadAndTailLines([]byte("a\n\nb\nc\n"), 1, 2); got != "a\nb\nc" {
		t.Errorf("short output = %q", got)
	}
	var out strings.Builder
	for n := range 10 {
		out.WriteString(ToSprintf("l%d\n", n))
	}
	if got, want := HeadAndTailLines([]byte(out.String()), 2, 3), "l0\nl1\n\u2026 5 lines \u2026\nl7\nl8\nl9"; got != want {
		t.Errorf("long output = %q, want %q", got, want)
	}
}

// The start of a long output survives while the command runs, not only its end.
func TestOutputTailKeepsHeadAndTail(t *testing.T) {
	tail := &outputTail{}
	_, _ = tail.Write([]byte("Traceback: the real error\n"))
	chunk := []byte(strings.Repeat("filler line\n", 1000))
	for range 5 {
		_, _ = tail.Write(chunk)
	}
	_, _ = tail.Write([]byte("the very end\n"))
	got := string(tail.Bytes())
	if !strings.HasPrefix(got, "Traceback: the real error\n") || !strings.HasSuffix(got, "the very end\n") || !strings.Contains(got, "output omitted") {
		t.Errorf("head or tail lost: %.60q ... %.40q", got, got[max(0, len(got)-40):])
	}
	if len(got) > OutputHeadBytes+OutputTailBytes+64 {
		t.Errorf("kept %d bytes", len(got))
	}
}
