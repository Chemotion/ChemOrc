package compose

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// fakeHintClock makes the clock of the hint the one it returns; advance moves it.
func fakeHintClock(t *testing.T) (advance func(time.Duration)) {
	t.Helper()
	orig := hintNow
	t.Cleanup(func() { hintNow = orig })
	now := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	hintNow = func() time.Time { return now }
	return func(d time.Duration) { now = now.Add(d) }
}

// The user is told once, after the hint time, where the log of the ELN is,
// whichever kind of wait the start is in; the dashboard's progress carries it.
func TestLogsHintComesOnceAcrossBothWaits(t *testing.T) {
	stubStartupPhase(t, "compiling the assets", "compiling the assets", "compiling the assets", "compiling the assets", "")
	origAfter, origExec, origLink := core.ELNLogsHintAfter, core.ExecCommand, dozzleLink
	t.Cleanup(func() { core.ELNLogsHintAfter, core.ExecCommand, dozzleLink = origAfter, origExec, origLink })
	core.ELNLogsHintAfter = 5 * time.Minute
	advance := fakeHintClock(t)
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		return []byte("c0ffee\n"), nil
	}
	dozzleLink = func(container string) (string, string) {
		return "http://127.0.0.1:8888/dozzle/container/" + container, "/dozzle/container/" + container
	}
	imagesInstance(t, false)
	defer core.ProgressBegin()()
	EndStartWait("img")
	defer EndStartWait("img")

	hintLogs("img")
	if core.CurrentProgress().LogsHint != nil {
		t.Fatal("hint before its time")
	}
	advance(core.ELNLogsHintAfter - time.Second)
	hintLogs("img")
	if core.CurrentProgress().LogsHint != nil {
		t.Fatal("hint a second before its time")
	}
	advance(time.Second)
	hintLogs("img")
	hint := core.CurrentProgress().LogsHint
	if hint == nil || hint.Instance != "img" || hint.Service != "eln" || hint.DozzlePath != "/dozzle/container/c0ffee" {
		t.Fatalf("hint %+v", hint)
	}
	// once
	core.ProgressLogsHint(core.LogsHint{})
	hintLogs("img")
	if got := core.CurrentProgress().LogsHint; got.Service != "" {
		t.Errorf("told twice: %+v", got)
	}
}

func TestLogsHintText(t *testing.T) {
	text := LogsHintText("main", "http://127.0.0.1:8888/dozzle/container/c0ffee")
	for _, want := range []string{"The ELN of main has been starting for 25m0s", "instance check logs -i main --service eln --follow", "http://127.0.0.1:8888/dozzle/container/c0ffee", core.LogDisplayName} {
		if !strings.Contains(text, want) {
			t.Errorf("%q missing from %q", want, text)
		}
	}
	if strings.Contains(LogsHintText("main", ""), "Dozzle") {
		t.Error("Dozzle named without Dozzle")
	}
}

// The waits themselves ask for the hint, and the clock is the start's, not the wait's.
func TestWaitsGiveTheLogsHint(t *testing.T) {
	imagesInstance(t, false)
	origAfter, origExec, origLink, origStates := core.ELNLogsHintAfter, core.ExecCommand, dozzleLink, serviceStates
	t.Cleanup(func() {
		core.ELNLogsHintAfter, core.ExecCommand, dozzleLink, serviceStates = origAfter, origExec, origLink, origStates
	})
	core.ELNLogsHintAfter = 3 * time.Minute
	advance := fakeHintClock(t)
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return []byte("c0ffee\n"), nil }
	dozzleLink = func(string) (string, string) { return "", "" }
	defer core.ProgressBegin()()
	EndStartWait("img")
	defer EndStartWait("img")

	stubStartupPhase(t, "compiling the assets", "")
	WaitWhilePreparing("img") // one look, well before the hint
	if core.CurrentProgress().LogsHint != nil {
		t.Fatal("too early")
	}
	advance(core.ELNLogsHintAfter + time.Second)
	calls := 0
	serviceStates = func(string) (map[string]ServiceRuntime, error) {
		calls++
		health := "starting"
		if calls > 2 {
			health = "healthy"
		}
		return map[string]ServiceRuntime{"eln": {State: "running", Health: health}}, nil
	}
	if !WaitWhileUnhealthyRunning("img") {
		t.Fatal("did not wait for it")
	}
	if core.CurrentProgress().LogsHint == nil {
		t.Error("no hint after the start waited long")
	}
}
