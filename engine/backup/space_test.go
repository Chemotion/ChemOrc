package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// A snapshot is refused, before anything is written, when the backup folder's
// file system is short; the refusal names the folder.
func TestSnapshotRefusedWithoutFreeSpace(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "spacesnap")
	orig := core.FreeSpace
	t.Cleanup(func() { core.FreeSpace = orig })
	core.FreeSpace = func(string) (uint64, error) { return 1, nil }
	set, err := TakeSnapshot("spacesnap", core.PortionFull)
	if err == nil || !strings.Contains(err.Error(), "not enough free space") || !strings.Contains(err.Error(), core.InstanceBackupDir(internal)) {
		t.Fatalf("want a refusal naming the backup folder, got %+v, %v", set, err)
	}
	if entries, _ := os.ReadDir(core.InstanceBackupDir(internal)); len(entries) != 0 {
		t.Errorf("the refused snapshot left files: %v", entries)
	}
}

// The estimate counts the instance folder without its backups.
func TestEstimateSnapshotBytes(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "spaceest")
	dir := core.WorkPath(core.InstancesWord, internal)
	before := estimateSnapshotBytes("spaceest", true)
	if err := os.WriteFile(filepath.Join(dir, "big.bin"), make([]byte, 4096), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, core.InstanceBackupFolder), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.InstanceBackupFolder, "old.sql.gz"), make([]byte, 99999), 0644); err != nil {
		t.Fatal(err)
	}
	if after := estimateSnapshotBytes("spaceest", true); after != before+4096 {
		t.Errorf("estimate %d -> %d, want +4096 (backups left out)", before, after)
	}
}

// An encrypted set is written beside its plain file, so it needs room for
// both: free space that is enough for a plain snapshot is not for one that
// is encrypted.
func TestSnapshotSpaceHasHeadroomForEncryption(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "spaceenc")
	dir := core.WorkPath(core.InstancesWord, internal)
	if err := os.WriteFile(filepath.Join(dir, "big.bin"), make([]byte, 1<<20), 0644); err != nil {
		t.Fatal(err)
	}
	orig := core.FreeSpace
	t.Cleanup(func() { core.FreeSpace = orig })
	enough := core.WithMargin(estimateSnapshotBytes("spaceenc", true)) + 1
	core.FreeSpace = func(string) (uint64, error) { return enough, nil }
	if err := requireSnapshotSpace("spaceenc", "a snapshot", dir, true, true); err != nil {
		t.Fatalf("a plain snapshot should fit: %v", err)
	}
	core.Conf.Set(core.JoinKey(encryptionConfKey("spaceenc"), "enabled"), true)
	if err := requireSnapshotSpace("spaceenc", "a snapshot", dir, true, true); err == nil {
		t.Fatal("an encrypted snapshot needs room for the plain and the encrypted copy")
	}
	if err := requireSnapshotSpace("spaceenc", "an archive", dir, true, false); err != nil {
		t.Errorf("an archive has no second copy: %v", err)
	}
}
