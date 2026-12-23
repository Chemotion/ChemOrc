package engine

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// removeBackupsFixture is a work folder with one instance, alpha
// (alpha-a1b2c3), whose backup/ and archive/ hold files when withFiles,
// and whose archive password is in chem_orc.yml. Docker answers nothing.
func removeBackupsFixture(t *testing.T, withFiles bool) string {
	t.Helper()
	origWorkDir, origConf, origCall, origExec, origNow := core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand, removeNow
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand, removeNow = origWorkDir, origConf, origCall, origExec, origNow
	})
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	removeNow = func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local) }
	cfg := core.WorkPath(core.DefaultConfigFilepath)
	yml := "version: \"3.0\"\ncli_state:\n  selected: beta\n  version: 3.0.0\ninstances:\n  alpha:\n    name: alpha-a1b2c3\n    image: complat/chemotion:eln-4.0.2\n    port: 4000\n    accessaddress: http://localhost:4000\n"
	if err := os.WriteFile(cfg, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfg)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3")
	for _, f := range []string{core.InstanceBackupFolder, core.InstanceArchiveFolder, "shared"} {
		if err := core.MkdirAllDefault(core.JoinPath(dir, f)); err != nil {
			t.Fatal(err)
		}
	}
	if withFiles {
		for _, f := range []string{core.InstanceBackupFolder + "/alpha-a1b2c3-4.0.2-20261201-020000.sql.gz", core.InstanceArchiveFolder + "/config"} {
			if err := core.WriteFileDefault(core.JoinPath(dir, f), []byte("x")); err != nil {
				t.Fatal(err)
			}
		}
		coretest.SetArchivePassword(t, "alpha-a1b2c3", "s3cr3t")
	}
	return dir
}

// A removed instance's backups are kept, moved aside with the archive's
// password; a second removal on the same second gets its own folder.
func TestRemoveInstance_KeepsBackupsAside(t *testing.T) {
	dir := removeBackupsFixture(t, true)
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3"+core.RemovedFolderInfix+"20261207-100000")); err != nil {
		t.Fatal(err)
	}
	keptIn, err := RemoveInstance("alpha", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := core.WorkPath(core.InstancesWord, "alpha-a1b2c3"+core.RemovedFolderInfix+"20261207-100000-2"); keptIn != want {
		t.Errorf("kept in %q, want %q", keptIn, want)
	}
	if core.ExistingDir(dir) {
		t.Error("the instance folder is still there")
	}
	for _, f := range []string{core.InstanceBackupFolder + "/alpha-a1b2c3-4.0.2-20261201-020000.sql.gz", core.InstanceArchiveFolder + "/config"} {
		if !core.ExistingFile(filepath.Join(keptIn, f)) {
			t.Errorf("%s was not kept", f)
		}
	}
	// the credentials stay, under the name of the folder the backups are in
	if coretest.ArchivePasswordOf(t, filepath.Base(keptIn)) != "s3cr3t" || coretest.ArchivePasswordOf(t, "alpha-a1b2c3") != "" {
		t.Error("the archive's password did not go with the backups")
	}
	if matches, _ := filepath.Glob(filepath.Join(keptIn, "*", "*password*")); len(matches) != 0 {
		t.Errorf("a password file was written: %v", matches)
	}
}

// An instance whose only backups are at a remote place keeps its
// credentials aside too: they are all that reaches those backups.
func TestRemoveInstance_KeepsTheCredentialsOfARemotePlace(t *testing.T) {
	removeBackupsFixture(t, false)
	if err := core.UpdateInstanceCredentials("alpha-a1b2c3", "test", func(c *core.InstanceCredentials) error {
		c.ArchivePassword = "pw"
		c.Places = map[string]core.CredentialsPlace{core.BackupKindArchive: {Location: "s3:https://s3.example.org/b/alpha"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	keptIn, key, err := RemoveInstanceKeeping("alpha", false, false)
	if err != nil || keptIn != "" || key == "" {
		t.Fatalf("kept in %q under %q, %v", keptIn, key, err)
	}
	c, _ := core.ReadCredentials()
	if c.Of(key).Places[core.BackupKindArchive].Location != "s3:https://s3.example.org/b/alpha" {
		t.Errorf("the remote place was not kept: %+v", c)
	}
	// with no backup here, no folder is left for them
	if entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord)); len(entries) != 0 {
		t.Errorf("instances/ holds %v", entries)
	}
}

// --with-backups deletes them; an instance without backups keeps nothing.
func TestRemoveInstance_WithBackupsAndWithout(t *testing.T) {
	for _, tc := range []struct {
		name               string
		files, withBackups bool
	}{{"with-backups", true, true}, {"no backups", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := removeBackupsFixture(t, tc.files)
			keptIn, err := RemoveInstance("alpha", false, tc.withBackups)
			if err != nil {
				t.Fatal(err)
			}
			if keptIn != "" {
				t.Errorf("kept the backups in %s", keptIn)
			}
			entries, _ := os.ReadDir(filepath.Dir(dir))
			if len(entries) != 0 {
				t.Errorf("instances/ holds %v", entries)
			}
			if c, _ := core.ReadCredentials(); len(c.Instances) != 0 {
				t.Errorf("credentials left: %v", c.Instances)
			}
		})
	}
}

// recordCompose records the compose calls of a removal; fail, when set,
// decides which of them fail.
func recordCompose(t *testing.T, fail func(args []string) error) *[]string {
	t.Helper()
	var calls []string
	core.CallVirtualizerDir = func(_ string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		if fail != nil {
			return fail(args)
		}
		return nil
	}
	return &calls
}

// When the backups can't be kept, no volume has been removed yet and the
// message says what state the instance is in.
func TestRemoveInstance_KeepFailureLeavesVolumes(t *testing.T) {
	dir := removeBackupsFixture(t, true)
	calls := recordCompose(t, nil)
	// an unreadable backup/ makes keeping them fail
	if err := os.RemoveAll(filepath.Join(dir, core.InstanceBackupFolder)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.InstanceBackupFolder), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := RemoveInstance("alpha", false, false)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, c := range *calls {
		if strings.Contains(c, "--volumes") {
			t.Errorf("volumes were removed before the backups were kept: %s", c)
		}
	}
	for _, want := range []string{"nothing was removed", "data and backups are all still there", "turn it on"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if !core.ExistingDir(dir) {
		t.Error("the instance folder is gone")
	}
}

// A failing volume removal after the backups were moved says where they are.
func TestRemoveInstance_VolumeFailureKeepsTheBackupsInPlace(t *testing.T) {
	removeBackupsFixture(t, true)
	recordCompose(t, func(args []string) error {
		if strings.Contains(strings.Join(args, " "), "--volumes") {
			return core.ToError("volume busy")
		}
		return nil
	})
	keptIn, err := RemoveInstance("alpha", false, false)
	if err == nil || keptIn != "" || !strings.Contains(err.Error(), "back in place") {
		t.Fatalf("keptIn %q, err %v: the instance stays, so its backups must be back", keptIn, err)
	}
	if !core.ExistingFile(core.WorkPath(core.InstancesWord, "alpha-a1b2c3", core.InstanceArchiveFolder, "config")) {
		t.Error("the backups were not put back")
	}
	if coretest.ArchivePasswordOf(t, "alpha-a1b2c3") != "s3cr3t" {
		t.Error("the credentials were not put back")
	}
}

// A failing volume removal puts back credentials that were kept with no
// backup here.
func TestRemoveInstance_VolumeFailurePutsTheCredentialsBack(t *testing.T) {
	removeBackupsFixture(t, false)
	coretest.SetArchivePassword(t, "alpha-a1b2c3", "s3cr3t")
	recordCompose(t, func(args []string) error {
		if strings.Contains(strings.Join(args, " "), "--volumes") {
			return core.ToError("volume busy")
		}
		return nil
	})
	keptIn, key, err := RemoveInstanceKeeping("alpha", false, false)
	if err == nil || keptIn != "" || key != "" || !strings.Contains(err.Error(), "back in place") {
		t.Fatalf("keptIn %q, key %q, err %v", keptIn, key, err)
	}
	if coretest.ArchivePasswordOf(t, "alpha-a1b2c3") != "s3cr3t" {
		t.Error("the credentials were not put back")
	}
}

// The containers are stopped, not removed, before the backups are moved: the
// volumes without a name are removed only together with their containers.
func TestRemoveInstance_StopThenDownWithVolumes(t *testing.T) {
	for force, halt := range map[bool]string{false: "compose stop --timeout " + core.StopTimeoutSeconds, true: "compose kill"} {
		removeBackupsFixture(t, true)
		calls := recordCompose(t, nil)
		if _, err := RemoveInstance("alpha", force, false); err != nil {
			t.Fatal(err)
		}
		if want := halt + "|compose down --remove-orphans --volumes"; !strings.HasPrefix(strings.Join(*calls, "|"), want) || strings.Count(strings.Join(*calls, "|"), "compose down") != 1 {
			t.Errorf("force %v: calls %v, want %s", force, *calls, want)
		}
	}
}

// Folders chosen for the backups, outside the instance's folder, are never
// touched by a removal, even with the backups: the archive password stays,
// under the key of the removed instance, with an archive folder that stays.
func TestRemoveInstance_KeepsTheChosenFolders(t *testing.T) {
	removeBackupsFixture(t, false)
	snapshots, archives := filepath.Join(t.TempDir(), "snapshots"), filepath.Join(t.TempDir(), "archives")
	for _, f := range []string{filepath.Join(snapshots, "alpha-a1b2c3-4.0.2-20261201-020000.sql.gz"), filepath.Join(archives, "config")} {
		if err := core.MkdirAllDefault(filepath.Dir(f)); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteFileDefault(f, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	core.Conf.Set(core.BackupFolderKey("alpha", core.BackupKindSnapshot), snapshots)
	core.Conf.Set(core.BackupFolderKey("alpha", core.BackupKindArchive), archives)
	coretest.SetArchivePassword(t, "alpha-a1b2c3", "s3cr3t")
	if got := core.ChosenBackupFolders("alpha-a1b2c3"); got[core.BackupKindSnapshot] != snapshots || got[core.BackupKindArchive] != archives {
		t.Fatalf("ChosenBackupFolders = %v", got)
	}

	_, key, err := RemoveInstanceKeeping("alpha", true, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(snapshots, "alpha-a1b2c3-4.0.2-20261201-020000.sql.gz"), filepath.Join(archives, "config")} {
		if !core.ExistingFile(f) {
			t.Errorf("%s went with the instance", f)
		}
	}
	if want := "alpha-a1b2c3" + core.RemovedFolderInfix + "20261207-100000"; key != want || coretest.ArchivePasswordOf(t, want) != "s3cr3t" {
		t.Errorf("the password of the archive that stays was not kept under %s (kept under %q)", want, key)
	}
}

// Deleting the backups with the instance keeps the backup keys of the
// encrypted sets in a chosen snapshot folder, which stays: without them,
// those sets can't be opened. A chosen folder without encrypted sets, and
// no other backups that stay, keeps nothing.
func TestRemoveInstance_WithBackupsKeepsTheKeysOfAChosenSnapshotFolder(t *testing.T) {
	for i, encrypted := range []bool{true, false, true} {
		removeBackupsFixture(t, true)
		snapshots := filepath.Join(t.TempDir(), "snapshots")
		name := "alpha-a1b2c3-4.0.2-20261201-020000.sql.gz"
		switch {
		case encrypted && i == 0:
			name = "alpha-a1b2c3-4.0.2-20261201-020000" + core.BackupManifestSuffix
		case encrypted: // encrypted files whose manifest is missing
			name += core.BackupEncryptedSuffix
		}
		if err := core.MkdirAllDefault(snapshots); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteFileDefault(filepath.Join(snapshots, name), []byte("x")); err != nil {
			t.Fatal(err)
		}
		core.Conf.Set(core.BackupFolderKey("alpha", core.BackupKindSnapshot), snapshots)
		if err := core.UpdateInstanceCredentials("alpha-a1b2c3", "test", func(c *core.InstanceCredentials) error {
			c.BackupKeys = map[string]string{"k1": "AGE-SECRET-KEY-1"}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		_, key, err := RemoveInstanceKeeping("alpha", false, true)
		if err != nil {
			t.Fatal(err)
		}
		c, _ := core.ReadCredentials()
		want := "alpha-a1b2c3" + core.RemovedFolderInfix + "20261207-100000"
		if encrypted && (key != want || c.Of(want).BackupKeys["k1"] == "") {
			t.Errorf("encrypted sets stay: kept under %q, credentials %+v", key, c.Instances)
		}
		if !encrypted && (key != "" || len(c.Instances) != 0) {
			t.Errorf("no encrypted sets stay: kept under %q, credentials %+v", key, c.Instances)
		}
		if encrypted {
			if notice := RemoteLoginsKeptNotice("alpha", key); !strings.Contains(notice, "keys") || strings.Contains(notice, "remote places") {
				t.Errorf("notice %q", notice)
			}
		}
	}
}

// Deleting the backups with the instance keeps the logins of its remote
// places in the credentials file, under a key of the removed instance: what
// is at a remote place is never deleted, and without the logins nobody could
// reach it. Local-only secrets go with the backups.
func TestRemoveInstance_WithBackupsKeepsTheRemotePlaces(t *testing.T) {
	removeBackupsFixture(t, true)
	if err := core.UpdateInstanceCredentials("alpha-a1b2c3", "test", func(c *core.InstanceCredentials) error {
		c.Places = map[string]core.CredentialsPlace{core.BackupKindArchive: {Location: "s3:https://s3.example.org/b/alpha", Variables: map[string]string{"AWS_SECRET_ACCESS_KEY": "k"}}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	core.ResetCredentialsChangedForTest()
	keptIn, loginsKey, err := RemoveInstanceKeeping("alpha", false, true)
	if err != nil {
		t.Fatal(err)
	}
	wantKey := "alpha-a1b2c3" + core.RemovedFolderInfix + "20261207-100000"
	if keptIn != "" || loginsKey != wantKey {
		t.Fatalf("kept in %q, logins under %q; want \"\" and %q", keptIn, loginsKey, wantKey)
	}
	c, _ := core.ReadCredentials()
	if len(c.Instances) != 1 || c.Of(wantKey).Places[core.BackupKindArchive].Variables["AWS_SECRET_ACCESS_KEY"] != "k" || c.Of(wantKey).ArchivePassword != "s3cr3t" {
		t.Errorf("credentials = %+v", c.Instances)
	}
	if !core.CredentialsChangedThisRun() {
		t.Error("the change of the credentials file was not noted")
	}
	if entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord)); len(entries) != 0 {
		t.Errorf("instances/ holds %v", entries)
	}
}

// Encrypted sets in a chosen snapshot folder need the backup keys, whatever
// the folder's name holds (glob characters); a folder that can't be read
// may hold them too, so the keys are kept.
func TestNeededByEncryptedSetsInAnyFolder(t *testing.T) {
	entry := core.InstanceCredentials{BackupKeys: map[string]string{"0123456789ab": "key"}}
	folder := filepath.Join(t.TempDir(), "backups [lab]")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "main-1-4.0.2-20261208-101500"+core.BackupManifestSuffix), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := neededBy(entry, map[string]string{core.BackupKindSnapshot: folder}); len(got) != 1 {
		t.Errorf("encrypted sets in %s: needed by %v", folder, got)
	}
	unreadable := filepath.Join(t.TempDir(), "file-not-folder")
	if err := os.WriteFile(unreadable, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := neededBy(entry, map[string]string{core.BackupKindSnapshot: unreadable}); len(got) != 1 {
		t.Errorf("a folder that can't be read: needed by %v", got)
	}
	empty := t.TempDir()
	if got := neededBy(entry, map[string]string{core.BackupKindSnapshot: empty}); len(got) != 0 {
		t.Errorf("no sets: needed by %v", got)
	}
	if got := neededBy(entry, map[string]string{core.BackupKindSnapshot: filepath.Join(empty, "gone")}); len(got) != 0 {
		t.Errorf("a folder that is gone: needed by %v", got)
	}
}
