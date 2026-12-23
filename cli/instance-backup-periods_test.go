package cli

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The CLI sets and names periods from the table the API hands the dashboard.
func TestSchedulePeriodsTableDrivesTheCLI(t *testing.T) {
	for job, periods := range core.SchedulePeriods {
		for period, want := range periods {
			enabled, cron := false, ""
			if err := applyPeriod(job, job, period, &enabled, &cron); err != nil || !enabled || cron != want {
				t.Errorf("applyPeriod(%s, %s) = %v %q, %v; want %q", job, period, enabled, cron, err, want)
			}
			if got := describeJob(job, true, want); got != period+" ("+want+")" {
				t.Errorf("describeJob(%s, %s) = %q", job, want, got)
			}
		}
	}
}
