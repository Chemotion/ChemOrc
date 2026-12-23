package backup

import (
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// pruneScheduleSetup is resticTestSetup with a crontab of its own.
func pruneScheduleSetup(t *testing.T) *string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("no cron on Windows")
	}
	resticTestSetup(t)
	crontab := ""
	t.Cleanup(core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil }))
	return &crontab
}

// Each place of the backups is pruned by a job of its own, at its own time:
// written as its own block, recorded in chem_orc.yml, read back.
func TestEachPlaceHasItsPrune(t *testing.T) {
	crontab := pruneScheduleSetup(t)
	sched := BackupSchedule{Prunes: PruneSchedule{
		SnapshotLocal:  JobTime{Enabled: true, Cron: "0 4 * * *"},
		SnapshotRemote: JobTime{Enabled: true, Cron: "15 4 * * *"},
		ArchiveLocal:   JobTime{Enabled: true, Cron: "30 4 * * 0"},
		ArchiveRemote:  JobTime{Enabled: true, Cron: "45 4 * * 0"},
	}}
	if err := SetBackupSchedule("inst1", sched); err == nil || !strings.Contains(err.Error(), "no remote place") {
		t.Fatalf("a prune of a remote place that isn't there: %v", err)
	}
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		l := s3Location()
		l.Location += "-" + kind
		l.Local = true
		remotePlaceSetup(t, kind, l)
	}
	if err := SetBackupSchedule("inst1", sched); err != nil {
		t.Fatal(err)
	}
	for block, command := range map[string]string{
		"PRUNE":                 "'--type' 'snapshot' '--force'",
		"PRUNE-SNAPSHOT-REMOTE": "'--type' 'snapshot' '--remote' '--force'",
		"PRUNE-ARCHIVE-LOCAL":   "'--type' 'archive' '--force'",
		"PRUNE-ARCHIVE-REMOTE":  "'--type' 'archive' '--remote' '--force'",
	} {
		start := strings.Index(*crontab, "# BEGIN CHEMORC "+block+" FOR inst1-123")
		end := strings.Index(*crontab, "# END CHEMORC "+block+" FOR inst1-123")
		if start < 0 || end < start || !strings.Contains((*crontab)[start:end], "'prune' '-q' '--name' 'inst1' "+command+"\n") {
			t.Errorf("the block %s does not run %s:\n%s", block, command, *crontab)
		}
	}
	got, err := GetBackupSchedule("inst1")
	if err != nil || got.Prunes != sched.Prunes {
		t.Errorf("read back: %+v, %v", got.Prunes, err)
	}
	if rec := ScheduleRecord(RecordedSchedule("inst1")); rec[core.ScheduleJobPrune] != "0 4 * * *" || rec[core.ScheduleJobPruneSnapshotRemote] != "15 4 * * *" ||
		rec[core.ScheduleJobPruneArchiveLocal] != "30 4 * * 0" || rec[core.ScheduleJobPruneArchiveRemote] != "45 4 * * 0" {
		t.Errorf("recorded: %v", rec)
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("the written chem_orc.yml fails its schema: %v", err)
	}

	// a place removed takes its prune with it; the others stay
	if err := RemoveLocation("inst1", core.BackupKindSnapshot); err != nil {
		t.Fatal(err)
	}
	got, _ = GetBackupSchedule("inst1")
	if got.Prunes.SnapshotRemote.Enabled || !got.Prunes.ArchiveRemote.Enabled || !got.Prunes.SnapshotLocal.Enabled || strings.Contains(*crontab, "PRUNE-SNAPSHOT-REMOTE") {
		t.Errorf("after the place went: %+v\n%s", got.Prunes, *crontab)
	}
}

// The schedule of every instance prunes the remote places too: each
// instance that has one, by its own retention.
func TestAllInstancesPruneTheRemotePlaces(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	crontab := pruneScheduleSetup(t)
	if err := SetAllInstancesSchedule(BackupSchedule{Prunes: PruneSchedule{SnapshotRemote: JobTime{Enabled: true, Cron: "15 4 * * *"}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(*crontab, "'prune' '-q' '--all-instances' '--type' 'snapshot' '--remote' '--force'") {
		t.Errorf("crontab:\n%s", *crontab)
	}
}

// A prune of the archives here leaves those kept only at the remote place
// alone; the prune of the remote place prunes them, by its retention.
func TestArchivePrunesByPlace(t *testing.T) {
	resticTestSetup(t)
	l := s3Location()
	remotePlaceSetup(t, core.BackupKindArchive, l)
	if err := SetPlaceRetention("inst1", "archive-remote", Retention{KeepDays: 1}); err != nil {
		t.Fatal(err)
	}
	f := newFakeRepos(t)
	day := 24 * time.Hour
	f.repos[l.Location] = []ResticSnapshotInfo{archiveAt("aaaa0002", day/2), archiveAt("aaaa0001", 300*day)}
	if _, err := ResticPrune("inst1"); err != nil || len(f.calls) != 0 {
		t.Errorf("the prune here: %v, %v", err, f.calls)
	}
	if err := PruneRemote("inst1", core.BackupKindArchive); err != nil || !f.called(l.Location+" forget aaaa0001 --prune") {
		t.Errorf("the prune there: %v, %v", err, f.calls)
	}
}
