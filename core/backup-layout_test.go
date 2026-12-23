package core

import (
	"path/filepath"
	"testing"
)

// An instance's backups are in its folder until chem_orc.yml records a
// folder of their own for a kind; the other kind and the other instances
// keep theirs.
func TestBackupFoldersFollowTheSetting(t *testing.T) {
	origConf := Conf
	Conf = NewSafeViper()
	t.Cleanup(func() { Conf = origConf })
	Conf.Set(JoinKey(InstancesWord, "main", "name"), "main-abc")
	Conf.Set(JoinKey(InstancesWord, "other", "name"), "other-def")

	if got, want := InstanceBackupDir("main-abc"), WorkPath(InstancesWord, "main-abc", InstanceBackupFolder); got != want {
		t.Fatalf("default snapshot folder = %q, want %q", got, want)
	}
	if got, want := InstanceArchiveDir("main-abc"), WorkPath(InstancesWord, "main-abc", InstanceArchiveFolder); got != want {
		t.Fatalf("default archive folder = %q, want %q", got, want)
	}

	chosen := filepath.Join(t.TempDir(), "snapshots")
	Conf.Set(BackupFolderKey("main", BackupKindSnapshot), chosen)
	if got := InstanceBackupDir("main-abc"); got != chosen {
		t.Errorf("chosen snapshot folder = %q, want %q", got, chosen)
	}
	if got, want := InstanceArchiveDir("main-abc"), WorkPath(InstancesWord, "main-abc", InstanceArchiveFolder); got != want {
		t.Errorf("the archives moved with the snapshots: %q, want %q", got, want)
	}
	if got, want := InstanceBackupDir("other-def"), WorkPath(InstancesWord, "other-def", InstanceBackupFolder); got != want {
		t.Errorf("another instance's folder changed: %q, want %q", got, want)
	}
	if !BackupFolderChosen("main-abc", BackupKindSnapshot) || BackupFolderChosen("main-abc", BackupKindArchive) {
		t.Error("BackupFolderChosen does not follow the setting")
	}
	// an instance not (yet) in chem_orc.yml has the default
	if got, want := InstanceBackupDir("new-ghi"), WorkPath(InstancesWord, "new-ghi", InstanceBackupFolder); got != want {
		t.Errorf("unknown instance = %q, want %q", got, want)
	}
}

// compose.orc.yml mounts the chosen snapshot folder at /backup, else the
// instance's own backup folder.
func TestBackupMountSourceFollowsTheSnapshotFolder(t *testing.T) {
	origConf := Conf
	Conf = NewSafeViper()
	t.Cleanup(func() { Conf = origConf })
	Conf.Set(JoinKey(InstancesWord, "main", "name"), "main-abc")
	if got := BackupMountSourceOf("main-abc"); got != BackupMountSource {
		t.Errorf("default mount source = %q, want %q", got, BackupMountSource)
	}
	chosen := filepath.Join(t.TempDir(), "snapshots")
	Conf.Set(BackupFolderKey("main", BackupKindArchive), filepath.Join(t.TempDir(), "archives"))
	if got := BackupMountSourceOf("main-abc"); got != BackupMountSource {
		t.Errorf("an archive folder moved the mount: %q", got)
	}
	Conf.Set(BackupFolderKey("main", BackupKindSnapshot), chosen)
	if got := BackupMountSourceOf("main-abc"); got != chosen {
		t.Errorf("mount source = %q, want %q", got, chosen)
	}
}
