package backup

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// Freshness: how old an instance's newest backups are, and
// whether that is older than its schedule promises. It complements the
// memory of failed scheduled jobs (core.RecordCronFailure): a job that
// fails says so; a job that never runs (no schedule, a crontab lost with a
// machine, cron itself off) shows only here.

// Freshness is the age of an instance's newest full snapshot and of its
// newest archive, and whether either is overdue (Stale, with Warning saying
// why). Times are nil when there is none.
type Freshness struct {
	Instance string     `json:"instance"`
	Snapshot *time.Time `json:"snapshot"`
	Archive  *time.Time `json:"archive"`
	// SnapshotAge and ArchiveAge say the ages in words ("3 days"); "" for none.
	SnapshotAge string `json:"snapshotAge"`
	ArchiveAge  string `json:"archiveAge"`
	// Scheduled: a snapshot or archive job (the instance's own or the "all
	// instances" one) is recorded; Limit says the age that is overdue, in
	// words, per kind when scheduled.
	Scheduled bool   `json:"scheduled"`
	Limit     string `json:"limit"`
	Retired   bool   `json:"retired"`
	Stale     bool   `json:"stale"`
	Warning   string `json:"warning"`
}

// staleDefault is the limit without a schedule.
const staleDefault = time.Duration(core.BackupStaleDays) * 24 * time.Hour

// WriteArchiveStamp records, in the archive folder of the instance whose
// internal name is internal, the time of its newest archive
// (core.ArchiveStampFilename): restic keeps its own files private.
func WriteArchiveStamp(internal string, at time.Time) error {
	if core.DryRun() {
		return nil
	}
	return os.WriteFile(filepath.Join(core.InstanceArchiveDir(internal), core.ArchiveStampFilename), []byte(at.Format(time.RFC3339)+"\n"), 0644)
}

// readArchiveStamp is the time WriteArchiveStamp recorded in the archive
// folder dir; nil without one.
func readArchiveStamp(dir string) *time.Time {
	content, err := os.ReadFile(filepath.Join(dir, core.ArchiveStampFilename))
	if err != nil {
		return nil
	}
	line, _, _ := strings.Cut(string(content), "\n")
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(line))
	if err != nil {
		return nil
	}
	return &at
}

// newestFullSnapshot is the time of the newest full snapshot of givenName;
// nil without one.
func newestFullSnapshot(givenName string) *time.Time {
	all, err := GetSnapshotsInfo(givenName)
	if err != nil {
		return nil
	}
	for _, s := range all { // newest first
		if s.Full {
			at := s.Time
			return &at
		}
	}
	return nil
}

// HumanAge says d in words, in its largest whole unit ("3 days", "1 hour").
func HumanAge(d time.Duration) string {
	unit := func(n int, word string) string {
		if n == 1 {
			return "1 " + word
		}
		return strconv.Itoa(n) + " " + word + "s"
	}
	switch {
	case d >= 24*time.Hour:
		return unit(int(d/(24*time.Hour)), "day")
	case d >= time.Hour:
		return unit(int(d/time.Hour), "hour")
	default:
		return unit(int(d/time.Minute), "minute")
	}
}

// shorterInterval is the shorter of a and the interval of a cron job that
// is on (0: none).
func shorterInterval(a time.Duration, on bool, cron string) time.Duration {
	if !on {
		return a
	}
	if b := CronInterval(cron); b > 0 && (a == 0 || b < a) {
		return b
	}
	return a
}

// BackupFreshness says how fresh the backups of givenName are at now. The
// limit: twice the interval of the snapshot job and of the archive job,
// each for its own kind, the instance's or the "all instances" one, the
// shorter; without either, core.BackupStaleDays for the newer of both.
// An instance without any backup counts from when it was made (the time of
// its compose.yml). A retired instance is never stale: it keeps no
// schedule.
func BackupFreshness(givenName string, now time.Time) Freshness {
	f := Freshness{Instance: givenName, Retired: core.IsRetired(givenName)}
	internal := core.GetInternalName(givenName)
	f.Snapshot = newestFullSnapshot(givenName)
	f.Archive = readArchiveStamp(core.InstanceArchiveDir(internal))
	if f.Snapshot != nil {
		f.SnapshotAge = HumanAge(now.Sub(*f.Snapshot))
	}
	if f.Archive != nil {
		f.ArchiveAge = HumanAge(now.Sub(*f.Archive))
	}

	own, all := RecordedSchedule(givenName), RecordedAllInstancesSchedule()
	snapEvery := shorterInterval(shorterInterval(0, own.SnapshotEnabled, own.SnapshotCron), all.SnapshotEnabled, all.SnapshotCron)
	archEvery := shorterInterval(shorterInterval(0, own.ArchiveEnabled, own.ArchiveCron), all.ArchiveEnabled, all.ArchiveCron)
	f.Scheduled = snapEvery > 0 || archEvery > 0

	// since: how long the instance has had to be backed up
	since := now
	if info, err := os.Stat(core.WorkDir.Join(core.InstancesWord, internal, core.ComposeFilename).String()); err == nil {
		since = info.ModTime()
	}
	overdue := func(newest *time.Time, limit time.Duration) (bool, string) {
		if newest == nil {
			return now.Sub(since) > limit, "none yet"
		}
		return now.Sub(*newest) > limit, HumanAge(now.Sub(*newest)) + " old"
	}
	var why []string
	if !f.Scheduled {
		f.Limit = HumanAge(staleDefault)
		newest := f.Snapshot
		if f.Archive != nil && (newest == nil || f.Archive.After(*newest)) {
			newest = f.Archive
		}
		if late, age := overdue(newest, staleDefault); late {
			why = append(why, core.ToSprintf("newest backup %s, none scheduled", age))
		}
	} else {
		var limits []string
		for _, kind := range []struct {
			what   string
			newest *time.Time
			every  time.Duration
		}{{"full snapshot", f.Snapshot, snapEvery}, {"archive", f.Archive, archEvery}} {
			if kind.every == 0 {
				continue
			}
			limits = append(limits, kind.what+" "+HumanAge(2*kind.every))
			if late, age := overdue(kind.newest, 2*kind.every); late {
				why = append(why, core.ToSprintf("newest %s %s, scheduled every %s", kind.what, age, HumanAge(kind.every)))
			}
		}
		f.Limit = strings.Join(limits, ", ")
	}
	if len(why) > 0 && !f.Retired {
		f.Stale = true
		f.Warning = givenName + ": " + strings.Join(why, "; ")
	}
	return f
}

// StaleBackupsWarning is the one line that says which instances (not
// retired) have overdue backups; "" when none has.
func StaleBackupsWarning(now time.Time) string {
	var stale []string
	for _, givenName := range core.AllInstances() {
		if f := BackupFreshness(givenName, now); f.Stale {
			stale = append(stale, f.Warning)
		}
	}
	if len(stale) == 0 {
		return ""
	}
	return core.ToSprintf("Backups are overdue: %s. Take one with `%s instance backup snapshot` (or `--%s`), and check the schedule.",
		strings.Join(stale, " | "), core.CommandForCLI, core.AllInstancesFlag)
}
