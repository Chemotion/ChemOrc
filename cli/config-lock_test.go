package cli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/spf13/cobra"
)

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

	for _, path := range []string{"system maintain files list", "instance check status", "system instances",
		"system check", "instance check backups", "instance backup encryption", "instance backup encryption status",
		"instance backup encryption key", "instance backup encryption key export",
		"instance settings config view", "instance settings config test-mail",
		"instance settings networks", "instance settings privileges"} {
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
	for name := range strings.FieldsSeq(path) {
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

	for _, path := range []string{"instance backup snapshot", "instance backup archive", "instance backup prune"} {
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

// Commands that change an instance take the configuration lock (and the
// operation lock) like the other actions, whatever they leave in chem_orc.yml.
func TestMutatingCommandsAreNotReadOnly(t *testing.T) {
	for _, path := range []string{"off", "on", "restart", "instance maintain files in", "instance users create", "instance users delete", "instance users unlock", "instance users update"} {
		cmd := findCommand(t, path)
		if cmd == nil || commandPath(cmd) != path {
			t.Errorf("command %q not found in the command tree", path)
		}
		if isReadOnly(cmd) {
			t.Errorf("%q changes an instance but is marked as read-only", path)
		}
	}
}

// A command that only reads takes the only instance for the selected one
// without writing the configuration, which it doesn't hold the lock for.
func TestSelectOnlyInstanceInMemoryForReadOnlyCommands(t *testing.T) {
	coretest.CoreTestFixture(t)
	orig := core.CurrentInstance
	defer func() { core.SetCurrentInstance(orig) }()
	key := core.JoinKey(core.StateWord, core.SelectorWord)
	core.Conf.Set(key, "before")
	core.SetCurrentInstance("before")
	if err := selectOnlyInstance(findCommand(t, "instance check status"), "only"); err != nil {
		t.Fatal(err)
	}
	if core.CurrentInstance != "only" {
		t.Errorf("selected = %q", core.CurrentInstance)
	}
	if got := core.Conf.GetString(key); got != "before" {
		t.Errorf("the stored selection was changed to %q", got)
	}
}

// Without a usable lock file nobody is told to stop a dashboard: a command
// ends with the real reason, a scheduled backup goes on.
func TestUnusableLockFileIsNotBlamedOnTheDashboard(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.ReleaseConfigLock()
	core.Conf.SetConfigFile(core.DefaultConfigFilepath)
	if err := os.MkdirAll(core.ConfigLockFilename, 0o700); err != nil {
		t.Fatal(err)
	}
	err := lockConfigFor(findCommand(t, "switch"))
	if !errors.Is(err, core.ErrNoLock) || strings.Contains(err.Error(), "dashboard") {
		t.Errorf("instance switch: err = %v, want ErrNoLock without a word about the dashboard", err)
	}
	if err := lockConfigFor(findCommand(t, "instance backup snapshot")); err != nil {
		t.Errorf("a backup needs only the operation lock: %v", err)
	}
	core.ReleaseOpsLock()
}
