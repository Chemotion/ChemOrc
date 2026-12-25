package backup

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// localFolderFixture is an instance "main" (internal main-123) with two
// snapshot files and an archive repository in its folder; it records the
// container calls that try a folder.
func localFolderFixture(t *testing.T) (internal string, tries *[]string) {
	t.Helper()
	internal = coretest.DuplicateTestSetup(t, "main")
	backupDir := core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)
	for _, f := range []string{internal + "-4.1.0-20261201-000000" + core.SnapshotDBSuffix, internal + "-4.1.0-20261201-000000" + core.SnapshotDataSuffix} {
		if err := os.WriteFile(filepath.Join(backupDir, f), []byte("0123456789"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	archive := core.WorkPath(core.InstancesWord, internal, core.InstanceArchiveFolder)
	if err := os.MkdirAll(filepath.Join(archive, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(archive, "config"), []byte("repo"), 0o600); err != nil {
		t.Fatal(err)
	}
	tries = &[]string{}
	core.CallVirtualizer = func(args []string) error {
		if joined := strings.Join(args, " "); strings.Contains(joined, ":/check") {
			*tries = append(*tries, joined)
		}
		return nil
	}
	return internal, tries
}

// Choosing a folder on another disk moves the snapshots there only once the
// move is confirmed, records it, and mounts it at /backup; going back to the
// instance's own folder moves them back and forgets the setting.
func TestSetLocalFolderMovesTheSnapshots(t *testing.T) {
	internal, tries := localFolderFixture(t)
	coretest.OnAnotherDisk(t)
	own := core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)
	chosen := filepath.Join(t.TempDir(), "disk", "eln-snapshots")

	change, err := SetLocalFolder("main", core.BackupKindSnapshot, chosen, false)
	if !errors.Is(err, ErrLocalFolderMove) || change.Entries != 2 || change.Bytes != 20 || !strings.Contains(change.Message, "This moves") {
		t.Fatalf("unconfirmed: %+v, %v; want ErrLocalFolderMove with 2 entries of 20 bytes", change, err)
	}
	if core.ExistingDir(chosen) || core.BackupFolderChosen(internal, core.BackupKindSnapshot) {
		t.Fatal("an unconfirmed move changed something")
	}

	if _, err := SetLocalFolder("main", core.BackupKindSnapshot, chosen, true); err != nil {
		t.Fatalf("SetLocalFolder: %v", err)
	}
	if len(*tries) == 0 || !strings.Contains((*tries)[0], chosen+":/check") {
		t.Errorf("no container tried the folder: %v", *tries)
	}
	if entries, _ := os.ReadDir(chosen); len(entries) != 2 {
		t.Errorf("the chosen folder holds %v, want the 2 snapshot files", entries)
	}
	if core.ExistingDir(own) {
		t.Error("the instance's own backup folder was left behind")
	}
	if got := core.InstanceBackupDir(internal); got != chosen {
		t.Errorf("InstanceBackupDir = %q, want %q", got, chosen)
	}
	if got := GetBackupMountPath(core.WorkPath(core.InstancesWord, internal)); got != chosen {
		t.Errorf("compose.orc.yml mounts %q at /backup, want %q", got, chosen)
	}
	onDisk, err := core.ReadYAML(core.WorkPath(core.DefaultConfigFilepath))
	if err != nil || onDisk.GetString(core.BackupFolderKey("main", core.BackupKindSnapshot)) != chosen {
		t.Errorf("chem_orc.yml does not record the folder: %v", err)
	}
	if f, err := LocalFolderOf("main", core.BackupKindSnapshot); err != nil || !f.Chosen || f.Folder != chosen || f.Bytes != 20 {
		t.Errorf("LocalFolderOf = %+v, %v", f, err)
	}

	if _, err := SetLocalFolder("main", core.BackupKindSnapshot, "", true); err != nil {
		t.Fatalf("back to the instance's folder: %v", err)
	}
	if entries, _ := os.ReadDir(own); len(entries) != 2 {
		t.Errorf("the instance's folder holds %v after the move back", entries)
	}
	if !core.ExistingDir(chosen) {
		t.Error("the chosen folder itself was removed; it may be a mount point")
	}
	if core.BackupFolderChosen(internal, core.BackupKindSnapshot) || core.Conf.Get(core.JoinKey(core.InstancesWord, "main", core.BackupFoldersKey)) != nil {
		t.Error("the setting is still recorded")
	}
	if got := GetBackupMountPath(core.WorkPath(core.InstancesWord, internal)); got != core.BackupMountSource {
		t.Errorf("compose.orc.yml mounts %q, want %q again", got, core.BackupMountSource)
	}
}

// The archive repository moves whole; a network folder is allowed with a
// warning that recommends an SFTP remote place.
func TestSetLocalFolderMovesTheArchiveAndWarnsOfANetworkFolder(t *testing.T) {
	internal, _ := localFolderFixture(t)
	orig := core.FolderFileSystem
	t.Cleanup(func() { core.FolderFileSystem = orig })
	core.FolderFileSystem = func(string) string { return "nfs4" }
	chosen := filepath.Join(t.TempDir(), "nas", "eln-archive")
	change, err := SetLocalFolder("main", core.BackupKindArchive, chosen, true)
	if err != nil {
		t.Fatalf("SetLocalFolder: %v", err)
	}
	if change.Network != "NFS" || len(change.Warnings) != 1 || !strings.Contains(change.Warnings[0], "SFTP") {
		t.Errorf("no warning about the network folder: %+v", change)
	}
	if !core.ExistingFile(filepath.Join(chosen, "config")) || !core.ExistingDir(filepath.Join(chosen, "data")) {
		t.Error("the repository did not move")
	}
	if got := resticRepoDir(internal); got != chosen {
		t.Errorf("the archives are made in %q, want %q", got, chosen)
	}
}

// What can't be a folder of the backups is refused before anything moves.
func TestSetLocalFolderRefuses(t *testing.T) {
	internal, _ := localFolderFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "other", "name"), "other-456")
	othersFolder := filepath.Join(t.TempDir(), "others")
	core.Conf.Set(core.BackupFolderKey("other", core.BackupKindSnapshot), othersFolder)
	archives := filepath.Join(t.TempDir(), "archives")
	core.Conf.Set(core.BackupFolderKey("main", core.BackupKindArchive), archives)
	foreign := t.TempDir()
	_ = os.WriteFile(filepath.Join(foreign, "holiday.jpg"), []byte("x"), 0o600)
	same := t.TempDir()
	_ = os.WriteFile(filepath.Join(same, internal+"-4.1.0-20261201-000000"+core.SnapshotDBSuffix), []byte("x"), 0o600)
	for path, want := range map[string]string{
		othersFolder:                         "the snapshots of other",
		filepath.Join(othersFolder, "inner"): "one inside the other",
		archives:                             "the archives of this instance",
		core.WorkPath(core.InstancesWord, "else"): "inside the work folder",
		core.WorkPath("proxy"):                    "inside the work folder",
		"/srv/backups/$HOME":                      "can't hold",
		"/srv/backups:ro":                         "can't hold",
		"/srv/back\nups":                          "can't hold",
		"relative/folder":                         "full path",
		foreign:                                   "holiday.jpg",
		same:                                      "same names",
		filepath.Dir(core.WorkPath("x")):          "holds the",
	} {
		_, err := SetLocalFolder("main", core.BackupKindSnapshot, path, true)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err %v, want one saying %q", path, err, want)
		}
	}
	if entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)); len(entries) != 2 {
		t.Errorf("a refused change moved files: %v", entries)
	}
	// a folder holding only this instance's backups, and nothing to move: fine
	if err := os.RemoveAll(core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)); err != nil {
		t.Fatal(err)
	}
	if _, err := SetLocalFolder("main", core.BackupKindSnapshot, same, false); err != nil {
		t.Errorf("a folder of this instance's snapshots, nothing to move: %v", err)
	}
}

// A folder a container can't write to (an sshfs mount without allow_other)
// is refused with the fix; a check leaves no folder it made behind.
func TestCheckLocalFolderNamesTheFixAndChangesNothing(t *testing.T) {
	localFolderFixture(t)
	orig := core.FolderFileSystem
	t.Cleanup(func() { core.FolderFileSystem = orig })
	core.FolderFileSystem = func(string) string { return "fuse.sshfs" }
	core.CallVirtualizer = func(args []string) error {
		if slices.Contains(args, core.ImageBusybox) {
			return errors.New("permission denied")
		}
		return nil
	}
	base := t.TempDir()
	chosen := filepath.Join(base, "ssh", "eln")
	_, err := CheckLocalFolder("main", core.BackupKindSnapshot, chosen)
	if err == nil || !strings.Contains(err.Error(), "allow_other") {
		t.Fatalf("err %v, want the sshfs fix", err)
	}
	if core.ExistingDir(chosen) || core.ExistingDir(filepath.Dir(chosen)) {
		t.Error("the check left a folder it made")
	}
	core.CallVirtualizer = func([]string) error { return nil }
	change, err := CheckLocalFolder("main", core.BackupKindSnapshot, chosen)
	if err != nil || change.Entries != 2 || core.ExistingDir(filepath.Dir(chosen)) {
		t.Errorf("check: %+v, %v (folder left: %v)", change, err, core.ExistingDir(chosen))
	}
	if core.BackupFolderChosen("main-123", core.BackupKindSnapshot) {
		t.Error("the check recorded the folder")
	}
	// a parent that was there stays, and so does a folder with something in it
	if err := os.MkdirAll(filepath.Join(base, "ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := CheckLocalFolder("main", core.BackupKindSnapshot, chosen); err != nil || !core.ExistingDir(filepath.Join(base, "ssh")) || core.ExistingDir(chosen) {
		t.Errorf("with the parent there: %v", err)
	}
}

// Of the hidden files in a folder, only chemOrc's own and the Finder's
// belong to its backups: a folder of .git or .env is someone else's.
func TestBelongsInFolderTakesOnlyKnownHiddenFiles(t *testing.T) {
	for n, want := range map[string]bool{
		".git":                     false,
		".env":                     false,
		".ssh":                     false,
		core.BackupFolderCheckFile: true,
		".DS_Store":                true,
		".partial-main-123-4.1.0-20261201-000000.sql.gz": true,
		".copying-main-123-4.1.0-20261201-000000.sql.gz": true,
		".moving-archive":      true,
		".archive-compose-123": true,
	} {
		for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
			if got := belongsInFolder("main-123", kind, n, true); got != want {
				t.Errorf("%s in a %s folder: %v, want %v", n, kind, got, want)
			}
		}
	}
}

// A move that fails is moved back, and the folders made for it on the way
// go again.
func TestSetLocalFolderFailedMoveLeavesNoFolders(t *testing.T) {
	internal, _ := localFolderFixture(t)
	coretest.OnAnotherDisk(t)
	backupDir := core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)
	unreadable := filepath.Join(backupDir, internal+"-4.1.0-20261202-000000"+core.SnapshotDBSuffix)
	if err := os.WriteFile(unreadable, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	if f, err := os.Open(unreadable); err == nil {
		f.Close()
		t.Skip("the unreadable file can be read (running as root)")
	}
	base := t.TempDir()
	if _, err := SetLocalFolder("main", core.BackupKindSnapshot, filepath.Join(base, "disk", "eln", "snapshots"), true); err == nil {
		t.Fatal("the move of an unreadable file succeeded")
	}
	if entries, _ := os.ReadDir(base); len(entries) != 0 {
		t.Errorf("folders made for the move are left: %v", entries)
	}
	if entries, _ := os.ReadDir(backupDir); len(entries) != 3 {
		t.Errorf("the snapshots did not stay: %v", entries)
	}
}

// While the instance runs, its ELN container keeps the snapshot folder it
// started with at /backup until it is restarted; the change says so.
func TestCheckLocalFolderWarnsWhileRunning(t *testing.T) {
	localFolderFixture(t)
	exec := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = exec })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "ps --status running") {
			return []byte(core.PrimaryService + "\ndb\n"), nil
		}
		return exec(dir, stdin, name, args...)
	}
	change, err := CheckLocalFolder("main", core.BackupKindSnapshot, filepath.Join(t.TempDir(), "snapshots"))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(change.Warnings, func(w string) bool { return strings.Contains(w, "restart") }) {
		t.Errorf("warnings: %v", change.Warnings)
	}
}

// The lost+found of a disk mounted at the backup folder is the disk's: it is
// neither counted, which only root could, nor moved with the backups.
func TestSetLocalFolderLeavesLostAndFound(t *testing.T) {
	internal, _ := localFolderFixture(t)
	coretest.OnAnotherDisk(t)
	own := core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)
	lost := filepath.Join(own, core.LostAndFoundFolder)
	if err := os.Mkdir(lost, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lost, "#1"), []byte("0123456789"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lost, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(lost, 0o700) })
	chosen := filepath.Join(t.TempDir(), "disk", "eln-snapshots")
	change, err := SetLocalFolder("main", core.BackupKindSnapshot, chosen, false)
	if !errors.Is(err, ErrLocalFolderMove) || change.Entries != 2 || change.Bytes != 20 {
		t.Fatalf("unconfirmed: %+v, %v; want 2 entries of 20 bytes", change, err)
	}
	if _, err := SetLocalFolder("main", core.BackupKindSnapshot, chosen, true); err != nil {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(chosen); len(entries) != 2 {
		t.Errorf("the chosen folder holds %v, want the 2 snapshot files", entries)
	}
	if !core.ExistingDir(lost) {
		t.Error("lost+found went")
	}
}
