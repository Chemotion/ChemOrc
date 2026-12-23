package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestCronInterval(t *testing.T) {
	day := 24 * time.Hour
	for expr, want := range map[string]time.Duration{
		"0 2 * * *":      day,
		"*/15 * * * *":   15 * time.Minute,
		"0 3 * * 0":      7 * day,
		"0 3 * * 7":      7 * day, // 7 is Sunday too
		"0 2 * * 1-5":    3 * day, // Friday to Monday
		"0 2 * * 1-5/2":  3 * day, // Mon, Wed, Fri
		"0 0 * * 6,0":    6 * day, // Sunday to Saturday
		"0 1,13 * * *":   12 * time.Hour,
		"0 9-17/4 * * *": 16 * time.Hour, // 9, 13, 17
		"0 5/12 * * *":   12 * time.Hour, // 5, 17
		"30 4 1 * *":     31 * day,
		"0 0 1 1 *":      365 * day,
		// January and July: 31 July to 1 January
		"15 3 * 1,7 *": time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Sub(time.Date(2025, 7, 31, 0, 0, 0, 0, time.UTC)),
		// unreadable, or never runs: none
		"bad":             0,
		"0 25 * * *":      0,
		"0 2 30 2 *":      0,
		"0 2 * * */0":     0,
		"0 0 1 1 * extra": 0,
	} {
		if got := CronInterval(expr); got != want {
			t.Errorf("CronInterval(%q) = %v, want %v", expr, got, want)
		}
	}
	// both day fields restricted: a day matching either runs (the 1st, the
	// 15th and every Monday)
	if got := CronInterval("0 0 1,15 * 1"); got <= 0 || got > 7*day {
		t.Errorf("day of month or week: %v", got)
	}
}

// freshnessFixture is instance main (main-123) made 30 days ago.
func freshnessFixture(t *testing.T, now time.Time) {
	t.Helper()
	coretest.SpectraConfigTestFixture(t, "main", "main-123", "")
	compose := core.WorkPath(core.InstancesWord, "main-123", core.ComposeFilename)
	if err := os.WriteFile(compose, []byte("services: {}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	made := now.Add(-30 * 24 * time.Hour)
	_ = os.Chtimes(compose, made, made)
}

// fullSetAt writes a full snapshot set of main-123 taken at at.
func fullSetAt(t *testing.T, at time.Time) {
	t.Helper()
	dir := core.InstanceBackupDir("main-123")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(dir, "main-123-4.1.0-"+at.Format(core.FileStampLayout))
	coretest.WriteFullSetParts(t, prefix)
	_ = os.WriteFile(prefix+core.SnapshotDBSuffix, coretest.FakeDumpGz(), 0600)
	_ = os.WriteFile(prefix+core.SnapshotDataSuffix, coretest.FakeTarGz("x"), 0600)
}

func TestBackupFreshness(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	now := time.Now()
	freshnessFixture(t, now)

	// nothing at all, made 30 days ago, no schedule: overdue
	f := BackupFreshness("main", now)
	if !f.Stale || f.Scheduled || f.Snapshot != nil || f.Archive != nil || !strings.Contains(f.Warning, "none yet") || f.Limit != "7 days" {
		t.Errorf("no backups: %+v", f)
	}

	// a full snapshot 3 days ago: fresh without a schedule
	fullSetAt(t, now.Add(-3*24*time.Hour))
	f = BackupFreshness("main", now)
	if f.Stale || f.Snapshot == nil || f.SnapshotAge != "3 days" {
		t.Errorf("3-day-old snapshot: %+v", f)
	}

	// a daily snapshot schedule: 3 days is more than twice a day
	crontab := ""
	t.Cleanup(core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil }))
	if err := SetBackupSchedule("main", BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *"}); err != nil {
		t.Fatal(err)
	}
	f = BackupFreshness("main", now)
	if !f.Stale || !f.Scheduled || !strings.Contains(f.Warning, "full snapshot 3 days old, scheduled every 1 day") || f.Limit != "full snapshot 2 days" {
		t.Errorf("daily schedule: %+v", f)
	}
	if !f.SnapshotOverdue || f.ArchiveOverdue {
		t.Errorf("only the scheduled snapshot is overdue: %+v", f)
	}
	// the "all instances" schedule archives weekly; the archive was never made
	if err := SetAllInstancesSchedule(BackupSchedule{ArchiveEnabled: true, ArchiveCron: "0 3 * * 0"}); err != nil {
		t.Fatal(err)
	}
	f = BackupFreshness("main", now)
	if !strings.Contains(f.Warning, "newest archive none yet, scheduled every 7 days") {
		t.Errorf("weekly archive: %+v", f)
	}
	if !f.SnapshotOverdue || !f.ArchiveOverdue {
		t.Errorf("an instance older than twice the week, never archived, is overdue: %+v", f)
	}

	// a fresh snapshot and archive: nothing overdue, one warning line for none
	fullSetAt(t, now.Add(-time.Hour))
	if err := os.MkdirAll(core.InstanceArchiveDir("main-123"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := WriteArchiveStamp("main-123", now.Add(-2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	f = BackupFreshness("main", now)
	if f.Stale || f.ArchiveAge != "2 hours" || f.SnapshotAge != "1 hour" {
		t.Errorf("fresh: %+v", f)
	}
	if w := StaleBackupsWarning(now); w != "" {
		t.Errorf("warning for fresh backups: %s", w)
	}

	// later: one line naming the instance
	later := now.Add(10 * 24 * time.Hour)
	if w := StaleBackupsWarning(later); !strings.HasPrefix(w, "Backups are overdue: main: ") || strings.Count(w, "\n") != 0 {
		t.Errorf("warning: %q", w)
	}

	// a retired instance is never overdue
	core.SetRetired("main", &core.Retired{Since: "2026-12-01", ReplacedBy: "other"})
	if f := BackupFreshness("main", later); f.Stale || f.SnapshotOverdue || f.ArchiveOverdue || !f.Retired {
		t.Errorf("retired: %+v", f)
	}
}

// A freshly made instance without backups is not yet overdue.
func TestBackupFreshness_NewInstance(t *testing.T) {
	now := time.Now()
	freshnessFixture(t, now)
	compose := core.WorkPath(core.InstancesWord, "main-123", core.ComposeFilename)
	_ = os.Chtimes(compose, now, now)
	if f := BackupFreshness("main", now.Add(24*time.Hour)); f.Stale {
		t.Errorf("a day-old instance: %+v", f)
	}
}

func TestHumanAge(t *testing.T) {
	for d, want := range map[time.Duration]string{
		30 * time.Second: "0 minutes", time.Minute: "1 minute", 90 * time.Minute: "1 hour",
		23 * time.Hour: "23 hours", 47 * time.Hour: "1 day", 48 * time.Hour: "2 days", 10 * 24 * time.Hour: "10 days",
	} {
		if got := HumanAge(d); got != want {
			t.Errorf("HumanAge(%v) = %q, want %q", d, got, want)
		}
	}
}
