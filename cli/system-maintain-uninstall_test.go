package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// TestAdvancedUninstallQuietModeRejected covers the quiet-mode rejection
// (cli/system-maintain-uninstall.go); TestAdvancedUninstall in root_test.go
// only covers the non-quiet debug-mode message.
func TestAdvancedUninstallQuietModeRejected(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "uninstall"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for `system maintain uninstall` in quiet mode")
	} else if !strings.Contains(err.Error(), "will not run in quiet mode") {
		t.Errorf("unexpected error: %v", err)
	}
}

// pretendTerminal makes the test run look interactive, as uninstall
// requires a terminal.
func pretendTerminal(t *testing.T) {
	t.Helper()
	orig := stdioIsTerminal
	stdioIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdioIsTerminal = orig })
}

// TestAdvancedUninstallNeedsTerminal: without a terminal (a script, cron)
// uninstall refuses before asking anything, also when not in quiet mode.
func TestAdvancedUninstallNeedsTerminal(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked := false
	prompter = stubPrompter{confirmFn: func() bool { asked = true; return true }}
	orig := stdioIsTerminal
	stdioIsTerminal = func() bool { return false }
	t.Cleanup(func() { stdioIsTerminal = orig })

	rootCmd.SetArgs([]string{"system", "maintain", "uninstall"})
	err := rootCmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "only runs interactively") {
		t.Errorf("expected the interactive-only refusal, got %v", err)
	}
	if asked {
		t.Error("uninstall prompted although there is no terminal")
	}
}

// TestAdvancedUninstallDecline covers the "Are you sure" decline branch.
func TestAdvancedUninstallDecline(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	pretendTerminal(t)

	prompter = stubPrompter{confirmFn: func() bool { return false }}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "uninstall"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("system maintain uninstall failed: %v", err)
		}
	})
	if !strings.Contains(output, "Nothing was done") {
		t.Errorf("expected the decline message, got: %s", output)
	}
}

// TestAdvancedUninstallKeepChoiceRunsUninstall covers the "yes"/"no" `keep`
// branches, both of which proceed to engine.AdvancedUninstall, asserted on for both choices explicitly.
func TestAdvancedUninstallKeepChoiceRunsUninstall(t *testing.T) {
	for _, choice := range []string{"yes", "no"} {
		t.Run(choice, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			pretendTerminal(t)

			prompter = stubPrompter{
				confirmFn: func() bool { return true },
				selectFn:  func(options []string) string { return choice },
			}

			rootCmd.SetArgs([]string{"system", "maintain", "uninstall"})
			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("system maintain uninstall (keep=%s) failed: %v", choice, err)
			}
			// AllInstances() being empty afterward confirms
			// engine.AdvancedUninstall actually ran and removed testinst.
			if len(core.AllInstances()) != 0 {
				t.Errorf("expected AdvancedUninstall to remove all instances, got: %v", core.AllInstances())
			}
		})
	}
}

// TestAdvancedUninstallExitChoice covers the core.ColoredExit `keep` branch.
func TestAdvancedUninstallExitChoice(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	pretendTerminal(t)

	prompter = stubPrompter{
		confirmFn: func() bool { return true },
		selectFn:  func(options []string) string { return core.ColoredExit },
	}

	rootCmd.SetArgs([]string{"system", "maintain", "uninstall"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected the exit choice to surface an error (errUserExit)")
	}
	// The instance must still be there: choosing exit must not have run
	// AdvancedUninstall.
	if len(core.AllInstances()) == 0 {
		t.Errorf("expected instances to remain untouched after choosing exit")
	}
}

func TestAdvancedUninstall(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	pretendTerminal(t)

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "uninstall"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Uninstall operates in debug mode") {
		t.Errorf("uninstall failed, output: %s", output)
	}
}
