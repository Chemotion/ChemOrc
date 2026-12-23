package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// A given credentials file's place is found by its location, whatever
// slash ends it, and only for its kind; the password is its instance's.
func TestGivenPlaceAtFindsThePlaceByLocation(t *testing.T) {
	resticTestSetup(t)
	t.Cleanup(ResetGivenCredentialsForTest)
	file := filepath.Join(t.TempDir(), core.CredentialsFilename)
	content := "version: 1\ninstances:\n  old-1:\n    archive_password: their-password\n    places:\n      snapshot:\n        location: s3:https://s3.example.org/bucket/old-snapshots\n        local: true\n        variables:\n          AWS_ACCESS_KEY_ID: id\n          AWS_SECRET_ACCESS_KEY: secret\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := GivenPlaceAt(core.BackupKindSnapshot, "s3:https://s3.example.org/bucket/old-snapshots"); ok {
		t.Fatal("a place was found before any file was given")
	}
	if _, err := AddCredentialsFile(file); err != nil {
		t.Fatal(err)
	}
	l, password, ok := GivenPlaceAt(core.BackupKindSnapshot, " s3:https://s3.example.org/bucket/old-snapshots/ ")
	if !ok || password != "their-password" || !l.Local || l.Variables["AWS_SECRET_ACCESS_KEY"] != "secret" || l.Location != "s3:https://s3.example.org/bucket/old-snapshots" {
		t.Errorf("found %+v, %q, %v", l, password, ok)
	}
	if _, _, ok := GivenPlaceAt(core.BackupKindArchive, "s3:https://s3.example.org/bucket/old-snapshots"); ok {
		t.Error("the snapshot place was found as an archive place")
	}
	if _, _, ok := GivenPlaceAt(core.BackupKindSnapshot, "s3:https://s3.example.org/bucket/other"); ok {
		t.Error("another location was found")
	}
}

// A place's sets are listed by the instance that sent them, from the place
// and its password alone, and nothing is changed there.
func TestRemoteSetsAtListsByInstance(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	f := newFakeRepos(t)
	f.repos[l.Location] = []ResticSnapshotInfo{
		remoteSetAt("dddd0001", "main-1a2b3c4d", "20261101-020000", 30*24*time.Hour),
		remoteSetAt("dddd0002", "main-1a2b3c4d", "20261201-020000", time.Hour),
		remoteSetAt("dddd0003", "other-5e6f7a8b", "20261130-020000", 2*time.Hour),
	}
	repo, byInstance, err := RemoteSetsAt(l, "pw")
	if err != nil {
		t.Fatal(err)
	}
	if !repo.ReadOnly || repo.Password != "pw" || len(byInstance) != 2 || len(byInstance["main-1a2b3c4d"]) != 2 || len(byInstance["other-5e6f7a8b"]) != 1 {
		t.Fatalf("repo %+v, sets %+v", repo, byInstance)
	}
	if sets := byInstance["main-1a2b3c4d"]; sets[0].Stamp != "20261201-020000" {
		t.Errorf("not newest first: %+v", sets)
	}
	for _, c := range f.calls {
		for _, word := range []string{" forget", " backup", " init", " copy"} {
			if strings.Contains(c, word) {
				t.Errorf("the place was changed: %s", c)
			}
		}
	}
	if _, _, err := RemoteSetsAt(l, ""); err == nil || !strings.Contains(err.Error(), "without their password") {
		t.Errorf("no password: %v", err)
	}
	if _, _, err := RemoteSetsAt(RemotePlace{Location: "/srv/folder"}, "pw"); err == nil {
		t.Error("a folder was taken for a place")
	}
}

// A set fetched for a recovery lands in the folder, its files named for
// the internal name given.
func TestFetchSetIntoNamesTheFilesForTheInstance(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	f := newFakeRepos(t)
	f.repos[l.Location] = []ResticSnapshotInfo{remoteSetAt("eeee0001", "main-1a2b3c4d", "20261201-020000", time.Hour)}
	repo, byInstance, err := RemoteSetsAt(l, "pw")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	set := byInstance["main-1a2b3c4d"][0]
	if err := FetchSetInto(repo, set, dir, "chem-9f8e7d6c"); err != nil {
		t.Fatal(err)
	}
	sets, err := SnapshotsIn(dir, "chem-9f8e7d6c")
	if err != nil || len(sets) != 1 || sets[0].TimestampStr != "20261201-020000" || !sets[0].Full {
		t.Fatalf("in the folder: %+v, %v", sets, err)
	}
}

// An archive folder found by a recovery leads to archives when it is a
// repository, or when the credentials file given names a place elsewhere.
func TestArchiveFolderRepo(t *testing.T) {
	dir := t.TempDir()
	if l, ok := ArchiveFolderRepo(dir, nil); ok || l != nil {
		t.Errorf("an empty folder: %+v, %v", l, ok)
	}
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if l, ok := ArchiveFolderRepo(dir, nil); !ok || l != nil {
		t.Errorf("a repository: %+v, %v", l, ok)
	}
	elsewhere := &core.CredentialsPlace{Location: "s3:https://s3.example.org/bucket/old", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "a"}, Local: true}
	if l, ok := ArchiveFolderRepo(t.TempDir(), elsewhere); !ok || l == nil || l.Location != elsewhere.Location || !l.Local || l.Variables["AWS_ACCESS_KEY_ID"] != "a" {
		t.Errorf("a place elsewhere: %+v, %v", l, ok)
	}
	if l, ok := ArchiveFolderRepo(dir, &core.CredentialsPlace{}); ok || l != nil {
		t.Errorf("a place without a location is none, whatever the folder holds: %+v, %v", l, ok)
	}
}
