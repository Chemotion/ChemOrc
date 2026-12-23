package core

import (
	"strconv"
	"strings"
	"testing"
)

// In each period the jobs follow one another: the snapshot, the archive,
// then the prunes of the snapshots here, there, and of the archives here
// and there, so that a prune comes after what it prunes.
func TestSchedulePeriodsKeepTheJobsInOrder(t *testing.T) {
	order := []string{ScheduleJobSnapshot, ScheduleJobArchive, ScheduleJobPrune, ScheduleJobPruneSnapshotRemote, ScheduleJobPruneArchiveLocal, ScheduleJobPruneArchiveRemote}
	for _, period := range []string{"hourly", "daily", "weekly", "monthly"} {
		last := -1
		for _, job := range order {
			f := strings.Fields(SchedulePeriods[job][period])
			minute, errM := strconv.Atoi(f[0])
			hour := 0
			if f[1] != "*" {
				hour, _ = strconv.Atoi(f[1])
			}
			if errM != nil {
				t.Fatalf("%s %s: %q", job, period, SchedulePeriods[job][period])
			}
			if at := hour*60 + minute; at <= last {
				t.Errorf("%s: %s runs at %q, before the job ahead of it", period, job, SchedulePeriods[job][period])
			} else {
				last = at
			}
		}
	}
}
