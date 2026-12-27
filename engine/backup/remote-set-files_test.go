package backup

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// A snapshot place lists only what can be a set: an ID that is restic's,
// an instance that can be a folder name, and the files of a set; anything
// else there is passed over.
func TestRemoteSetsOfTakesOnlySetFiles(t *testing.T) {
	good := remoteSetAt("cccc0001", "inst1-old", "20261201-020000", 0)
	good.Paths = append(good.Paths, core.RemoteSnapshotMount+"/../../etc/passwd", core.RemoteSnapshotMount+"/notes.txt", core.RemoteSnapshotMount+"/..")
	badID := remoteSetAt("--help", "inst1-old", "20261130-020000", 0)
	badInstance := remoteSetAt("cccc0003", "../inst1", "20261129-020000", 0)
	badStamp := remoteSetAt("cccc0004", "inst1-old", "nightly", 0)
	sets := remoteSetsOf([]ResticSnapshotInfo{good, badID, badInstance, badStamp})
	if len(sets) != 1 || sets[0].ID != "cccc0001" {
		t.Fatalf("sets: %+v", sets)
	}
	if len(sets[0].Files) != 4 || !sets[0].Full {
		t.Errorf("files: %v", sets[0].Files)
	}
	for _, f := range sets[0].Files {
		if !strings.HasPrefix(f, "inst1-old-") {
			t.Errorf("a file that is not the set's: %s", f)
		}
	}
}

// A link among the files restored from a place is neither followed when
// the files are made private nor moved or copied into the backups.
func TestRestoredLinkIsNotFollowed(t *testing.T) {
	resticTestSetup(t)
	stage, dest := t.TempDir(), t.TempDir()
	target := filepath.Join(t.TempDir(), "someone-elses.txt")
	if err := os.WriteFile(target, []byte("not a backup"), 0o644); err != nil {
		t.Fatal(err)
	}
	name := "inst1-123-4.0.0-20261201-020000.sql.gz"
	if err := os.Symlink(target, filepath.Join(stage, name)); err != nil {
		t.Fatal(err)
	}
	claimFiles(stage, []string{name})
	if info, _ := os.Stat(target); info.Mode().Perm() != 0o644 {
		t.Errorf("the file the link names was changed: %v", info.Mode())
	}
	if err := moveIntoSnapshot(filepath.Join(stage, name), filepath.Join(dest, name)); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("a link was moved: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, name)); err == nil {
		t.Error("the link landed in the backups")
	}
}

// restic restores the snapshot folder as it was where the set was sent from:
// owned by that machine's user, mode 0700. Fetched on another machine (or
// by another user), the folder is handed to the current user first, so its
// files can be read and moved.
func TestFetchHandsAForeignStageToTheUser(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	f.repos[l.Location] = []ResticSnapshotInfo{remoteSetAt("cccc0002", "inst1-old", "20261201-020000", time.Hour)}
	var claimed []string
	t.Cleanup(resticTestStubVirtualizer(func(_ string, args []string) error {
		if j := strings.Join(args, " "); strings.Contains(j, "chown -R") {
			claimed = append(claimed, j)
		}
		return nil
	}))
	orig := core.OwnedByCurrentUser
	t.Cleanup(func() { core.OwnedByCurrentUser = orig })
	core.OwnedByCurrentUser = func(p string) (bool, error) {
		if strings.Contains(p, ".remote-stage") && len(claimed) == 0 {
			return false, os.ErrPermission
		}
		return orig(p)
	}
	if _, err := FetchRemoteSnapshot("inst1", ""); err != nil {
		t.Fatal(err)
	}
	if len(claimed) != 1 || !strings.Contains(claimed[0], strconv.Itoa(os.Getuid())) {
		t.Errorf("the stage was not handed to the user: %v", claimed)
	}
}

// A set whose snapshot folder is restored as a link is refused before
// anything is handed over or moved: the files the link names stay as
// they are, and none lands in the backups.
func TestFetchRefusesALinkedSnapshotFolder(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	remotePlaceSetup(t, core.BackupKindSnapshot, l)
	f := newFakeRepos(t)
	set := remoteSetAt("cccc0002", "inst1-old", "20261201-020000", time.Hour)
	f.repos[l.Location] = []ResticSnapshotInfo{set}
	elsewhere := t.TempDir()
	for _, p := range set.Paths {
		if err := os.WriteFile(filepath.Join(elsewhere, filepath.Base(p)), []byte("not a backup"), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	var docker []string
	t.Cleanup(resticTestStubVirtualizer(func(_ string, args []string) error {
		docker = append(docker, strings.Join(args, " "))
		return nil
	}))
	t.Cleanup(resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, "restore") {
			for j, a := range args {
				if stage, ok := strings.CutSuffix(a, ":/restore"); ok && args[j-1] == "-v" {
					if err := os.Symlink(elsewhere, filepath.Join(stage, strings.TrimPrefix(core.RemoteSnapshotMount, "/"))); err != nil {
						t.Fatal(err)
					}
				}
			}
			return nil, nil
		}
		if strings.Contains(strings.Join(args, " "), "/claim") {
			docker = append(docker, strings.Join(args, " "))
		}
		return f.answer(dir, stdin, name, args...)
	}))
	if _, err := FetchRemoteSnapshot("inst1", ""); err == nil || !strings.Contains(err.Error(), "not a folder") {
		t.Fatalf("a linked snapshot folder was taken: %v", err)
	}
	for _, d := range docker {
		if strings.Contains(d, "chown") || strings.Contains(d, "/claim") {
			t.Errorf("something was handed over: %s", d)
		}
	}
	entries, _ := os.ReadDir(elsewhere)
	if len(entries) != len(set.Paths) {
		t.Errorf("files the link names were moved: %d left", len(entries))
	}
	for _, e := range entries {
		if info, _ := e.Info(); info.Mode().Perm() != 0o640 {
			t.Errorf("%s was changed: %v", e.Name(), info.Mode())
		}
	}
	if here, _ := SnapshotsIn(core.InstanceBackupDir("inst1-123"), "inst1-123"); len(here) != 0 {
		t.Errorf("sets landed in the backups: %+v", here)
	}
}

// Only the files directly in the snapshot folder whose stamp is the set's
// belong to it, each once.
func TestRemoteSetsOfTakesOnlyTheSetsOwnFiles(t *testing.T) {
	s := remoteSetAt("cccc0001", "inst1-old", "20261201-020000", 0)
	s.Paths = append(s.Paths,
		s.Paths[0], // twice
		core.RemoteSnapshotMount+"/sub/inst1-old-4.0.0-20261201-020000.sql.gz",
		"/elsewhere/inst1-old-4.0.0-20261201-020000.logs.tar.gz",
		core.RemoteSnapshotMount+"/inst1-old-4.0.0-20261130-020000.logs.tar.gz")
	sets := remoteSetsOf([]ResticSnapshotInfo{s})
	if len(sets) != 1 || len(sets[0].Files) != 4 || !sets[0].Full {
		t.Fatalf("sets: %+v", sets)
	}
}

// The staging folder is handed over with its folders opened to the user,
// and no name can be read as an option.
func TestClaimStageOpensItsFolders(t *testing.T) {
	resticTestSetup(t)
	var calls []string
	t.Cleanup(resticTestStubVirtualizer(func(_ string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}))
	if err := claimStage(t.TempDir(), ".inst1-123.remote-stage"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || !strings.Contains(calls[0], "chown -R -h ") || !strings.Contains(calls[0], " -- ") || !strings.Contains(calls[0], "-type d") || !strings.Contains(calls[0], "u+rwx") {
		t.Errorf("calls: %v", calls)
	}
}
