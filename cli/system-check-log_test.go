package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

const testLogRun = "rtest01"

// runLogCommand runs `system log` with args in a folder that holds a log of
// two runs, and returns what it printed and its error.
func runLogCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	log := `{"level":"info","time":"2026-12-05T10:00:00Z","message":"Started: on","run":"` + testLogRun + `","op":"aa11","instance":"main","action":"on"}` + "\n" +
		`{"level":"error","time":"2026-12-05T10:00:01Z","message":"it failed","run":"` + testLogRun + `","op":"aa11","instance":"main","error":"boom"}` + "\n" +
		`{"level":"info","time":"2026-12-05T10:00:02Z","message":"other run","run":"rtest02","instance":"second"}` + "\n"
	_ = os.MkdirAll(core.WorkPath(core.LogFolder), core.LogFolderMode)
	if err := os.WriteFile(core.LogPath(core.LogFilename), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	full := append([]string{"system", "check", "log"}, args...)
	startupArgs = func() []string { return full }
	t.Cleanup(func() { startupArgs = func() []string { return os.Args[1:] } })
	var err error
	out := captureOutput(func() {
		rootCmd.SetArgs(full)
		err = Execute()
	})
	return out, err
}

func TestSystemLogShowsReadableFilteredLines(t *testing.T) {
	defer testSetup(t)()
	out, err := runLogCommand(t, "--run", testLogRun, "--level", "error")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ERR it failed", "error=boom", "instance=main", "run=" + testLogRun} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	for _, not := range []string{"Started: on", "other run", `{"level"`} {
		if strings.Contains(out, not) {
			t.Errorf("output has %q:\n%s", not, out)
		}
	}
}

func TestSystemLogJSONPassesLinesThrough(t *testing.T) {
	defer testSetup(t)()
	out, err := runLogCommand(t, "--op", testLogRun+"/aa11", "--instance", "main", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `{"level":"info","time":"2026-12-05T10:00:00Z","message":"Started: on"`) || strings.Contains(out, "other run") {
		t.Errorf("not the raw lines of the operation:\n%s", out)
	}
}

func TestSystemLogSaysWhenNothingMatches(t *testing.T) {
	defer testSetup(t)()
	out, err := runLogCommand(t, "--run", "nobody")
	if err != nil || !strings.Contains(out, "No log lines match.") {
		t.Errorf("err %v, output %q", err, out)
	}
}

func TestSystemLogRefusesBadInputAndQuiet(t *testing.T) {
	defer testSetup(t)()
	for _, args := range [][]string{{"--level", "loud"}, {"--since", "yesterday"}} {
		if _, err := runLogCommand(t, args...); err == nil {
			t.Errorf("%v accepted", args)
		}
	}
	core.Conf.Set("cli_state.quiet", true)
	out, err := runLogCommand(t, "--quiet")
	if err == nil || strings.Contains(out, "Started: on") {
		t.Errorf("quiet run: err %v, output %q", err, out)
	}
}

// The start-up checks (Docker, the configuration) must not stand in the way
// of reading the log.
func TestSystemLogWorksWhenStartupWouldFail(t *testing.T) {
	defer testSetup(t)()
	if err := os.WriteFile(core.DefaultConfigFilepath, []byte("version: [not valid\n  yaml: {\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !isStartupFree(findCommand(t, "system check log")) {
		t.Fatal("system log is not start-up free")
	}
	startupArgs = func() []string { return []string{"system", "check", "log", "--since", "3d"} }
	t.Cleanup(func() { startupArgs = func() []string { return os.Args[1:] } })
	if !startupFreeRun() {
		t.Error("the command line of `system log` is not recognised as start-up free")
	}
	startupArgs = func() []string { return []string{"instance", "check", "status"} }
	if startupFreeRun() {
		t.Error("another command is taken for start-up free")
	}
	out, err := runLogCommand(t, "--run", testLogRun)
	if err != nil || !strings.Contains(out, "it failed") {
		t.Errorf("err %v, output %q", err, out)
	}
}

// --limit keeps the newest lines, in time order, as the dashboard's view does.
func TestSystemLogLimitKeepsTheNewestLines(t *testing.T) {
	defer testSetup(t)()
	out, err := runLogCommand(t, "--limit", "2")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "Started: on") {
		t.Errorf("the oldest line is shown despite --limit 2:\n%s", out)
	}
	if i, j := strings.Index(out, "it failed"), strings.Index(out, "other run"); i < 0 || j < 0 || i > j {
		t.Errorf("want the two newest lines, oldest first:\n%s", out)
	}
	if _, err := runLogCommand(t, "--limit", "-1"); err == nil {
		t.Error("a negative --limit is accepted")
	}
}
