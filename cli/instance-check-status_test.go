package cli

import (
	"strings"
	"testing"
)

// `instance check status` shows the status, then the ping result, then the
// statistics (it replaces `stat` and `ping`).
func TestInstanceCheckStatus(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true // only an instance that is up is pinged

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "status"})
		_ = rootCmd.Execute()
	})

	iStatus := strings.Index(output, "The status of testinst is")
	iPing := strings.Index(output, "Ping: ")
	iStats := strings.Index(output, "Its stats are")
	if iStatus < 0 || iPing < iStatus || iStats < iPing {
		t.Errorf("want the status, then the ping, then the stats; got offsets %d, %d, %d in output: %s", iStatus, iPing, iStats, output)
	}
	if !strings.Contains(output, "Memory") || !strings.Contains(output, "CPU") {
		t.Errorf("no statistics in the output: %s", output)
	}
}

// An instance that is not up is not pinged.
func TestInstanceCheckStatusSkipsPingWhenDown(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = false

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "status"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(output, "Ping: skipped") {
		t.Errorf("a stopped instance should not be pinged, output: %s", output)
	}
}
