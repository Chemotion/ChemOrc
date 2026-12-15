package cli

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// advancedCleanupExtraTestFixture mirrors TestAdvancedCleanupCLI's
// (root_test.go) ExecCommandDir override so `docker ps -a --filter ...`
// reports stale resources to clean up.
func advancedCleanupExtraTestFixture(t *testing.T) {
	t.Helper()
	origExecCommandDir := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = origExecCommandDir })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "ps -a") && strings.Contains(command, "--filter") {
			return []byte("c2\tstaleinst-eln\tstaleinst-123\t" + core.InstallationID() + "\n" + "c9\tother-eln\tother-9\tsomeoneelse\n"), nil
		}
		return origExecCommandDir(dir, stdin, name, args...)
	}
}

// TestAdvancedCleanupDecline covers the decline branch (cli/system-maintain-cleanup.go);
// TestAdvancedCleanupCLI in root_test.go relies on the default stub confirm,
// which returns true.
func TestAdvancedCleanupDecline(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	advancedCleanupExtraTestFixture(t)

	prompter = stubPrompter{confirmFn: func() bool { return false }}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "cleanup"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("system maintain cleanup failed: %v", err)
		}
	})
	if !strings.Contains(output, "Cleanup cancelled. Stale resources left untouched") {
		t.Errorf("expected the cleanup-cancelled message, got: %s", output)
	}
	// another installation's resource is named apart, never offered
	if !strings.Contains(output, "not this installation's") || !strings.Contains(output, "Installation: someoneelse") || !strings.Contains(output, "Found 2 stale Docker resource") {
		t.Errorf("expected the foreign resource listed apart from the 2 stale ones, got: %s", output)
	}
	if strings.Contains(output, "cleanup completed successfully") {
		t.Errorf("did not expect the resources to actually be removed, got: %s", output)
	}
}

// TestAdvancedCleanupQuietMode: quiet `system maintain cleanup` must not
// answer its own confirmation with "no" and exit 0 - a script asking for a
// cleanup would get success while nothing happened. Without --force it fails
// with a reason; with --force it removes. (Stale volumes can hold a removed
// instance's data, so quiet mode never removes without --force.)
func TestAdvancedCleanupQuietMode(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	advancedCleanupExtraTestFixture(t)

	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "cleanup"})
		err = rootCmd.Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("quiet cleanup without --force must fail and name --force, got %v", err)
	}
	if strings.Contains(output, "cleanup completed successfully") {
		t.Errorf("quiet cleanup without --force removed resources: %s", output)
	}

	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "cleanup", "--force"})
		err = rootCmd.Execute()
	})
	if err != nil {
		t.Fatalf("quiet cleanup --force: %v", err)
	}
	if !strings.Contains(output, "cleanup completed successfully") {
		t.Errorf("quiet cleanup --force did not remove the resources: %s", output)
	}
}
