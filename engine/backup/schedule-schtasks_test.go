package backup

import (
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// On Windows the schedule is Task Scheduler tasks, one per job, in the
// installation's folder; a changed schedule rewrites them and drops the ones
// that are off. The times are read back from the tasks.
func TestBackupScheduleOnTheTaskScheduler(t *testing.T) {
	instName := "testschedule"
	coretest.SpectraConfigTestFixture(t, instName, "testschedule-123", "")
	f := coretest.UseFakeSchtasks(t)
	folder := `\` + core.SchtasksRootFolder + `\` + core.SchtasksUnkeyedFolder + `\`

	if err := SetBackupSchedule(instName, BackupSchedule{
		SnapshotEnabled: true, SnapshotCron: "0 2 * * *",
		Prunes:         PruneSchedule{SnapshotLocal: JobTime{Enabled: true, Cron: "0 4 * * 0"}},
		ArchiveEnabled: true, ArchiveCron: "0 3 1 * *",
	}); err != nil {
		t.Fatal(err)
	}
	want := []string{folder + "ARCHIVE.testschedule-123", folder + "PRUNE.testschedule-123", folder + "SNAPSHOT.testschedule-123"}
	if got := f.Names(); !slices.Equal(got, want) {
		t.Fatalf("tasks = %v, want %v", got, want)
	}
	for name, when := range map[string]string{
		want[0]: "0 3 1 * *",
		want[1]: "0 4 * * 0",
		want[2]: "0 2 * * *",
	} {
		if got := f.When(name); got != when {
			t.Errorf("%s: %s, want %s", name, got, when)
		}
	}
	// the prune task prunes the snapshots on this computer, and only them
	prune := f.Action(want[1])
	if !strings.HasSuffix(prune, `"--type" "snapshot" "--force""`) || strings.Contains(prune, `"--type" "archive"`) {
		t.Errorf("prune action: %s", prune)
	}
	if snap := f.Action(want[2]); !strings.Contains(snap, `"instance" "backup" "snapshot" "-q" "-i" "testschedule"`) {
		t.Errorf("snapshot action: %s", snap)
	}

	// its time is read from the task; where it can't be, the record's
	f.XML[want[1]] = "<Task></Task>" // the Task Scheduler answered something unreadable
	f.XML[want[0]] = "<Task></Task>"
	got, err := GetBackupSchedule(instName)
	if err != nil || !got.Supported || !got.SnapshotEnabled || got.SnapshotCron != "0 2 * * *" || !got.Prunes.SnapshotLocal.Enabled || !got.ArchiveEnabled {
		t.Errorf("GetBackupSchedule = %+v, %v", got, err)
	}
	if got.Prunes.SnapshotLocal.Cron != "0 4 * * 0" || got.ArchiveCron != "0 3 1 * *" {
		t.Errorf("times from the record: prune %q archive %q", got.Prunes.SnapshotLocal.Cron, got.ArchiveCron)
	}

	// changing the schedule drops the tasks that are off now
	if err := SetBackupSchedule(instName, BackupSchedule{SnapshotEnabled: true, SnapshotCron: "30 * * * *"}); err != nil {
		t.Fatal(err)
	}
	if got := f.Names(); !slices.Equal(got, want[2:]) {
		t.Errorf("tasks after the change = %v", got)
	}
	if got := f.When(want[2]); got != "30 * * * *" {
		t.Errorf("snapshot now %s", got)
	}

	// a time the Task Scheduler can't run is refused before anything is written
	calls := len(f.Calls)
	if err := SetBackupSchedule(instName, BackupSchedule{SnapshotEnabled: true, SnapshotCron: "*/5 * * * *"}); err == nil {
		t.Error("a schedule the Task Scheduler can't run was accepted")
	}
	if len(f.Calls) != calls {
		t.Errorf("schtasks ran for a refused schedule: %v", f.Calls[calls:])
	}

	// removing the instance removes its tasks
	if err := core.RemoveInstanceCronJobs("testschedule-123"); err != nil {
		t.Fatal(err)
	}
	if len(f.Names()) != 0 {
		t.Errorf("tasks left: %v", f.Names())
	}
}
