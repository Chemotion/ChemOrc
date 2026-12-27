package cli

import (
	"strings"
	"testing"
)

func TestOnOffRestart(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Test ON
	outputOn := captureOutput(func() {
		rootCmd.SetArgs([]string{"on"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outputOn, "Successfully started") {
		t.Errorf("on failed, output: %s", outputOn)
	}

	// Test OFF
	outputOff := captureOutput(func() {
		rootCmd.SetArgs([]string{"off"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outputOff, "Successfully stopped") {
		t.Errorf("off failed, output: %s", outputOff)
	}

	// Test RESTART
	outputRestart := captureOutput(func() {
		rootCmd.SetArgs([]string{"restart"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outputRestart, "Successfully started") {
		t.Errorf("restart failed, output: %s", outputRestart)
	}
}
