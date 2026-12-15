package core

import (
	"errors"
	"testing"
)

// A slow step leaves one info line with its duration and outcome.
func TestTimeStepLogsDurationAndOutcome(t *testing.T) {
	buf, notified := captureLog(t)
	TimeStep("stg3b", "database dump")(nil)
	TimeStep("stg3b", "pull")(errors.New("no network"))
	lines := logLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("want 2 lines, got %v", lines)
	}
	for i, want := range []struct{ step, outcome string }{{"database dump", "done"}, {"pull", "failed"}} {
		line := lines[i]
		if _, ok := line["duration_ms"]; !ok || line["level"] != "info" || line["step"] != want.step || line["outcome"] != want.outcome || line["instance"] != "stg3b" {
			t.Errorf("line %d: %v, want step %s outcome %s with duration_ms", i, line, want.step, want.outcome)
		}
	}
	if lines[1]["error"] != "no network" {
		t.Errorf("failed step lacks its error: %v", lines[1])
	}
	if len(*notified) != 0 {
		t.Errorf("timings are for the log only, the interface got %v", *notified)
	}
}
