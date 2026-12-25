package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
)

// initLogIn runs InitLog in a temp work dir with args as the command line
// and returns the log file's path. Globals are restored afterwards.
func initLogIn(t *testing.T, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	origArgs, origWorkDir, origLog, origBoth := os.Args, WorkDir, ZLog, ZBoth
	origLevel, origQuiet, origFile, origIface := zerolog.GlobalLevel(), quietArgs, logFile, logIface
	t.Cleanup(func() {
		os.Args, WorkDir, ZLog, ZBoth = origArgs, origWorkDir, origLog, origBoth
		zerolog.SetGlobalLevel(origLevel)
		quietArgs, logFile, logIface = origQuiet, origFile, origIface
	})
	os.Args = append([]string{"chemOrc", "-q"}, args...) // -q: nothing on the test's terminal
	WorkDir = dir
	InitLog()
	return filepath.Join(dir, LogFolder, LogFilename)
}

func writtenLines(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

func TestWithoutDebugNoDebugOrTraceLineIsWritten(t *testing.T) {
	path := initLogIn(t, "on")
	ZLog.Debug().Msg("a debug line")
	ZLog.Trace().Msg("a trace line")
	ZLog.Info().Msg("an info line")
	got := strings.Join(writtenLines(t, path), "\n")
	if strings.Contains(got, "a debug line") || strings.Contains(got, "a trace line") {
		t.Errorf("debug/trace written without --debug:\n%s", got)
	}
	if !strings.Contains(got, "an info line") {
		t.Errorf("info line missing:\n%s", got)
	}
}

func TestDebugWritesDebugAndTraceLines(t *testing.T) {
	path := initLogIn(t, "--debug", "on")
	if zerolog.GlobalLevel() != zerolog.TraceLevel {
		t.Errorf("--debug set the level to %v, want trace", zerolog.GlobalLevel())
	}
	ZLog.Debug().Msg("a debug line")
	ZLog.Trace().Msg("a trace line")
	got := strings.Join(writtenLines(t, path), "\n")
	if !strings.Contains(got, "a debug line") || !strings.Contains(got, "a trace line") {
		t.Errorf("--debug lost debug/trace lines:\n%s", got)
	}
}

func TestEveryLineCarriesRunPidAndIface(t *testing.T) {
	t.Setenv(InvokedByEnv, IfaceCron)
	path := initLogIn(t, "manage", "snapshot", "--password", "hunter2", "--token=abcdefghijklmnopq")
	runHeaderOnce = sync.Once{}
	t.Cleanup(func() { runHeaderOnce = sync.Once{} })
	LogRunHeader()
	LogInfo("from a cron job")
	SetLogInterface(IfaceGUI)
	ZLog.Warn().Msg("from the dashboard")
	lines := writtenLines(t, path)
	if len(lines) < 3 {
		t.Fatalf("want the command line and two more lines, got %v", lines)
	}
	for _, line := range lines {
		for _, field := range []string{`"run":"` + logRunID + `"`, `"pid":`, `"iface":`} {
			if !strings.Contains(line, field) {
				t.Errorf("line lacks %s: %s", field, line)
			}
		}
	}
	if !strings.Contains(lines[len(lines)-2], `"iface":"cron"`) || !strings.Contains(lines[len(lines)-1], `"iface":"gui"`) {
		t.Errorf("iface not cron then gui:\n%s", strings.Join(lines, "\n"))
	}
	if all := strings.Join(lines, "\n"); strings.Contains(all, "hunter2") || strings.Contains(all, "abcdefghijklmnopq") {
		t.Errorf("a secret flag reached the log:\n%s", all)
	}
	if !strings.Contains(lines[0], "--password <redacted>") || !strings.Contains(lines[0], "--token=<redacted>") || !strings.Contains(lines[0], `"command":`) {
		t.Errorf("the command line is not logged redacted: %s", lines[0])
	}
}

func TestActionStartLogsStartAndEndAtInfo(t *testing.T) {
	buf, notified := captureLog(t)
	func() (err error) {
		done := ActionStart("snapshot", "stg3b")
		defer func() { done(err, recover()) }()
		return errors.New("disk full")
	}()
	lines := logLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("want a start and an end line, got %v", lines)
	}
	for _, line := range lines {
		if line["level"] != "info" || line["action"] != "snapshot" || line["instance"] != "stg3b" {
			t.Errorf("line lacks info/action/instance: %v", line)
		}
	}
	if _, ok := lines[1]["duration_ms"]; !ok || lines[1]["outcome"] != "failed" || lines[1]["error"] != "disk full" {
		t.Errorf("end line lacks duration/outcome/error: %v", lines[1])
	}
	if len(*notified) != 0 {
		t.Errorf("action lines are for the log only, the interface got %v", *notified)
	}
}

func TestActionStartReportsAFatalAndRaisesItAgain(t *testing.T) {
	buf, _ := captureLog(t)
	var recovered any
	func() {
		defer func() { recovered = recover() }()
		func() {
			done := ActionStart("on", "stg3b")
			defer func() { done(nil, recover()) }()
			LogFatal(errors.New("ping timeout"), "Startup check failed")
		}()
	}()
	if FatalToError(recovered) == nil {
		t.Fatalf("the fatal did not reach the boundary: %v", recovered)
	}
	lines := logLines(t, buf)
	last := lines[len(lines)-1]
	if last["outcome"] != "failed" || !strings.Contains(ToSprintf("%v", last["error"]), "ping timeout") {
		t.Errorf("end line does not report the fatal: %v", last)
	}
}

func TestLogSecurityIsAWarning(t *testing.T) {
	buf, _ := captureLog(t)
	LogSecurity("login-failed", "192.0.2.1", "Failed GUI login")
	line := logLines(t, buf)[0]
	if line["level"] != "warn" || line["security"] != "login-failed" || line["remote"] != "192.0.2.1" {
		t.Errorf("security line = %v", line)
	}
}

// The address given to `system telemetry register` stays out of the logged
// command line, and so does what names a user of the ELN. The same flag of
// another command is logged.
func TestRedactedCommandLineCommandFlags(t *testing.T) {
	for args, want := range map[string]string{
		"chemOrc system telemetry register --email a@example.org":                                                                              "chemOrc system telemetry register --email <redacted>",
		"chemOrc system telemetry register --email=a@example.org":                                                                              "chemOrc system telemetry register --email=<redacted>",
		"chemOrc instance users describe --email a@example.org":                                                                                "chemOrc instance users describe --email <redacted>",
		"chemOrc instance users update --user=a@example.org --new-email b@example.org --firstname Ada --lastname=Test --abbreviation AT":       "chemOrc instance users update --user=<redacted> --new-email <redacted> --firstname <redacted> --lastname=<redacted> --abbreviation AT",
		"chemOrc system plugins proxy configure --ssl-email a@example.org --type nginx":                                                        "chemOrc system plugins proxy configure --ssl-email <redacted> --type nginx",
		"chemOrc system plugins sign-in shibboleth --email mail":                                                                               "chemOrc system plugins sign-in shibboleth --email mail",
		"chemOrc instance new fresh -n lab --admin-email a@example.org --admin-first-name=Ada --admin-last-name Test --admin-password-file pw": "chemOrc instance new fresh -n lab --admin-email <redacted> --admin-first-name=<redacted> --admin-last-name <redacted> --admin-password-file pw",
	} {
		if got := redactedCommandLine(strings.Fields(args)); got != want {
			t.Errorf("%s\n got %s\nwant %s", args, got, want)
		}
	}
}

// The parser's complaint about a value after a space would carry it into the
// log and onto the screen.
func TestWithoutSecretArgs(t *testing.T) {
	complaint := errors.New(`unknown command "hunter22" for "chemOrc instance users create"`)
	for _, flag := range SecretFlags {
		err := WithoutSecretArgs(complaint, []string{"instance", "users", "create", "--" + flag, "hunter22"})
		if strings.Contains(err.Error(), "hunter22") || !strings.Contains(err.Error(), "--"+flag+"=<value>") {
			t.Errorf("--%s: %v", flag, err)
		}
	}
	for _, args := range [][]string{nil, {"hunter22"}, {"--name", "hunter22"}, {"--password=x", "hunter22"}, {"--password"}} {
		if err := WithoutSecretArgs(complaint, args); err != complaint {
			t.Errorf("%v: the error was replaced: %v", args, err)
		}
	}
	// the other spellings: after an equals sign, and a value the parser
	// repeats without quotes
	for _, tc := range []struct {
		complaint string
		args      []string
	}{
		{`invalid argument "hunter22" for "--password" flag`, []string{"instance", "users", "create", "--password=hunter22"}},
		{`unknown flag: --token=hunter22`, []string{"--token=hunter22"}},
		{`unexpected argument hunter22 after --value`, []string{"--value", "hunter22"}},
	} {
		err := WithoutSecretArgs(errors.New(tc.complaint), tc.args)
		if strings.Contains(err.Error(), "hunter22") {
			t.Errorf("%v: the value is still in %q", tc.args, err)
		}
	}
	if WithoutSecretArgs(nil, []string{"--password", "x"}) != nil {
		t.Error("an error out of nothing")
	}
}
