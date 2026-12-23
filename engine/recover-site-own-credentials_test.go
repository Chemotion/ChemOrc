package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// ownCredentialsFixture is a work folder that keeps a removed instance's
// archive aside, in instances/<internal>.removed-<stamp>/archive, and its
// password under that folder's key in its own credentials file. It returns
// the kept folder.
func ownCredentialsFixture(t *testing.T) string {
	t.Helper()
	coretest.CoreTestFixture(t)
	t.Cleanup(backup.ResetKeyringForTest)
	kept := filepath.Join(core.WorkDir, core.InstancesWord, "bench-0f0f0f0f"+core.RemovedFolderInfix+"20261201-120000")
	archive := filepath.Join(kept, core.InstanceArchiveFolder)
	if err := os.MkdirAll(archive, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archive, "config"), []byte("repo"), 0o600); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, filepath.Base(kept), "archive-pass")
	return kept
}

// A removed instance's archive kept aside on this machine is found with
// the password its own credentials file keeps for it, whether the work
// folder or the kept folder is scanned.
func TestScanForRecoveryReadsThisMachinesCredentials(t *testing.T) {
	kept := ownCredentialsFixture(t)
	for _, folder := range []string{core.WorkDir, kept} {
		sources, err := ScanForRecovery(folder)
		if err != nil {
			t.Fatal(err)
		}
		bench := sourceNamed(t, sources, "bench")
		if ok, why := bench.Recoverable(); !bench.HasArchivePassword || !ok {
			t.Errorf("scanning %s: password %v, recoverable %v (%s)", folder, bench.HasArchivePassword, ok, why)
		}
	}
}

// This work folder's own credentials file given as the copy to use is read,
// not silently passed over: its entries are named, and they are read fresh
// (a change made later in the run counts).
func TestAddCredentialsFileTakesThisMachinesOwn(t *testing.T) {
	kept := ownCredentialsFixture(t)
	folders, err := backup.AddCredentialsFile(core.CredentialsPath())
	if err != nil || len(folders) != 1 || folders[0] != filepath.Base(kept) {
		t.Fatalf("given the own file: %v, %v", folders, err)
	}
	coretest.SetArchivePassword(t, filepath.Base(kept), "changed")
	if got := backup.GivenCredentialsOf(filepath.Base(kept)).ArchivePassword; got != "changed" {
		t.Errorf("the own file was served from an old copy: %q", got)
	}
	// the remote place a removal kept there completes a recovery from it
	location := "s3:https://s3.example.org/b/bench"
	coretest.SetPlace(t, filepath.Base(kept), core.BackupKindArchive, location)
	l, password := backup.RemotePlace{Location: location}, ""
	if !backup.FillFromGiven(core.BackupKindArchive, &l, &password) || password != "changed" {
		t.Errorf("the place in the own file was not found: password %q", password)
	}
}

// A restic repository scanned directly (an archive folder chosen for an
// instance, which holds the repository itself) is named by its snapshots and
// opened with the password this machine's credentials file kept for the
// instance, whether the folder is scanned itself, in a folder that holds it,
// or the kept entry has been renamed since.
func TestScanForRecoveryFindsRepositoryFolderItself(t *testing.T) {
	coretest.CoreTestFixture(t)
	t.Cleanup(backup.ResetKeyringForTest)
	chosen := filepath.Join(t.TempDir(), "my-archives")
	for _, d := range []string{"keys", "data", "index", "snapshots"} {
		if err := os.MkdirAll(filepath.Join(chosen, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(chosen, "config"), []byte("repo"), 0o600); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, "other-11111111", "wrong-pass")
	coretest.SetArchivePassword(t, "bench-0f0f0f0f"+core.RemovedFolderInfix+"20261201-120000", "archive-pass")
	orig := recoveryArchives
	t.Cleanup(func() { recoveryArchives = orig })
	recoveryArchives = func(repo backup.ResticRepo) ([]backup.ResticSnapshotInfo, error) {
		if repo.Dir != chosen || repo.Password != "archive-pass" {
			return nil, core.ToError("wrong password")
		}
		return []backup.ResticSnapshotInfo{{ID: "abcdef0123456789", Time: time.Now(), Hostname: core.ArchiveHostPrefix + "bench-0f0f0f0f"}}, nil
	}
	for _, folder := range []string{chosen, filepath.Dir(chosen)} {
		sources, err := ScanForRecovery(folder)
		if err != nil {
			t.Fatal(err)
		}
		bench := sourceNamed(t, sources, "bench")
		if ok, why := bench.Recoverable(); !ok || bench.ArchiveDir != chosen || bench.Internal != "bench-0f0f0f0f" || !bench.HasArchivePassword {
			t.Errorf("scanning %s: %+v recoverable %v (%s)", folder, bench, ok, why)
		}
	}
	// without a password that opens it, nothing is offered
	coretest.DropCredentials(t, "bench-0f0f0f0f"+core.RemovedFolderInfix+"20261201-120000")
	sources, err := ScanForRecovery(chosen)
	if err != nil || len(sources) != 0 {
		t.Errorf("a repository nothing opens was offered: %v %+v", err, sources)
	}
}

// A snapshot folder chosen for an instance holds its sets directly; scanning
// it finds them.
func TestScanForRecoveryFindsChosenSnapshotFolderItself(t *testing.T) {
	scan, _, _ := recoveryFixture(t)
	setsDir := filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder)
	sources, err := ScanForRecovery(setsDir)
	if err != nil {
		t.Fatal(err)
	}
	if main := sourceNamed(t, sources, "main"); len(main.Sets) != 1 {
		t.Errorf("main: %+v", main)
	}
}

// A repository that holds the archives of an instance under each internal
// name it had (a replacement carried the folder over) gives one source,
// by its given name: the newest internal name, the archives of both.
func TestScanForRecoveryMergesTheNamesOfOneInstance(t *testing.T) {
	coretest.CoreTestFixture(t)
	t.Cleanup(backup.ResetKeyringForTest)
	chosen := filepath.Join(t.TempDir(), "my-archives")
	for _, d := range []string{"keys", "data", "index", "snapshots"} {
		if err := os.MkdirAll(filepath.Join(chosen, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(chosen, "config"), []byte("repo"), 0o600); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, "main-bbbbbbbb"+core.RemovedFolderInfix+"20261201-120000", "archive-pass")
	orig := recoveryArchives
	t.Cleanup(func() { recoveryArchives = orig })
	recoveryArchives = func(repo backup.ResticRepo) ([]backup.ResticSnapshotInfo, error) {
		return []backup.ResticSnapshotInfo{
			{ID: "aaaa0123456789", Time: time.Now().Add(-48 * time.Hour), Hostname: core.ArchiveHostPrefix + "main-aaaaaaaa"},
			{ID: "bbbb0123456789", Time: time.Now(), Hostname: core.ArchiveHostPrefix + "main-bbbbbbbb"},
		}, nil
	}
	for range 5 { // the order of a map must not matter
		sources, err := ScanForRecovery(chosen)
		if err != nil {
			t.Fatal(err)
		}
		if len(sources) != 1 {
			t.Fatalf("one instance, %d sources: %+v", len(sources), sources)
		}
		main := sources[0]
		if main.GivenName != "main" || main.Internal != "main-bbbbbbbb" || len(main.archives) != 2 || main.ArchiveDir != chosen {
			t.Errorf("merged source: %+v", main)
		}
	}
}
