package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"gopkg.in/yaml.v3"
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
