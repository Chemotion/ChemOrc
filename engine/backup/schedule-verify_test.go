package backup

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func mockCrontabFor(t *testing.T) *string {
	t.Helper()
	var crontab string
	origRead, origWrite := core.ReadCrontab, core.WriteCrontab
	t.Cleanup(func() { core.ReadCrontab, core.WriteCrontab = origRead, origWrite })
	core.ReadCrontab = func() (string, error) { return crontab, nil }
	core.WriteCrontab = func(content string) error { crontab = content; return nil }
	return &crontab
}

// With verify on, the scheduled snapshot runs `snapshot --verify`; off, it
// doesn't. The setting is recorded in chem_orc.yml and read back, and only
// the snapshot job carries it.
func TestScheduledSnapshotVerify(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "vinst", "vinst-123", "")
	crontab := mockCrontabFor(t)

	on := BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *", SnapshotVerify: true, Prunes: PruneSchedule{SnapshotLocal: JobTime{Enabled: true, Cron: "0 4 * * *"}}}
	if err := SetBackupSchedule("vinst", on); err != nil {
		t.Fatal(err)
	}
	snapshotLine := ""
	for line := range strings.SplitSeq(*crontab, "\n") {
		if strings.Contains(line, "'snapshot' '-q'") {
			snapshotLine = line
		}
		if strings.Contains(line, "prune") && strings.Contains(line, "--verify") {
			t.Errorf("a prune job runs with --verify: %s", line)
		}
	}
	if !strings.Contains(snapshotLine, "--verify") {
		t.Errorf("the scheduled snapshot lacks --verify:\n%s", *crontab)
	}
	got, err := GetBackupSchedule("vinst")
	if err != nil || !got.SnapshotVerify {
		t.Errorf("read back: verify=%v err=%v", got.SnapshotVerify, err)
	}
	if rec := core.Conf.GetString(InstanceScheduleKey("vinst") + ".snapshot_verify"); rec != "true" {
		t.Errorf("recorded snapshot_verify = %q, want true", rec)
	}

	off := on
	off.SnapshotVerify = false
	if err := SetBackupSchedule("vinst", off); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(*crontab, "--verify") {
		t.Errorf("verify is off but the crontab has --verify:\n%s", *crontab)
	}
	if got, _ := GetBackupSchedule("vinst"); got.SnapshotVerify {
		t.Error("verify reads back on after it was turned off")
	}
}

// Verify without a scheduled snapshot means nothing: it is not recorded.
func TestScheduleVerifyNeedsASnapshotJob(t *testing.T) {
	record := ScheduleRecord(BackupSchedule{SnapshotVerify: true, ArchiveEnabled: true, ArchiveCron: "0 3 * * *"})
	if _, has := record["snapshot_verify"]; has {
		t.Errorf("record = %v", record)
	}
	record = ScheduleRecord(BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *", SnapshotVerify: true})
	if record["snapshot_verify"] != true {
		t.Errorf("record = %v", record)
	}
	if !ScheduleFromRecord(record).SnapshotVerify {
		t.Error("the recorded verify is not read back")
	}
}

// The "all instances" schedule takes it too.
func TestAllInstancesScheduleVerify(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	coretest.SpectraConfigTestFixture(t, "vinst", "vinst-123", "")
	crontab := mockCrontabFor(t)
	if err := SetAllInstancesSchedule(BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *", SnapshotVerify: true}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*crontab, "snapshot") || !strings.Contains(*crontab, "--verify") {
		t.Errorf("crontab:\n%s", *crontab)
	}
	if got, _ := GetAllInstancesSchedule(); !got.SnapshotVerify {
		t.Error("the all-instances verify is not read back")
	}
}
