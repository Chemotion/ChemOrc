package cli

import (
	"strings"
	"testing"
)

func TestInstanceConsole(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	testRunningState = true // Simulate running instance so we can drop into console

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "console", "shell"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Entering shell") {
		t.Errorf("console failed, output: %s", output)
	}
}

func TestInstanceLog(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "logs", "--all"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Printing logs for the instance-service") {
		t.Errorf("log failed, output: %s", output)
	}
}

// TestManagePatchConsoleUserRejectExtraPositionals is the regression test
// for the Args validator of `instance settings patch`, `instance maintain console`
// and `manage user`: without one cobra silently accepts unlimited positionals
// even though each handler only reads args[0], violating the "at most one
// positional" convention.
func TestManagePatchConsoleUserRejectExtraPositionals(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	cases := [][]string{
		{"--quiet", "instance", "settings", "patch", "a.yml", "b.yml"},
		{"--quiet", "instance", "maintain", "console", "shell", "extra"},
		{"--quiet", "instance", "users", "list", "extra"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			rootCmd.SetArgs(args)
			if err := rootCmd.Execute(); err == nil {
				t.Errorf("expected an error for two positional arguments, got none")
			}
		})
	}
}
