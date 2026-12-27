package cli

import (
	"strings"
	"testing"
)

func TestInstanceReset(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "reset"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Resetting instance by removing volume") {
		t.Errorf("reset failed, output: %s", output)
	}
}
