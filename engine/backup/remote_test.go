package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// fakeRepos answers restic's calls for several repositories at once (by
// what follows -r: "/repo" here, a location there), keeping their snapshots.
type fakeRepos struct {
	t      *testing.T
	repos  map[string][]ResticSnapshotInfo
	calls  []string // "<repository> <command> <arguments>"
	mounts []string
	next   int
	fail   string // a repository whose every call fails
}

func newFakeRepos(t *testing.T) *fakeRepos {
	f := &fakeRepos{t: t, repos: map[string][]ResticSnapshotInfo{}}
	t.Cleanup(resticTestStubExec(f.answer))
	t.Cleanup(resticTestStubVirtualizer(func(string, []string) error { return nil }))
	return f
}

func (f *fakeRepos) answer(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
	i := slices.Index(args, "-r")
	if i < 0 {
		return nil, nil // busybox
	}
	for j, a := range args[:i] {
		if a == "-v" {
			f.mounts = append(f.mounts, args[j+1])
		}
	}
	where, rest := args[i+1], args[i+2:]
	for len(rest) > 0 && strings.HasPrefix(rest[0], "-") {
		if rest[0] == "--no-lock" {
			rest = rest[1:]
		} else {
			rest = rest[2:]
		}
	}
	cmd, params := rest[0], rest[1:]
	f.calls = append(f.calls, strings.TrimSpace(where+" "+strings.Join(rest, " ")))
	if where == f.fail {
		return []byte("Fatal: unable to open repository"), errors.New("exit status 1")
	}
	switch cmd {
	case "snapshots":
		out, _ := json.Marshal(f.repos[where])
		return out, nil
	case "copy":
		for _, id := range params[4:] {
			for _, a := range f.repos["/repo"] {
				if a.ID == id {
					a.ID = "copy-" + id
					f.repos[where] = append(f.repos[where], a)
				}
			}
		}
	case "backup":
		f.next++
		s := ResticSnapshotInfo{ID: fmt.Sprintf("%08x", f.next), Time: time.Now()}
		for k := 0; k < len(params); k++ {
			switch params[k] {
			case "--host":
				s.Hostname, k = params[k+1], k+1
			case "--tag":
				s.Tags, k = append(s.Tags, params[k+1]), k+1
			default:
				s.Paths = append(s.Paths, params[k])
			}
		}
		f.repos[where] = append(f.repos[where], s)
	case "forget":
		f.repos[where] = slices.DeleteFunc(f.repos[where], func(a ResticSnapshotInfo) bool { return slices.Contains(params, a.ID) })
	case "restore":
		var stage string
		for j, a := range args {
			if dir, ok := strings.CutSuffix(a, ":/restore"); ok && args[j-1] == "-v" {
				stage = dir
			}
		}
		for _, a := range f.repos[where] {
			if a.ID != params[0] {
				continue
			}
			for _, p := range a.Paths {
				file := filepath.Join(stage, filepath.FromSlash(p))
				if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
					f.t.Fatal(err)
				}
				if err := os.WriteFile(file, []byte("content of "+filepath.Base(p)), 0o600); err != nil {
					f.t.Fatal(err)
				}
			}
		}
	}
	return nil, nil
}

// called reports whether a call starts with prefix.
func (f *fakeRepos) called(prefix string) bool {
	return slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

// remotePlaceSetup stores a place of kind for inst1 (inst1-123), kept here
// too or not, with the instance's password.
func remotePlaceSetup(t *testing.T, kind string, l RemotePlace) {
	t.Helper()
	if err := os.MkdirAll(placeDir("inst1-123", kind), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := savePlace("inst1-123", kind, l); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, "inst1-123", "test-password")
}

func archiveAt(id string, age time.Duration) ResticSnapshotInfo {
	return ResticSnapshotInfo{ID: id, Time: time.Now().Add(-age), Hostname: "chemorc-inst1-123", Paths: []string{"/archive"}}
}

// stubTake makes the snapshot of a run write the set stamp (counting the
// takes).
func stubTake(t *testing.T, stamp string) *int {
	t.Helper()
	takes := 0
	orig := takeSnapshot
	t.Cleanup(func() { takeSnapshot = orig })
	takeSnapshot = func(_, portion string) (SnapshotSet, error) {
		takes++
		if portion == core.PortionDB {
			return writeDBSet(t, stamp), nil
		}
		return writeSet(t, stamp), nil
	}
	return &takes
}

// writeDBSet writes the dump of a database-only set of inst1-123.
func writeDBSet(t *testing.T, stamp string) SnapshotSet {
	t.Helper()
	dir := core.InstanceBackupDir("inst1-123")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	set := SnapshotSet{Stamp: stamp, Dir: dir, DB: filepath.Join(dir, "inst1-123-4.0.0-"+stamp+".sql.gz")}
	if err := os.WriteFile(set.DB, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return set
}

// Archives kept here and there: the run makes the archive here and copies
// what is not there yet, as far as the place keeps it, with no second dump;
// nothing is pruned. Kept only there, it is made there and nothing is copied.
func TestArchiveRunCopiesWhatIsNotThere(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	l := s3Location()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindArchive, l)
	if err := SetPlaceRetention("inst1", "archive-remote", Retention{KeepDays: 30}); err != nil {
		t.Fatal(err)
	}
	f := newFakeRepos(t)
	day := 24 * time.Hour
	copied := archiveAt("aaaa0002", 5*day)
	f.repos["/repo"] = []ResticSnapshotInfo{archiveAt("aaaa0001", 400*day), copied, archiveAt("aaaa0003", day)}
	there := copied
	there.ID = "bbbb0002"
	f.repos[l.Location] = []ResticSnapshotInfo{there}
	orig := makeArchive
	t.Cleanup(func() { makeArchive = orig })
	made := 0
	makeArchive = func(string) error {
		made++
		f.repos["/repo"] = append(f.repos["/repo"], archiveAt("aaaa0004", 0))
		return nil
	}

	if err := InstanceArchive("inst1"); err != nil {
		t.Fatalf("%v; calls %v", err, f.calls)
	}
	if made != 1 || !f.called(l.Location+" copy --from-repo "+core.RemoteFromRepoMount+" --from-password-file "+core.ResticPasswordMount+" aaaa0004 aaaa0003") {
		t.Errorf("made %d; the copy: %v", made, f.calls)
	}
	if !slices.ContainsFunc(f.mounts, func(m string) bool { return strings.HasSuffix(m, "/archive:"+core.RemoteFromRepoMount) }) {
		t.Errorf("the archives here were not mounted for the copy: %v", f.mounts)
	}
	if f.called(l.Location+" forget") || f.called("/repo forget") {
		t.Errorf("a run pruned: %v", f.calls)
	}
	// nothing new there: nothing copied
	f.calls = nil
	makeArchive = func(string) error { return nil }
	if err := InstanceArchive("inst1"); err != nil || f.called(l.Location+" copy") {
		t.Errorf("again: %v, %v", err, f.calls)
	}

	// kept only there: made there, nothing copied
	l.Local = false
	remotePlaceSetup(t, core.BackupKindArchive, l)
	f.calls = nil
	if err := InstanceArchive("inst1"); err != nil || len(f.calls) != 0 {
		t.Errorf("kept only there: %v, %v", err, f.calls)
	}
}

func TestPendingArchivesSkipWhatThePlacePrunes(t *testing.T) {
	day := 24 * time.Hour
	old, recent := archiveAt("aaaa0001", 400*day), archiveAt("aaaa0002", day)
	if got := pendingArchives([]ResticSnapshotInfo{recent, old}, nil, time.Now(), Retention{KeepDays: 30}); !slices.Equal(got, []string{"aaaa0002"}) {
		t.Errorf("pending = %v", got)
	}
}

// writeSet writes the files of a full set of inst1-123 into its backup folder.
func writeSet(t *testing.T, stamp string) SnapshotSet {
	t.Helper()
	dir := core.InstanceBackupDir("inst1-123")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	set := SnapshotSet{Stamp: stamp, Dir: dir}
	for _, p := range []struct {
		field  *string
		suffix string
	}{{&set.DB, ".sql.gz"}, {&set.Data, ".data.tar.gz"}, {&set.Folder, ".folder.tar.gz"}, {&set.Settings, ".settings.yml"}} {
		*p.field = filepath.Join(dir, "inst1-123-4.0.0-"+stamp+p.suffix)
		if err := os.WriteFile(*p.field, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return set
}

// Snapshots kept here and there: the run sends the one set it took, which
// stays here; nothing is pruned there.
func TestSnapshotRunSendsTheSetItTook(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	takes := stubTake(t, "20261201-020000")

	if err := InstanceSnapshot("inst1", core.PortionFull); err != nil {
		t.Fatalf("%v; calls %v", err, f.calls)
	}
	want := l.Location + " backup --host chemorc-inst1-123 --tag " + core.RemoteSnapshotTag + " --tag 20261201-020000 " + core.RemoteSnapshotMount + "/inst1-123-4.0.0-20261201-020000.sql.gz"
	if *takes != 1 || !f.called(want) {
		t.Errorf("%d takes; the send: %v", *takes, f.calls)
	}
	if f.called(l.Location + " forget") {
		t.Errorf("the run pruned the place: %v", f.calls)
	}
	if sets, _ := SnapshotsIn(core.InstanceBackupDir("inst1-123"), "inst1-123"); len(sets) != 1 {
		t.Errorf("here: %+v", sets)
	}
	remote, err := RemoteSnapshots("inst1")
	if err != nil || len(remote) != 1 || remote[0].Stamp != "20261201-020000" || !remote[0].Full || remote[0].ELNVersion != "4.0.0" || !remote[0].Keep {
		t.Errorf("at the place: %+v, %v", remote, err)
	}
	if want, _ := time.ParseInLocation(core.FileStampLayout, "20261201-020000", time.Local); len(remote) == 1 && !remote[0].Time.Equal(want) {
		t.Errorf("the set there has the time %v, not its own", remote[0].Time)
	}
}

// Kept only there: the set passes through the backup folder, is sent and
// removed here.
func TestSnapshotRunKeptOnlyThere(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	takes := stubTake(t, "20261201-020000")
	if err := InstanceSnapshot("inst1", core.PortionFull); err != nil {
		t.Fatal(err)
	}
	if *takes != 1 || len(f.repos[l.Location]) != 1 {
		t.Errorf("%d takes, sent %v", *takes, f.calls)
	}
	if sets, _ := SnapshotsIn(core.InstanceBackupDir("inst1-123"), "inst1-123"); len(sets) != 0 {
		t.Errorf("the set stayed here: %+v", sets)
	}
}

// A run sends what an earlier one could not: every full set here that is
// not there. A database-only set never goes, and one there is not sent
// again.
func TestSnapshotRunCatchesUp(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	writeSet(t, "20261129-020000")
	writeSet(t, "20261130-020000")
	writeDBSet(t, "20261130-120000")
	f.repos[l.Location] = []ResticSnapshotInfo{remoteSetAt("cccc0001", "inst1-123", "20261129-020000", 0)}
	stubTake(t, "20261201-020000")
	if err := InstanceSnapshot("inst1", core.PortionFull); err != nil {
		t.Fatal(err)
	}
	var sent []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, l.Location+" backup") {
			sent = append(sent, strings.Fields(c)[7])
		}
	}
	if !slices.Equal(sent, []string{"20261201-020000", "20261130-020000"}) {
		t.Errorf("sent %v; calls %v", sent, f.calls)
	}
	// a database-only run sends nothing
	f.calls = nil
	stubTake(t, "20261201-030000")
	if err := InstanceSnapshot("inst1", core.PortionDB); err != nil || f.called(l.Location) {
		t.Errorf("a database-only run: %v, %v", err, f.calls)
	}
}

// A send that fails fails the run, and leaves the set here for the next
// run, also when the snapshots are kept only there.
func TestSnapshotRunSendFails(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	t.Cleanup(resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, "backup") {
			return []byte("Fatal: unable to save snapshot"), core.ToError("exit status 1")
		}
		return f.answer(dir, stdin, name, args...)
	}))
	stubTake(t, "20261201-020000")
	if err := InstanceSnapshot("inst1", core.PortionFull); err == nil {
		t.Fatal("a failed send passed")
	}
	if sets, _ := SnapshotsIn(core.InstanceBackupDir("inst1-123"), "inst1-123"); len(sets) != 1 {
		t.Errorf("the set did not stay here: %+v", sets)
	}
}

// A set that fails its verification is not sent.
func TestSnapshotRunVerifiesBeforeSending(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	stubTake(t, "20261201-020000")
	orig := verifySnapshot
	t.Cleanup(func() { verifySnapshot = orig })
	verifySnapshot = func(string, string) (VerifyResult, error) { return VerifyResult{OK: false, Reason: "broken"}, nil }
	if err := InstanceSnapshotVerified("inst1", core.PortionFull); err == nil || f.called(l.Location+" backup") {
		t.Errorf("%v; calls %v", err, f.calls)
	}
}

func remoteSetAt(id, internal, stamp string, age time.Duration) ResticSnapshotInfo {
	var paths []string
	for _, suffix := range []string{".sql.gz", ".data.tar.gz", ".folder.tar.gz", ".settings.yml"} {
		paths = append(paths, core.RemoteSnapshotMount+"/"+internal+"-4.0.0-"+stamp+suffix)
	}
	return ResticSnapshotInfo{ID: id, Time: time.Now().Add(-age), Hostname: core.ArchiveHostPrefix + internal, Paths: paths, Tags: []string{core.RemoteSnapshotTag, stamp}}
}

// A set fetched from the place, sent by the instance this one replaced,
// lands in the backup folder named for this one; fetched once.
func TestFetchRemoteSnapshot(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	f.repos[l.Location] = []ResticSnapshotInfo{
		remoteSetAt("cccc0001", "inst1-old", "20261101-020000", 30*24*time.Hour),
		remoteSetAt("cccc0002", "inst1-old", "20261201-020000", time.Hour),
	}
	stamp, err := FetchRemoteSnapshot("inst1", "")
	if err != nil || stamp != "20261201-020000" {
		t.Fatalf("%s, %v; calls %v", stamp, err, f.calls)
	}
	sets, _ := SnapshotsIn(core.InstanceBackupDir("inst1-123"), "inst1-123")
	if len(sets) != 1 || sets[0].TimestampStr != stamp || !sets[0].Full {
		t.Fatalf("here: %+v", sets)
	}
	f.calls = nil
	if again, err := FetchRemoteSnapshot("inst1", "20261201"); err != nil || again != stamp || f.called(l.Location+" restore") {
		t.Errorf("fetched again: %s, %v, %v", again, err, f.calls)
	}
	if _, err := FetchRemoteSnapshot("inst1", "2026"); err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Errorf("an ambiguous target: %v", err)
	}
}

// The place is pruned by its own retention; its newest set always stays.
func TestPruneRemoteSnapshots(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	if err := SetPlaceRetention("inst1", "snapshot-remote", Retention{KeepDays: 1}); err != nil {
		t.Fatal(err)
	}
	f := newFakeRepos(t)
	day := 24 * time.Hour
	f.repos[l.Location] = []ResticSnapshotInfo{
		remoteSetAt("dddd0001", "inst1-123", "20260101-020000", 300*day),
		remoteSetAt("dddd0002", "inst1-123", "20260701-020000", 100*day),
		remoteSetAt("dddd0003", "inst1-123", "20261201-020000", 10*day),
	}
	if err := PruneRemote("inst1", core.BackupKindSnapshot); err != nil {
		t.Fatal(err)
	}
	if !f.called(l.Location+" forget dddd0002 dddd0001 --prune") || len(f.repos[l.Location]) != 1 {
		t.Errorf("the prune: %v", f.calls)
	}
}

func TestPickRemoteSet(t *testing.T) {
	sets := remoteSetsOf([]ResticSnapshotInfo{
		remoteSetAt("eeee0001", "inst1-123", "20261201-020000", 0),
		remoteSetAt("ffff0002", "inst1-123", "20261101-020000", 24*time.Hour),
	})
	for target, want := range map[string]string{"": "20261201-020000", "20261101-020000": "20261101-020000", "ffff": "20261101-020000", "eeee0001": "20261201-020000", "2026": "", "x": ""} {
		got, err := PickRemoteSet(sets, target)
		if (err == nil) != (want != "") || got.Stamp != want {
			t.Errorf("%q: %+v, %v; want %q", target, got, err, want)
		}
	}
}

// snapshotSetAt writes a full set (or a database-only one) of inst1-123
// taken days ago, and returns its stamp.
func snapshotSetAt(t *testing.T, days float64, full bool) string {
	t.Helper()
	stamp := time.Now().Add(-time.Duration(days * 24 * float64(time.Hour))).Format(core.FileStampLayout)
	if full {
		writeSet(t, stamp)
	} else {
		writeDBSet(t, stamp)
	}
	return stamp
}

// leftHere are the stamps of the sets of inst1-123 here, newest first.
func leftHere(t *testing.T) []string {
	t.Helper()
	here, _ := SnapshotsIn(core.InstanceBackupDir("inst1-123"), "inst1-123")
	var left []string
	for _, s := range here {
		left = append(left, s.TimestampStr)
	}
	return left
}

// unsentPruneSetup is inst1 with a snapshot place kept only there or here
// too (local), a local retention of one day and a remote one of
// remoteDays, and the fake place; outage makes the place unreadable.
func unsentPruneSetup(t *testing.T, local, outage bool, remoteDays int) (*fakeRepos, RemotePlace) {
	t.Helper()
	resticTestSetup(t)
	l := s3SnapshotLocation()
	l.Local = local
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	key := retentionConfKey("inst1")
	core.Conf.Set(core.JoinKey(key, core.RetentionKeepDaysKey), 1)
	core.Conf.Set(core.JoinKey(key, core.RetentionKeepWeeklyKey), 0)
	core.Conf.Set(core.JoinKey(key, core.RetentionKeepMonthlyKey), 0)
	if err := SetPlaceRetention("inst1", core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceRemote), Retention{KeepDays: remoteDays}); err != nil {
		t.Fatal(err)
	}
	f := newFakeRepos(t)
	if outage {
		f.fail = l.Location
	}
	return f, l
}

// The full sets here that are not yet at the remote place, and that its
// retention takes, are the only copies: no local prune takes them, whether
// the snapshots are kept only there (where every set here waits to be sent)
// or here too, also while the place can't be read (then every set that may
// not be there stays). Database-only dumps are pruned as usual.
func TestPruneKeepsSetsNotYetSent(t *testing.T) {
	for _, c := range []struct{ local, outage bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("local=%v,outage=%v", c.local, c.outage), func(t *testing.T) {
			f, l := unsentPruneSetup(t, c.local, c.outage, 30)
			full := []string{snapshotSetAt(t, 0.5, true), snapshotSetAt(t, 5, true), snapshotSetAt(t, 9, true)}
			dump := snapshotSetAt(t, 5.5, false)
			// one more is here and there: sent and kept here too, or a
			// removal here that failed
			sentToo := snapshotSetAt(t, 7, true)
			f.repos[l.Location] = []ResticSnapshotInfo{remoteSetAt("cccc0001", "inst1-123", sentToo, 7*24*time.Hour)}

			listed, err := GetSnapshotsInfo("inst1")
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range listed {
				// the listing does not read the place: kept only there,
				// every full set here waits to be sent
				wantUnsent := !c.local && s.Full && s.TimestampStr != full[0]
				if s.Unsent != wantUnsent || (wantUnsent && (!s.Keep || !strings.Contains(s.Reason, "not yet at the remote place"))) {
					t.Errorf("set %s: keep %v, unsent %v (%s)", s.TimestampStr, s.Keep, s.Unsent, s.Reason)
				}
			}
			_, unsent, err := PruneSnapshots("inst1")
			if err != nil {
				t.Fatal(err)
			}
			want, wantUnsent := full, full[1:]
			if c.outage {
				want = []string{full[0], full[1], sentToo, full[2]}
				wantUnsent = want[1:]
			}
			if left := leftHere(t); !slices.Equal(left, want) || slices.Contains(left, dump) {
				t.Errorf("left here %v, want %v", left, want)
			}
			if !slices.Equal(unsent, wantUnsent) {
				t.Errorf("kept as not yet sent: %v, want %v", unsent, wantUnsent)
			}
		})
	}
}

// A set the remote place's retention would never take (the catch-up never
// sends it) is outdated, not waiting: it follows the retention here and is
// not reported as not yet sent, also while the place can't be read.
func TestPruneTakesSetsThePlaceWouldNeverTake(t *testing.T) {
	for _, c := range []struct{ local, outage bool }{{false, false}, {false, true}, {true, false}, {true, true}} {
		t.Run(fmt.Sprintf("local=%v,outage=%v", c.local, c.outage), func(t *testing.T) {
			unsentPruneSetup(t, c.local, c.outage, 4)
			newest, waiting, outdated := snapshotSetAt(t, 0.5, true), snapshotSetAt(t, 3, true), snapshotSetAt(t, 9, true)
			if !c.local {
				listed, _ := GetSnapshotsInfo("inst1")
				for _, s := range listed {
					if s.TimestampStr == outdated && (s.Unsent || s.Keep) {
						t.Errorf("the outdated set is listed as kept: %+v", s)
					}
				}
			}
			_, unsent, err := PruneSnapshots("inst1")
			if err != nil {
				t.Fatal(err)
			}
			if left := leftHere(t); !slices.Equal(left, []string{newest, waiting}) {
				t.Errorf("left here %v, want %v", left, []string{newest, waiting})
			}
			if !slices.Equal(unsent, []string{waiting}) {
				t.Errorf("kept as not yet sent: %v, want %v", unsent, []string{waiting})
			}
		})
	}
}

// An air-gapped installation whose archives are kept only at a remote place
// refuses an archive before the dump, not after it.
func TestAirgappedRemoteOnlyArchiveRefusedFirst(t *testing.T) {
	resticTestSetup(t)
	remotePlaceSetup(t, core.BackupKindArchive, s3Location())
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false) })
	orig := makeArchive
	t.Cleanup(func() { makeArchive = orig })
	made := false
	makeArchive = func(string) error { made = true; return nil }
	if err := InstanceArchive("inst1"); err == nil || !strings.Contains(err.Error(), "air-gapped") || made {
		t.Errorf("err %v, archive made %v", err, made)
	}
}

// Kept only at the remote place, a snapshot leaves no set here: the time of
// the newest one sent is recorded, so its age shows, and a schedule's
// promise is checked against it.
func TestSnapshotKeptOnlyThereShowsItsAge(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	newFakeRepos(t)
	stamp := time.Now().Add(-time.Hour).Format(core.FileStampLayout)
	stubTake(t, stamp)
	if err := InstanceSnapshot("inst1", core.PortionFull); err != nil {
		t.Fatal(err)
	}
	f := BackupFreshness("inst1", time.Now())
	if f.Snapshot == nil || time.Since(*f.Snapshot) > 2*time.Hour {
		t.Errorf("the newest snapshot: %+v", f)
	}
	// a stamp file is no foreign file in the folder
	if !belongsInFolder("inst1-123", core.BackupKindSnapshot, core.SnapshotStampFilename, false) {
		t.Error("the stamp file does not belong in the snapshot folder")
	}
}

// A set that failed its last verification is not sent later either: at the
// place it would look sound.
func TestDamagedSetIsNeverSent(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	writeSet(t, "20261129-020000")
	writeSet(t, "20261130-020000")
	for stamp, ok := range map[string]bool{"20261129-020000": true, "20261130-020000": false} {
		if err := recordVerify("inst1", VerifyResult{Kind: VerifyKindSnapshot, Target: stamp, OK: ok, Reason: "broken"}); err != nil {
			t.Fatal(err)
		}
	}
	f.repos[l.Location] = []ResticSnapshotInfo{}
	stubTake(t, "20261201-020000")
	if err := InstanceSnapshot("inst1", core.PortionFull); err != nil {
		t.Fatal(err)
	}
	calls := strings.Join(f.calls, "\n")
	if !strings.Contains(calls, "20261201-020000") || !strings.Contains(calls, "20261129-020000") || strings.Contains(calls, "20261130-020000") {
		t.Errorf("calls:\n%s", calls)
	}
}
