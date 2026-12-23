package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// folderTestSnapshots puts a snapshot file into testinst's backup folder.
func folderTestSnapshots(t *testing.T) string {
	t.Helper()
	dir := core.WorkPath(core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "testinst-12345-4.1.0-20261201-000000"+core.SnapshotDBSuffix), []byte("dump"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

// Quiet mode moves the snapshots only with --move; --default brings them
// back.
func TestSnapshotsFolderQuiet(t *testing.T) {
	archSetup(t)
	own := folderTestSnapshots(t)
	chosen := filepath.Join(t.TempDir(), "eln-snapshots")

	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "folder", "-n", "testinst"); err == nil || !strings.Contains(err.Error(), "--path") {
		t.Fatalf("without a folder: %v", err)
	}
	_, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "folder", "-n", "testinst", "--path", chosen)
	if err == nil || !strings.Contains(err.Error(), "--move") || !strings.Contains(err.Error(), "This moves") {
		t.Fatalf("without --move: %v", err)
	}
	if f, _ := backup.LocalFolderOf("testinst", core.BackupKindSnapshot); f.Chosen {
		t.Fatal("the folder changed without --move")
	}
	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "folder", "-n", "testinst", "--path", chosen, "--move"); err != nil {
		t.Fatalf("with --move: %v", err)
	}
	if f, _ := backup.LocalFolderOf("testinst", core.BackupKindSnapshot); !f.Chosen || f.Folder != chosen {
		t.Fatalf("folder: %+v", f)
	}
	if entries, _ := os.ReadDir(chosen); len(entries) != 1 {
		t.Errorf("the snapshot did not move: %v", entries)
	}
	out, err := runArch(t, false, "instance", "settings", "backups", "snapshots", "show", "-n", "testinst")
	if err != nil || !strings.Contains(out, chosen) {
		t.Errorf("show: %v\n%s", err, out)
	}
	if _, err := runArch(t, true, "instance", "settings", "backups", "snapshots", "folder", "-n", "testinst", "--default", "--move"); err != nil {
		t.Fatalf("--default: %v", err)
	}
	if entries, _ := os.ReadDir(own); len(entries) != 1 {
		t.Errorf("the snapshot did not move back: %v", entries)
	}
}

// Interactively the size is shown and the move asked for; no is nothing.
func TestArchivesFolderAsks(t *testing.T) {
	archSetup(t)
	archive := core.WorkPath(core.InstancesWord, "testinst-12345", core.InstanceArchiveFolder)
	if err := os.MkdirAll(archive, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archive, "config"), []byte("repo"), 0o600); err != nil {
		t.Fatal(err)
	}
	chosen := filepath.Join(t.TempDir(), "eln-archive")
	answer := false
	prompter = stubPrompter{
		selectFn:  func(options []string) string { return options[0] },
		stringFn:  func() string { return chosen },
		confirmFn: func() bool { return answer },
	}
	out, err := runArch(t, false, "instance", "settings", "backups", "archives", "folder", "-n", "testinst")
	if err != nil || !strings.Contains(out, "This moves") || !strings.Contains(out, "Nothing was changed") {
		t.Fatalf("no: %v\n%s", err, out)
	}
	if core.ExistingDir(chosen) {
		t.Error("the folder was made although the move was declined")
	}
	answer = true
	if out, err = runArch(t, false, "instance", "settings", "backups", "archives", "folder", "-n", "testinst"); err != nil {
		t.Fatalf("yes: %v\n%s", err, out)
	}
	if !core.ExistingFile(filepath.Join(chosen, "config")) {
		t.Error("the archive did not move")
	}
}

// Choosing a folder changes chem_orc.yml and moves backups: while the
// dashboard holds the configuration lock it is refused before anything
// moves, for both kinds.
func TestBackupFolderRefusesWhileDashboardRuns(t *testing.T) {
	archSetup(t)
	own := folderTestSnapshots(t)
	chosen := filepath.Join(t.TempDir(), "eln-snapshots")
	holdLockLikeTheDashboard(t)

	for _, kind := range []string{"snapshots", "archives"} {
		_, err := runArch(t, true, "instance", "settings", "backups", kind, "folder", "-n", "testinst", "--path", chosen, "--move")
		if err == nil || !strings.Contains(err.Error(), "dashboard") {
			t.Errorf("%s folder while the dashboard runs: %v; want a refusal naming the dashboard", kind, err)
		}
	}
	if f, _ := backup.LocalFolderOf("testinst", core.BackupKindSnapshot); f.Chosen {
		t.Error("the folder changed although the command was refused")
	}
	if entries, _ := os.ReadDir(own); len(entries) != 1 {
		t.Errorf("the snapshot moved: %v", entries)
	}
	if _, err := os.Stat(chosen); !os.IsNotExist(err) {
		t.Errorf("the chosen folder was made: %v", err)
	}
}
