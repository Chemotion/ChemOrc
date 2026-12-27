package cli

import (
	"strings"
	"testing"
)

func TestInstanceList(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "testinst") {
		t.Errorf("list failed, output: %s", output)
	}
}
