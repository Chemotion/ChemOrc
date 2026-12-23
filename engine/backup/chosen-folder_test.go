package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"go.yaml.in/yaml/v3"
)

// Snapshots in a folder chosen for them are listed and pruned there, and
// the archives of an instance with a folder of their own are made there.
func TestBackupsLiveInTheChosenFolders(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "main", "name"), "main-abc")
	snapshots := filepath.Join(t.TempDir(), "snapshots")
	archives := filepath.Join(t.TempDir(), "archives")
	core.Conf.Set(core.BackupFolderKey("main", core.BackupKindSnapshot), snapshots)
	core.Conf.Set(core.BackupFolderKey("main", core.BackupKindArchive), archives)
	if err := os.MkdirAll(snapshots, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	newest := now.Add(-time.Hour).Format(core.FileStampLayout)
	pruned := time.Date(now.Year()-3, 1, 10, 12, 0, 0, 0, time.Local).Format(core.FileStampLayout)
	older := time.Date(now.Year()-3, 1, 9, 12, 0, 0, 0, time.Local).Format(core.FileStampLayout)
	for _, stamp := range []string{newest, pruned, older} {
		if err := os.WriteFile(filepath.Join(snapshots, "main-abc-4.1.0-"+stamp+core.SnapshotDBSuffix), []byte("db"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sets, err := GetSnapshotsInfo("main")
	if err != nil || len(sets) != 3 {
		t.Fatalf("GetSnapshotsInfo = %d sets, %v; want the 3 in the chosen folder", len(sets), err)
	}
	if deleted, _, err := PruneSnapshots("main"); err != nil || deleted == 0 {
		t.Fatalf("PruneSnapshots = %d, %v; want the old ones deleted in the chosen folder", deleted, err)
	}
	if _, err := os.Stat(filepath.Join(snapshots, "main-abc-4.1.0-"+newest+core.SnapshotDBSuffix)); err != nil {
		t.Errorf("the newest snapshot is gone: %v", err)
	}
	if _, err := os.Stat(filepath.Join(snapshots, "main-abc-4.1.0-"+older+core.SnapshotDBSuffix)); !os.IsNotExist(err) {
		t.Errorf("the oldest snapshot was not pruned in the chosen folder: %v", err)
	}
	if got := resticRepoDir("main-abc"); got != archives {
		t.Errorf("resticRepoDir = %q, want the chosen %q", got, archives)
	}
}

// A snapshot of an instance with a snapshot folder of its own: compose.orc.yml
// mounts that folder at /backup, the container's dump lands there, and the
// set is made there; nothing goes into the instance's folder.
func TestTakeSnapshotIntoTheChosenFolder(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "chosen")
	chosen := filepath.Join(t.TempDir(), "eln-snapshots")
	core.Conf.Set(core.BackupFolderKey("chosen", core.BackupKindSnapshot), chosen)
	set, err := TakeSnapshot("chosen", core.PortionFull)
	if err != nil {
		t.Fatalf("TakeSnapshot: %v", err)
	}
	if set.Dir != chosen || filepath.Dir(set.DB) != chosen {
		t.Errorf("the set is in %q (dump %q), want the chosen %q", set.Dir, set.DB, chosen)
	}
	instanceDir := core.WorkPath(core.InstancesWord, internal)
	if got := GetBackupMountPath(instanceDir); got != chosen {
		t.Errorf("the eln service mounts %q at /backup, want the chosen %q", got, chosen)
	}
	if entries, _ := os.ReadDir(filepath.Join(instanceDir, core.InstanceBackupFolder)); len(entries) > 0 {
		t.Errorf("files went into the instance's backup folder: %v", entries)
	}
}

// While the admin's compose.override.yml mounts /backup itself, chemOrc
// can't tell where the dumps go: every backup refuses, naming the file and
// the line to remove.
func TestBackupsRefusedWhileTheAdminFileMountsBackup(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "admin")
	admin := core.WorkPath(core.InstancesWord, internal, core.AdminComposeFilename)
	if err := os.WriteFile(admin, []byte("services:\n  eln:\n    volumes:\n      - /mnt/nas/eln:/backup\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for what, run := range map[string]func() error{
		"snapshot": func() error { _, err := TakeSnapshot("admin", core.PortionFull); return err },
		"archive":  func() error { return ResticBackup("admin") },
	} {
		err := run()
		if err == nil {
			t.Fatalf("the %s was not refused", what)
		}
		for _, want := range []string{core.AdminComposeFilename, "/mnt/nas/eln:/backup", "Remove that line"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the %s's refusal does not say %q: %v", what, want, err)
			}
		}
	}
	if err := CheckBackupMount("admin"); err == nil {
		t.Error("CheckBackupMount let the admin's /backup mount pass")
	}
	if err := os.WriteFile(admin, []byte("services:\n  eln:\n    volumes:\n      - ./extra:/extra\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := CheckBackupMount("admin"); err != nil {
		t.Errorf("another mount of the admin's was refused: %v", err)
	}
}

// A chosen folder on Windows starts with a drive letter, whose colon is
// not the one between source and target.
func TestVolumeEntryReadsAWindowsDrive(t *testing.T) {
	for entry, want := range map[string][2]string{
		`C:\eln\snapshots:/backup`: {`C:\eln\snapshots`, "/backup"},
		"/mnt/nas/eln:/backup:rw":  {"/mnt/nas/eln", "/backup"},
		"data:/data:ro":            {"data", "/data"},
	} {
		src, dst := volumeEntry(&yaml.Node{Kind: yaml.ScalarNode, Value: entry})
		if src != want[0] || dst != want[1] {
			t.Errorf("volumeEntry(%q) = %q, %q; want %q, %q", entry, src, dst, want[0], want[1])
		}
	}
}
