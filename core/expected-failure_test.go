package core

import (
	"bytes"
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// runFailing makes every process run fail with output, and returns what was
// logged while ExecCommand ran args.
func runFailing(t *testing.T, output string, args ...string) string {
	t.Helper()
	origRun, origLog, origNotify, origLevel := RunProcess, ZLog, NotifyUI, zerolog.GlobalLevel()
	t.Cleanup(func() { RunProcess, ZLog, NotifyUI = origRun, origLog, origNotify; zerolog.SetGlobalLevel(origLevel) })
	RunProcess = func(cmd *exec.Cmd) error {
		cmd.Stdout.Write([]byte(output))
		return errors.New("exit status 1")
	}
	var buf bytes.Buffer
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	ZLog = zerolog.New(&buf)
	NotifyUI = func(string, string) {}
	if _, err := ExecCommand(nil, Virtualizer, args...); err == nil {
		t.Fatal("the stubbed command did not fail")
	}
	return buf.String()
}

// A volume that doesn't exist is the normal answer of `volume inspect` for a
// new instance: no warning, only a debug line carrying the failure (the
// caller decides whether a failure matters, and says so once if it does).
func TestVolumeInspectFailureIsOnlyDebugLogged(t *testing.T) {
	args := []string{"volume", "inspect", "try-orch-1_chemotion_app", "--format", "{{.Name}}"}
	for _, output := range []string{
		"Error response from daemon: get try-orch-1_chemotion_app: no such volume",
		"Cannot connect to the Docker daemon at unix:///var/run/docker.sock. Is the docker daemon running?",
	} {
		log := runFailing(t, output, args...)
		if strings.Contains(log, `"level":"warn"`) || strings.Contains(log, "A command failed") {
			t.Errorf("a failing query was logged as a warning (%s):\n%s", output, log)
		}
		if !strings.Contains(log, `"level":"debug"`) || !strings.Contains(log, output) {
			t.Errorf("the failure is not logged at debug with its output:\n%s", log)
		}
	}
}

// Other commands that fail and change something still warn.
func TestFailingChangeStillWarns(t *testing.T) {
	log := runFailing(t, "boom", "volume", "rm", "x")
	if n := strings.Count(log, `"level":"warn"`); n != 1 {
		t.Errorf("warns = %d:\n%s", n, log)
	}
}
