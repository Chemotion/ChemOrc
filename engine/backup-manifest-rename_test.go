package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"go.yaml.in/yaml/v3"
)

// writeTestManifest writes the manifest of an encrypted set of internal
// (ELN 4.0.2-rc1: a version with a dash) into dir and returns its path.
func writeTestManifest(t *testing.T, dir, internal string) string {
	t.Helper()
	m := backup.SetManifest{Instance: internal, Stamp: "20261208-101500", ELNVersion: "4.0.2-rc1", Encrypted: true,
		Format: core.BackupEncryptionFormat, Algorithm: core.BackupEncryptionAlg, Recipient: "age1pq1fake", KeyID: "0123456789ab"}
	content, err := yaml.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	prefix := filepath.Join(dir, internal+"-4.0.2-rc1-20261208-101500")
	path := prefix + core.BackupManifestSuffix
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(prefix+core.SnapshotSettingsSuffix+core.BackupEncryptedSuffix, []byte("sealed"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func manifestInstance(t *testing.T, path string) string {
	t.Helper()
	m, err := backup.ReadManifest(path)
	if err != nil {
		t.Fatal(err)
	}
	return m.Instance
}

// A restore that moves the backups renames an encrypted set's manifest
// with its files and records the new internal name in it; the undo puts
// both back. The recovery scan tells the owner by the file name.
func TestMoveBackupFolders_RenamesTheManifestInstance(t *testing.T) {
	coretest.CoreTestFixture(t)
	oldPath := writeTestManifest(t, core.InstanceBackupDir("old-1234"), "old-1234")

	back, err := moveBackupFolders("old-1234", "new-5678")
	if err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(core.InstanceBackupDir("new-5678"), "new-5678-4.0.2-rc1-20261208-101500"+core.BackupManifestSuffix)
	if got := manifestInstance(t, newPath); got != "new-5678" {
		t.Errorf("the moved manifest names %q, want new-5678", got)
	}
	if info, err := os.Stat(newPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the manifest's mode changed: %v %v", info, err)
	}
	if owners := setOwners(core.InstanceBackupDir("new-5678")); len(owners) != 1 || owners[0] != "new-5678" {
		t.Errorf("owners of the moved sets: %v", owners)
	}

	if err := back(); err != nil {
		t.Fatal(err)
	}
	if got := manifestInstance(t, oldPath); got != "old-1234" {
		t.Errorf("after the undo the manifest names %q, want old-1234", got)
	}
}

// A recovery copies an encrypted set under the new internal name and
// records it in the copied manifest; the scanned folder is left as it was.
func TestCopyRecoveredBackups_RenamesTheManifestInstance(t *testing.T) {
	coretest.CoreTestFixture(t)
	scanned := t.TempDir()
	srcPath := writeTestManifest(t, scanned, "gone-1111")

	if err := copyRecoveredBackups(RecoverySource{SetsDir: scanned, Internal: "gone-1111"}, "back", "back-2222"); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(core.InstanceBackupDir("back-2222"), "back-2222-4.0.2-rc1-20261208-101500"+core.BackupManifestSuffix)
	if got := manifestInstance(t, copied); got != "back-2222" {
		t.Errorf("the copied manifest names %q, want back-2222", got)
	}
	if got := manifestInstance(t, srcPath); got != "gone-1111" {
		t.Errorf("the scanned manifest changed to %q", got)
	}
}

// An owner is told by the manifest's file name, so a manifest whose field
// is stale (renamed by hand) still belongs to the files beside it.
func TestManifestOwner(t *testing.T) {
	m := backup.SetManifest{Instance: "old-1234", Stamp: "20261208-101500", ELNVersion: "4.0.2-rc1"}
	for name, want := range map[string]string{
		"new-5678-4.0.2-rc1-20261208-101500.manifest.yml": "new-5678",
		"old-1234-4.0.2-rc1-20261208-101500.manifest.yml": "old-1234",
		"x-9-other.manifest.yml":                          "",
	} {
		if got := backup.ManifestOwner(name, m); got != want {
			t.Errorf("ManifestOwner(%s) = %q, want %q", name, got, want)
		}
	}
}

// A backup folder on another disk (a mount point, or a link to one) moves
// to the new instance by a copy: the sets and the archive arrive, and the
// undo brings them back.
func TestMoveBackupFolders_AcrossDisks(t *testing.T) {
	coretest.CoreTestFixture(t)
	writeTestManifest(t, core.InstanceBackupDir("old-1234"), "old-1234")
	if err := os.MkdirAll(filepath.Join(core.InstanceArchiveDir("old-1234"), "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(core.InstanceArchiveDir("old-1234"), "config"), []byte("repo"), 0o600); err != nil {
		t.Fatal(err)
	}
	coretest.OnAnotherDisk(t)

	back, err := moveBackupFolders("old-1234", "new-5678")
	if err != nil {
		t.Fatal(err)
	}
	if owners := setOwners(core.InstanceBackupDir("new-5678")); len(owners) != 1 || owners[0] != "new-5678" {
		t.Errorf("owners of the moved sets: %v", owners)
	}
	if got, _ := os.ReadFile(filepath.Join(core.InstanceArchiveDir("new-5678"), "config")); string(got) != "repo" {
		t.Errorf("the archive: %q", got)
	}
	if err := back(); err != nil {
		t.Fatal(err)
	}
	if owners := setOwners(core.InstanceBackupDir("old-1234")); len(owners) != 1 || owners[0] != "old-1234" {
		t.Errorf("after the undo: %v", owners)
	}
	if !core.ExistingFile(filepath.Join(core.InstanceArchiveDir("old-1234"), "config")) {
		t.Error("the archive did not come back")
	}
}

// Moving the backups of an instance whose backups have folders of their own
// renames the sets in place and gives the folders to the new instance; the
// undo gives them back.
func TestMoveBackupFolders_CarriesTheChosenFolders(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "retired", "name"), "old-1234")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "fresh", "name"), "new-5678")
	snapshots, archives := filepath.Join(t.TempDir(), "snapshots"), filepath.Join(t.TempDir(), "archives")
	core.Conf.Set(core.BackupFolderKey("retired", core.BackupKindSnapshot), snapshots)
	core.Conf.Set(core.BackupFolderKey("retired", core.BackupKindArchive), archives)
	oldPath := writeTestManifest(t, snapshots, "old-1234")
	for _, f := range []string{filepath.Join(snapshots, core.BackupVerifyFilename), filepath.Join(archives, "config")} {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	back, err := moveBackupFolders("old-1234", "new-5678")
	if err != nil {
		t.Fatal(err)
	}
	newPath := filepath.Join(snapshots, "new-5678-4.0.2-rc1-20261208-101500"+core.BackupManifestSuffix)
	if got := manifestInstance(t, newPath); got != "new-5678" {
		t.Errorf("the renamed manifest names %q, want new-5678", got)
	}
	if core.InstanceBackupDir("new-5678") != snapshots || core.InstanceArchiveDir("new-5678") != archives {
		t.Errorf("the new instance's folders are %s and %s; want the chosen ones", core.InstanceBackupDir("new-5678"), core.InstanceArchiveDir("new-5678"))
	}
	if core.BackupFolderChosen("old-1234", core.BackupKindSnapshot) || core.BackupFolderChosen("old-1234", core.BackupKindArchive) {
		t.Error("the retired instance still has the chosen folders")
	}
	for _, f := range []string{filepath.Join(snapshots, core.BackupVerifyFilename), filepath.Join(archives, "config")} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s is gone: %v", f, err)
		}
	}

	if err := back(); err != nil {
		t.Fatal(err)
	}
	if got := manifestInstance(t, oldPath); got != "old-1234" {
		t.Errorf("the manifest moved back names %q, want old-1234", got)
	}
	if core.InstanceBackupDir("old-1234") != snapshots || core.InstanceArchiveDir("old-1234") != archives {
		t.Error("the undo did not give the folders back")
	}
	if core.BackupFolderChosen("new-5678", core.BackupKindSnapshot) {
		t.Error("the new instance kept the chosen folder after the undo")
	}
}

// chosenFoldersFixture is instance retired (old-1234) with folders chosen
// for both kinds of backups, and instance fresh (new-5678); it returns the
// snapshot folder.
func chosenFoldersFixture(t *testing.T) string {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "retired", "name"), "old-1234")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "fresh", "name"), "new-5678")
	snapshots := filepath.Join(t.TempDir(), "snapshots")
	core.Conf.Set(core.BackupFolderKey("retired", core.BackupKindSnapshot), snapshots)
	core.Conf.Set(core.BackupFolderKey("retired", core.BackupKindArchive), filepath.Join(t.TempDir(), "archives"))
	writeTestManifest(t, snapshots, "old-1234")
	return snapshots
}

// unwritableMount gives the instance internal compose files whose
// compose.orc.yml can't be written (a folder in its place).
func unwritableMount(t *testing.T, internal string) {
	t.Helper()
	dir := core.WorkPath(core.InstancesWord, internal)
	if err := os.MkdirAll(filepath.Join(dir, core.OrcComposeFilename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.ComposeFilename), []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// When giving the chosen folders back fails, the undo says so: the caller
// then keeps the new instance's backups instead of removing them.
func TestMoveBackupFolders_UndoReportsFoldersNotGivenBack(t *testing.T) {
	chosenFoldersFixture(t)
	back, err := moveBackupFolders("old-1234", "new-5678")
	if err != nil {
		t.Fatal(err)
	}
	unwritableMount(t, "old-1234")
	if err := back(); err == nil {
		t.Fatal("the undo hid that the folders were not given back")
	}
}

// When the new instance's mount can't be written after chem_orc.yml gave
// it the folders, the undo still gives them back.
func TestMoveBackupFolders_FailedMountIsUndone(t *testing.T) {
	snapshots := chosenFoldersFixture(t)
	unwritableMount(t, "new-5678")
	back, err := moveBackupFolders("old-1234", "new-5678")
	if err == nil {
		t.Fatal("want the failed mount reported")
	}
	if err := back(); err != nil {
		t.Fatal(err)
	}
	if core.InstanceBackupDir("old-1234") != snapshots || core.BackupFolderChosen("new-5678", core.BackupKindSnapshot) {
		t.Errorf("the folders were not given back: old %s, new chosen %v", core.InstanceBackupDir("old-1234"), core.BackupFolderChosen("new-5678", core.BackupKindSnapshot))
	}
	onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if onDisk.GetString(core.BackupFolderKey("retired", core.BackupKindSnapshot)) != snapshots || onDisk.IsSet(core.BackupFolderKey("fresh", core.BackupKindSnapshot)) {
		t.Errorf("chem_orc.yml keeps the folders on the new instance: %v", onDisk.AllSettings())
	}
}
