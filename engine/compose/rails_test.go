package compose

import (
	"errors"
	"io"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// TestRunRailsCommand_IgnoresBootNoise is a regression test: `rails runner` prints its own Rails-boot logging to stdout
// (cron job scheduling, PG extension checks, deprecation warnings, ...)
// before the given script executes. Every caller's script does exactly one
// final `puts`, so RunRailsCommand must return only the LAST line — not the
// whole combined blob, which corrupted every parser downstream (ListUsers
// split "%InitCronJobsJob%"-style boot log fragments as if they were emails;
// GetUserDetails split on "%" the same way; UserExists' exact "nil" == check
// never matched with boot noise ahead of it).
func TestRunRailsCommand_IgnoresBootNoise(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExecCommandDir := core.ExecCommandDir
	defer func() {
		core.ExecCommandDir = origExecCommandDir
	}()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")

	// A trimmed-down but representative slice of what a real container
	// prints before the script's own `puts` result.
	const bootNoise = `Deleting all reccuring jobs: ["%InitCronJobsJob%", "%CollectDataFromMailJob%"]
2026-07-22 15:17:17 +0200, [INFO]: Rescheduling reccuring jobs
2026-07-22 15:17:17 +0200, [WARN]: Creating scope :open. Overwriting existing method SampleTask.open.
`

	tests := []struct {
		name     string
		lastLine string
	}{
		{"ListUsers-style email list", "eln-admin@example.org, other@example.org"},
		{"UserExists-style nil", "nil"},
		{"GetUserDetails-style percent-joined", "Jane%Doe%JD%Person"},
		{"CreateUser-style true", "true"},
	}

	for _, tc := range tests {
		core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
			return []byte(bootNoise + tc.lastLine + "\n"), nil
		}
		got, err := RunRailsCommand("inst1", core.PrimaryService, "puts 'whatever'", nil)
		if err != nil {
			t.Fatalf("[%s] RunRailsCommand failed: %v", tc.name, err)
		}
		if got != tc.lastLine {
			t.Errorf("[%s] expected only the last line %q, got %q", tc.name, tc.lastLine, got)
		}
	}
}

// A Rails command that fails while the ELN container's health check has not
// passed yet says so, instead of the raw failure; once healthy, the raw
// failure comes back.
func TestRunRailsCommand_ReportsAStartingELN(t *testing.T) {
	coretest.CoreTestFixture(t)
	origDir, origExec := core.ExecCommandDir, core.ExecCommand
	t.Cleanup(func() { core.ExecCommandDir, core.ExecCommand = origDir, origExec })
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")
	core.ExecCommandDir = func(string, io.Reader, string, ...string) ([]byte, error) {
		return []byte("Error: service eln is not running"), errors.New("exit status 1")
	}
	status := "Up 5 seconds (health: starting)"
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		return []byte(core.PrimaryService + "\trunning\t" + status + "\n"), nil
	}

	if _, err := RunRailsCommand("inst1", core.PrimaryService, "puts 1", nil); !errors.Is(err, ErrELNStarting) {
		t.Errorf("starting ELN: error %v, want ErrELNStarting", err)
	}
	status = "Up 2 minutes (healthy)"
	_, err := RunRailsCommand("inst1", core.PrimaryService, "puts 1", nil)
	if err == nil || errors.Is(err, ErrELNStarting) {
		t.Errorf("healthy ELN: error %v, want the raw failure", err)
	}
}
