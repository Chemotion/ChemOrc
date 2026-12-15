package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// Every entry of the read-only and self-locking lists must name a real
// command; a renamed command would otherwise silently become a writer (safe)
// or a stale entry would hide one (unsafe).
func TestReadOnlyCommandsExist(t *testing.T) {
	for _, list := range []map[string]bool{readOnlyCommands, selfLockingCommands} {
		for path := range list {
			if cmd := findCommand(t, path); cmd == nil || commandPath(cmd) != path {
				t.Errorf("listed command %q not found in the command tree", path)
			}
		}
	}
}

// holdLockLikeTheDashboard takes chem_orc.lock the way `chemOrc gui` does
// (its own open file description), which conflicts with any other
// AcquireGUILock in this process just as it would across processes.
func holdLockLikeTheDashboard(t *testing.T) {
	t.Helper()
	core.ReleaseConfigLock() // a previous test may have left this process holding it
	core.Conf.SetConfigFile(core.DefaultConfigFilepath)
	lock, err := core.AcquireGUILock()
	if err != nil {
		t.Fatalf("could not take the lock: %v", err)
	}
	t.Cleanup(lock.Unlock)
}

func TestConfigChangingCommandRefusesWhileDashboardRuns(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	holdLockLikeTheDashboard(t)

	err := lockConfigFor(findCommand(t, "switch"))
	if err == nil || !strings.Contains(err.Error(), "dashboard") {
		t.Fatalf("instance switch while the dashboard runs: err = %v, want a refusal naming the dashboard", err)
	}
	if core.HoldsConfigLock() {
		t.Error("the refused command must not hold the lock")
	}
}

func TestReadOnlyCommandRunsWhileDashboardRuns(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	holdLockLikeTheDashboard(t)

	for _, path := range []string{"system maintain files list", "instance check status", "system instances"} {
		if err := lockConfigFor(findCommand(t, path)); err != nil {
			t.Errorf("%s refused while the dashboard runs: %v", path, err)
		}
	}
}

// A command picked from an interactive menu runs through a nested Execute in
// the same process; taking the lock again there must not conflict with the
// hold the process already has.
func TestNestedWriterDoesNotLockItselfOut(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.ReleaseConfigLock()
	core.Conf.SetConfigFile(core.DefaultConfigFilepath)
	t.Cleanup(core.ReleaseConfigLock)

	first := findCommand(t, "instance new fresh")
	second := findCommand(t, "instance settings config set")
	if err := lockConfigFor(first); err != nil {
		t.Fatalf("first writer: %v", err)
	}
	if err := lockConfigFor(second); err != nil {
		t.Fatalf("second writer in the same process locked itself out: %v", err)
	}
	if !core.HoldsConfigLock() {
		t.Error("the process should hold the lock")
	}
}

// findCommand walks the command tree by name. Unlike rootCmd.Find, it doesn't
// merge persistent flags into the commands it passes (which would change what
// TestCommandTreeSnapshot sees in a later test).
func findCommand(t *testing.T, path string) *cobra.Command {
	t.Helper()
	cmd := rootCmd
	for _, name := range strings.Fields(path) {
		var next *cobra.Command
		for _, child := range cmd.Commands() {
			if child.Name() == name {
				next = child
				break
			}
		}
		if next == nil {
			return nil
		}
		cmd = next
	}
	return cmd
}

// What cron runs (manage snapshot/archive/backups) must not be refused while
// the dashboard runs — that silently skipped scheduled backups. It runs
// without chem_orc.lock and holds the operation lock instead; any other
// config-changing command is still refused.
func TestBackupCommandsRunWhileDashboardRuns(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	holdLockLikeTheDashboard(t)
	core.ReleaseOpsLock()
	t.Cleanup(core.ReleaseOpsLock)

	for path := range backupCommands {
		if err := lockConfigFor(findCommand(t, path)); err != nil {
			t.Errorf("%s refused while the dashboard runs: %v", path, err)
		}
		if core.HoldsConfigLock() {
			t.Errorf("%s took chem_orc.lock from the dashboard", path)
		}
	}
	if err := lockConfigFor(findCommand(t, "instance backup restore")); err == nil {
		t.Error("manage restore ran while the dashboard runs")
	}
}
