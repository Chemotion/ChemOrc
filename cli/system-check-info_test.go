package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// --watch draws on the screen for ever; in quiet mode, which prints nothing,
// it would hang without a word, so it is refused.
func TestInfoWatchIsRefusedInQuietMode(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	if err := infoAdvancedRootCmd.Flags().Set("watch", "true"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = infoAdvancedRootCmd.Flags().Set("watch", "false") })
	err := infoAdvancedRootCmd.RunE(infoAdvancedRootCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "quiet") {
		t.Fatalf("want a refusal naming quiet mode, got %v", err)
	}
}

func TestAdvancedInfo(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "check", "info"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "This is what we know about the host machine") {
		t.Errorf("Expected info output, got: %s", output)
	}
}

// In quiet mode `system info` writes a .system.info file; a dry run writes
// none and puts the information into the log instead.
func TestSystemInfoQuietDryRunWritesNoFile(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "check", "info", "--quiet", "--dry-run"})
		_ = rootCmd.Execute()
	})

	if found, _ := filepath.Glob("*.system.info"); len(found) > 0 {
		t.Errorf("a dry run wrote %v", found)
	}
	if log, _ := os.ReadFile(core.LogPath(core.LogFilename)); !strings.Contains(string(log), "[DRY-RUN] would write a .system.info file") {
		t.Errorf("the log lacks the system information:\n%s", log)
	}
}
