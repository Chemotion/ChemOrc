package backup

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// The snapshot lists say where each set is: a full set here that the
// remote place lacks is not sent yet, a database-only set stays here, and
// a set there only is there.
func TestSnapshotsSayWhereTheyAre(t *testing.T) {
	resticTestSetup(t)
	writeSet(t, "20261129-020000")
	writeSet(t, "20261130-020000")
	writeDBSet(t, "20261130-120000")
	sets, err := GetSnapshotsInfo("inst1")
	if err != nil {
		t.Fatal(err)
	}
	// no remote place: all here
	if err := MarkSnapshotsWhere("inst1", sets); err != nil {
		t.Fatal(err)
	}
	for _, s := range sets {
		if s.Where != core.BackupWhereHere {
			t.Errorf("no place: %s is %q", s.TimestampStr, s.Where)
		}
	}

	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	f.repos[l.Location] = []ResticSnapshotInfo{
		remoteSetAt("cccc0001", "inst1-123", "20261129-020000", 0),
		remoteSetAt("cccc0002", "inst1-123", "20261001-020000", 0),
	}
	if err := MarkSnapshotsWhere("inst1", sets); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"20261129-020000": core.BackupWhereBoth, "20261130-020000": core.BackupWhereUnsent, "20261130-120000": core.BackupWhereHere}
	for _, s := range sets {
		if s.Where != want[s.TimestampStr] {
			t.Errorf("%s is %q, want %q", s.TimestampStr, s.Where, want[s.TimestampStr])
		}
	}
	there, err := RemoteSnapshots("inst1")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range there {
		got[s.Stamp] = s.Where
	}
	if got["20261129-020000"] != core.BackupWhereBoth || got["20261001-020000"] != core.BackupWhereThere {
		t.Errorf("there: %v", got)
	}

	// the place can't be read: nobody knows
	delete(f.repos, l.Location)
	f.fail = l.Location
	if err := MarkSnapshotsWhere("inst1", sets); err == nil || slices.ContainsFunc(sets, func(s SnapshotInfo) bool { return s.Where != "" }) {
		t.Errorf("an unreadable place: %v, %+v", err, sets)
	}
}

// The archive lists say where each archive is: kept here and there, one not
// copied yet is marked; kept only there, they are there; the remote list
// tells which archives are here too.
func TestArchivesSayWhereTheyAre(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	l := s3Location()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindArchive, l)
	f := newFakeRepos(t)
	day := 24 * time.Hour
	copied, fresh := archiveAt("aaaa0001", 5*day), archiveAt("aaaa0002", day)
	f.repos["/repo"] = []ResticSnapshotInfo{copied, fresh}
	there := copied
	there.ID = "bbbb0001"
	f.repos[l.Location] = []ResticSnapshotInfo{there, archiveAt("bbbb0009", 40*day)}

	here, err := ResticSnapshots("inst1")
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkArchivesWhere("inst1", here); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range here {
		got[a.ID] = a.Where
	}
	if got["aaaa0001"] != core.BackupWhereBoth || got["aaaa0002"] != core.BackupWhereUnsent {
		t.Errorf("here: %v", got)
	}
	remote, err := RemoteArchives("inst1")
	if err != nil {
		t.Fatal(err)
	}
	got = map[string]string{}
	for _, a := range remote {
		got[a.ID] = a.Where
	}
	if got["bbbb0001"] != core.BackupWhereBoth || got["bbbb0009"] != core.BackupWhereThere {
		t.Errorf("there: %v", got)
	}

	// kept only there: the list is the place's
	l.Local = false
	remotePlaceSetup(t, core.BackupKindArchive, l)
	only, err := ResticSnapshots("inst1")
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkArchivesWhere("inst1", only); err != nil || len(only) != 2 || only[0].Where != core.BackupWhereThere {
		t.Errorf("kept only there: %v, %+v", err, only)
	}
}

// A remote place that doesn't answer holds up no list: after the bound the
// where-marks stay empty and the error says how long it was given. The
// restic call carries the bound too, so its container ends.
func TestWhereMarksDoNotWaitForASlowPlace(t *testing.T) {
	resticTestSetup(t)
	writeSet(t, "20261130-020000")
	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	// the slow call answers only when it is ended; the files it was given
	// are there while it runs
	var args []string
	var given []string
	restoreSlow := resticTestStubExecContext(func(ctx context.Context, _ io.Reader, _ string, a ...string) ([]byte, error) {
		if slices.Contains(a, "snapshots") {
			args = a
			given, _ = filepath.Glob(filepath.Join(core.WorkDir, ".restic-password-*"))
			<-ctx.Done()
			return nil, errors.New("signal: killed")
		}
		return []byte("[]"), nil
	})
	t.Cleanup(restoreSlow)
	t.Cleanup(resticTestStubVirtualizer(func(string, []string) error { return nil }))
	orig := whereTimeout
	t.Cleanup(func() { whereTimeout = orig })
	whereTimeout = 50 * time.Millisecond

	sets, err := GetSnapshotsInfo("inst1")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	err = MarkSnapshotsWhere("inst1", sets)
	var slow WhereTimeoutError
	if !errors.As(err, &slow) || slow.Seconds != 1 || sets[0].Where != "" {
		t.Fatalf("a slow place: %v, %+v", err, sets)
	}
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("waited %v", took)
	}
	// the docker run was ended and its files removed before the answer
	if len(given) != 1 {
		t.Errorf("the password file of the call: %v", given)
	}
	if left, _ := filepath.Glob(filepath.Join(core.WorkDir, ".restic-password-*")); len(left) != 0 {
		t.Errorf("files of the ended call left behind: %v", left)
	}
	if i := slices.Index(args, "--entrypoint"); i < 0 || args[i+1] != "timeout" {
		t.Errorf("restic runs without a bound: %v", args)
	}
	// a read that may be ended leaves no lock behind
	if !slices.Contains(args, "--no-lock") {
		t.Errorf("restic snapshots takes a lock: %v", args)
	}
	restoreSlow()

	// restic ended by its own bound is the same, whichever way it ends:
	// timeout's own status, restic's when it is told to stop, or the signal
	for _, status := range []string{"exit status 124", "exit status 130", "exit status 143"} {
		t.Cleanup(resticTestStubExec(func(_ string, _ io.Reader, _ string, a ...string) ([]byte, error) {
			if slices.Contains(a, "snapshots") {
				return nil, errors.New(status)
			}
			return nil, nil
		}))
		if err := MarkSnapshotsWhere("inst1", sets); !errors.As(err, &slow) || sets[0].Where != "" {
			t.Errorf("restic timed out (%s): %v, %+v", status, err, sets)
		}
	}
	// another failure is not a slow place
	t.Cleanup(resticTestStubExec(func(_ string, _ io.Reader, _ string, a ...string) ([]byte, error) {
		if slices.Contains(a, "snapshots") {
			return []byte("Fatal: unable to open repository"), errors.New("exit status 1")
		}
		return nil, nil
	}))
	if err := MarkSnapshotsWhere("inst1", sets); err == nil || errors.As(err, &slow) {
		t.Errorf("a failing place: %v", err)
	}
}

// Under --dry-run the remote place is not read: the where-marks are left
// empty, the error says why, and a dry-run prune keeps what the place may
// lack without warning that sending failed.
func TestDryRunDoesNotReadThePlace(t *testing.T) {
	resticTestSetup(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepDaysKey), 0)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepWeeklyKey), 0)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepMonthlyKey), 0)
	old := time.Now().AddDate(0, 0, -3).Format(core.FileStampLayout)
	writeSet(t, old)
	writeSet(t, time.Now().Format(core.FileStampLayout))
	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	if err := SetPlaceRetention("inst1", core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote), Retention{KeepDays: 30}); err != nil {
		t.Fatal(err)
	}
	al := s3Location()
	al.Local = true
	remotePlaceSetup(t, core.BackupKindArchive, al)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })

	sets, err := GetSnapshotsInfo("inst1")
	if err != nil {
		t.Fatal(err)
	}
	if err := MarkSnapshotsWhere("inst1", sets); !errors.Is(err, ErrPlaceNotReadDryRun) || sets[0].Where != "" {
		t.Errorf("snapshots under --dry-run: %v, %+v", err, sets)
	}
	archives := []ResticSnapshotInfo{archiveAt("a1", time.Hour)}
	if err := MarkArchivesWhere("inst1", archives); !errors.Is(err, ErrPlaceNotReadDryRun) || archives[0].Where != "" {
		t.Errorf("archives under --dry-run: %v, %+v", err, archives)
	}
	deleted, unsent, err := PruneSnapshots("inst1")
	if err != nil || deleted != 0 || len(unsent) != 0 {
		t.Errorf("a dry-run prune: deleted %d, unsent %v, %v", deleted, unsent, err)
	}
}
