package backup

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// sharedListingSetup gives inst1 a snapshot set here and a remote place that
// holds it, and counts the looks at the place; look runs in each.
func sharedListingSetup(t *testing.T, look func(ctx context.Context, n int32) error) (looks *atomic.Int32) {
	t.Helper()
	resticTestSetup(t)
	ForgetSharedListings()
	t.Cleanup(ForgetSharedListings)
	writeSet(t, "20261130-020000")
	l := s3SnapshotLocation()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	looks = &atomic.Int32{}
	t.Cleanup(resticTestStubExecContext(func(ctx context.Context, _ io.Reader, _ string, a ...string) ([]byte, error) {
		if !slices.Contains(a, "snapshots") {
			return nil, nil
		}
		if err := look(ctx, looks.Add(1)); err != nil {
			return nil, err
		}
		return []byte(`[{"id":"cccc0001cccc0001","time":"2026-11-30T02:00:00Z","hostname":"` + core.ArchiveHostPrefix + `inst1-123","tags":["` + core.RemoteSnapshotTag + `","20261130-020000"],"paths":[]}]`), nil
	}))
	t.Cleanup(resticTestStubVirtualizer(func(string, []string) error { return nil }))
	return looks
}

func here(t *testing.T) []SnapshotInfo {
	t.Helper()
	sets, err := GetSnapshotsInfo("inst1")
	if err != nil || len(sets) != 1 {
		t.Fatalf("the sets here: %v, %+v", err, sets)
	}
	return sets
}

// The two lists of the dashboard's Backups page, asked for together, cost
// one look at the remote place; so does the second one shortly after.
func TestSharedListsLookOnceAtThePlace(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	looks := sharedListingSetup(t, func(_ context.Context, n int32) error {
		if n == 1 {
			close(started)
			<-release
		}
		return nil
	})
	sets := here(t)
	var wg sync.WaitGroup
	wg.Go(func() {
		if err := MarkSnapshotsWhereShared("inst1", sets); err != nil {
			t.Error(err)
		}
	})
	<-started
	wg.Go(func() {
		there, err := RemoteSnapshotsShared("inst1")
		if err != nil || len(there) != 1 || there[0].Where != core.BackupWhereBoth {
			t.Errorf("there: %v, %+v", err, there)
		}
	})
	time.Sleep(20 * time.Millisecond) // let the second one join
	close(release)
	wg.Wait()
	if sets[0].Where != core.BackupWhereBoth {
		t.Errorf("here: %+v", sets[0])
	}
	if _, err := RemoteSnapshotsShared("inst1"); err != nil || looks.Load() != 1 {
		t.Errorf("%d looks at the place, want 1 (%v)", looks.Load(), err)
	}
}

// What sends, prunes or fetches looks itself, however fresh a shared look is.
func TestUnsharedListsAlwaysLook(t *testing.T) {
	looks := sharedListingSetup(t, func(context.Context, int32) error { return nil })
	if _, err := RemoteSnapshotsShared("inst1"); err != nil {
		t.Fatal(err)
	}
	for i, read := range []func() error{
		func() error { _, err := RemoteSnapshots("inst1"); return err },
		func() error { return MarkSnapshotsWhere("inst1", here(t)) },
		func() error { return PruneRemote("inst1", core.BackupKindSnapshot) },
	} {
		before := looks.Load()
		if err := read(); err != nil || looks.Load() == before {
			t.Errorf("%d: no look of its own (%v)", i, err)
		}
	}
}

// A change at a place, the end of the time, and a failure each make the
// next look a new one.
func TestSharedLookIsDropped(t *testing.T) {
	fail := atomic.Bool{}
	looks := sharedListingSetup(t, func(context.Context, int32) error {
		if fail.Load() {
			return errors.New("exit status 1")
		}
		return nil
	})
	want := func(what string, n int32) {
		t.Helper()
		_, _ = RemoteSnapshotsShared("inst1")
		if looks.Load() != n {
			t.Errorf("%s: %d looks, want %d", what, looks.Load(), n)
		}
	}
	want("the first", 1)
	want("shortly after", 1)
	repo, err := RemotePlaceRepo("inst1", core.BackupKindSnapshot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Run([]string{"forget", "cccc0001"}, nil); err != nil {
		t.Fatal(err)
	}
	want("after a forget there", 2)
	orig := sharedListingFor
	t.Cleanup(func() { sharedListingFor = orig })
	sharedListingFor = -time.Second
	ForgetSharedListings()
	want("kept for no time", 3)
	want("over", 4)
	sharedListingFor = orig
	ForgetSharedListings()
	fail.Store(true)
	want("a failure", 5)
	want("is not kept", 6)
}

// A list that has no bound is not cut short by the bound of the look it
// joined: it looks again itself.
func TestSharedLookWithABoundDoesNotCutOthersShort(t *testing.T) {
	started := make(chan struct{})
	looks := sharedListingSetup(t, func(ctx context.Context, n int32) error {
		if n == 1 {
			close(started)
			<-ctx.Done()
			return errors.New("signal: killed")
		}
		return nil
	})
	orig := whereTimeout
	t.Cleanup(func() { whereTimeout = orig })
	whereTimeout = 100 * time.Millisecond
	sets := here(t)
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, slow := errors.AsType[WhereTimeoutError](MarkSnapshotsWhereShared("inst1", sets)); !slow || sets[0].Where != "" {
			t.Errorf("the bounded list: %+v", sets[0])
		}
	})
	<-started
	there, err := RemoteSnapshotsShared("inst1")
	wg.Wait()
	if err != nil || len(there) != 1 || looks.Load() != 2 {
		t.Errorf("the unbounded list: %v, %+v, %d looks", err, there, looks.Load())
	}
}

// A list with a bound gives up on a slow look another list started, and
// leaves that look running.
func TestBoundedListLeavesASharedLookRunning(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	looks := sharedListingSetup(t, func(ctx context.Context, _ int32) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return errors.New("signal: killed")
		}
	})
	orig := whereTimeout
	t.Cleanup(func() { whereTimeout = orig })
	whereTimeout = 20 * time.Millisecond
	sets := here(t)
	var wg sync.WaitGroup
	wg.Go(func() {
		if there, err := RemoteSnapshotsShared("inst1"); err != nil || len(there) != 1 {
			t.Errorf("the unbounded list: %v, %+v", err, there)
		}
	})
	<-started
	if _, slow := errors.AsType[WhereTimeoutError](MarkSnapshotsWhereShared("inst1", sets)); !slow {
		t.Error("the bounded list waited")
	}
	close(release)
	wg.Wait()
	if looks.Load() != 1 {
		t.Errorf("%d looks, want 1", looks.Load())
	}
}

// restic lists the oldest archive first; the lists here start with the newest.
func TestResticSnapshotsAreNewestFirst(t *testing.T) {
	list, err := parseResticSnapshots(`[{"id":"old","time":"2026-11-01T02:00:00Z"},{"id":"new","time":"2026-11-30T02:00:00Z"}]`)
	if err != nil || len(list) != 2 || list[0].ID != "new" {
		t.Errorf("%+v, %v", list, err)
	}
}

// A place that never said a word before restic was ended does not answer.
func TestASilentPlaceDoesNotAnswer(t *testing.T) {
	err := locationError(s3SnapshotLocation(), "", &core.OpError{ExitCode: 124})
	if !strings.Contains(err.Error(), "does not answer") || !strings.Contains(err.Error(), "timed out") {
		t.Error(err)
	}
}

// A place that goes away while an archive is checked says nothing about it.
func TestVerifyArchiveOfAPlaceThatGoesAway(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindArchive, l)
	defer resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		if args[len(args)-1] == "check" {
			return []byte("Fatal: dial tcp 192.0.2.1:443: i/o timeout\n"), &core.OpError{ExitCode: 1}
		}
		return nil, nil
	})()
	if _, err := VerifyArchive("inst1", ""); err == nil || !strings.Contains(err.Error(), "not checked") {
		t.Errorf("%v", err)
	}
	if got := ArchiveVerifyResult("inst1"); got != nil {
		t.Errorf("recorded: %+v", got)
	}
}

// A repository elsewhere that is gone, damaged or has another password is a
// failed check, and takes the place of an earlier good one; a place that
// refuses the login says nothing about the archive.
func TestVerifyArchiveThatIsLost(t *testing.T) {
	for _, tc := range []struct {
		name, output string
		exit         int
		want         string // in the reason; "" when nothing is recorded
	}{
		{"gone", "Fatal: repository does not exist: unable to open config file: stat", 10, "no archive at its place"},
		{"other password", "Fatal: wrong password or no key found", 12, "password does not open"},
		{"bucket gone", "Fatal: unable to open config file: The specified bucket does not exist", 1, "bucket is gone"},
		{"config cut", "Fatal: config cannot be loaded: invalid data in config file, too short", 1, "too short"},
		{"config empty", "config file has zero size, invalid repository?", 1, "zero size"},
		{"config changed", "Fatal: config or key 7a73 is damaged: ciphertext verification failed", 1, "ciphertext"},
		{"key cut", "Fatal: LoadRaw(<key/7a73075012>): invalid data returned", 1, "invalid data"},
		{"login refused", "Fatal: unable to open config file: Stat: Access Denied.", 1, ""},
		{"away", "Fatal: unable to open config file: dial tcp 192.0.2.1:443: i/o timeout", 1, ""},
	} {
		for _, id := range []string{"", "aaa1"} {
			t.Run(tc.name+" "+id, func(t *testing.T) {
				resticTestSetup(t)
				remotePlaceSetup(t, core.BackupKindArchive, s3SnapshotLocation())
				if err := recordVerify("inst1", VerifyResult{Kind: VerifyKindArchive, OK: true, Time: time.Now()}); err != nil {
					t.Fatal(err)
				}
				defer resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
					if slices.Contains(args, "check") {
						t.Error("the check ran on a repository that can't be opened")
					}
					return []byte(tc.output + "\n"), &core.OpError{ExitCode: tc.exit}
				})()
				res, err := VerifyArchive("inst1", id)
				got := ArchiveVerifyResult("inst1")
				if got == nil {
					t.Fatal("no result is recorded")
				}
				if tc.want == "" {
					if err == nil || !strings.Contains(err.Error(), "not checked") || !got.OK {
						t.Errorf("%v, recorded %+v; want not checked, and the earlier result kept", err, got)
					}
					return
				}
				if err != nil || res.OK || got.OK || !strings.Contains(got.Reason, tc.want) {
					t.Errorf("%+v, %v, recorded %+v; want a failed check with %q", res, err, got, tc.want)
				}
			})
		}
	}
}

// The check of a local archive that is ended from outside is no result: the
// earlier one stays.
func TestVerifyLocalArchiveCutShort(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	if err := recordVerify("inst1", VerifyResult{Kind: VerifyKindArchive, OK: true, Time: time.Now()}); err != nil {
		t.Fatal(err)
	}
	defer resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		if args[len(args)-1] == "check" {
			return nil, &core.OpError{ExitCode: core.SIGTERMExitCode}
		}
		return nil, nil
	})()
	if _, err := VerifyArchive("inst1", ""); err == nil || !strings.Contains(err.Error(), "not checked to its end") {
		t.Errorf("%v", err)
	}
	if got := ArchiveVerifyResult("inst1"); got == nil || !got.OK {
		t.Errorf("recorded: %+v", got)
	}
}

// What was seen at a place is forgotten with the place.
func TestRemovedLocationForgetsTheSharedLook(t *testing.T) {
	sharedListingSetup(t, func(context.Context, int32) error { return nil })
	if _, err := RemoteSnapshotsShared("inst1"); err != nil {
		t.Fatal(err)
	}
	if len(sharedListings) != 1 {
		t.Fatalf("%d looks are kept, want 1", len(sharedListings))
	}
	if _, err := RemoveLocationKeeping("inst1", core.BackupKindSnapshot); err != nil {
		t.Fatal(err)
	}
	if len(sharedListings) != 0 {
		t.Errorf("%d looks are still kept", len(sharedListings))
	}
}
