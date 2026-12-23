package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

func runEncCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var err error
	out := captureOutput(func() {
		rootCmd.SetArgs(args)
		err = rootCmd.Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	return out, err
}

// Switching on in quiet mode needs --i-understand-key-loss; with it a key
// is made, the warning shown, status tells it, off stops it, and the key
// exports to a new read-only file (quiet mode only to a file).
func TestBackupEncryptionCommands(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	t.Cleanup(backup.ResetKeyringForTest)

	if _, err := runEncCLI(t, "instance", "backup", "encryption", "on", "--quiet"); err == nil || !strings.Contains(err.Error(), "--i-understand-key-loss") {
		t.Fatalf("quiet on without the flag: %v", err)
	}
	if backup.GetEncryptionStatus("testinst").Enabled {
		t.Fatal("switched on without the confirmation")
	}
	out, err := runEncCLI(t, "instance", "backup", "encryption", "on", "--i-understand-key-loss")
	if err != nil {
		t.Fatal(err)
	}
	status := backup.GetEncryptionStatus("testinst")
	if !status.Enabled || !status.KeyStored || !strings.Contains(out, "Encrypted backups can only be restored with their key") || !strings.Contains(out, "Restic archives") {
		t.Fatalf("on: %+v\n%s", status, out)
	}
	if out, err = runEncCLI(t, "instance", "backup", "encryption", "status"); err != nil || !strings.Contains(out, status.KeyID) {
		t.Errorf("status: %v\n%s", err, out)
	}
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "key", "export", "--quiet"); err == nil || !strings.Contains(err.Error(), "--output") {
		t.Errorf("quiet export without --output: %v", err)
	}
	dest := filepath.Join(t.TempDir(), "copy.age-key")
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "key", "export", "--quiet", "--output", dest); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dest); err != nil || info.Mode().Perm() != core.BackupKeyFileMode {
		t.Errorf("the exported key: %v %v", info, err)
	}
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "key", "export", "--quiet", "--output", dest); err == nil {
		t.Error("an existing file was overwritten")
	}
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "off", "--quiet"); err != nil || backup.GetEncryptionStatus("testinst").Enabled {
		t.Errorf("off: %v", err)
	}
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "on", "--quiet", "--i-understand-key-loss", "--new-key"); err != nil || backup.GetEncryptionStatus("testinst").KeyID == status.KeyID {
		t.Errorf("on --new-key: %v", err)
	}
}

// An encrypted snapshot is listed with its key and the warning; restoring
// it without its key fails in quiet mode naming the key and --key-file,
// works with --key-file, and asks for the key file interactively.
func TestBackupEncryptionRestoreNeedsKey(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	t.Cleanup(backup.ResetKeyringForTest)
	got := restoreFixture(t)
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "on", "--quiet", "--i-understand-key-loss"); err != nil {
		t.Fatal(err)
	}
	keyID := backup.GetEncryptionStatus("testinst").KeyID
	if _, err := runEncCLI(t, "instance", "backup", "snapshot", "--quiet"); err != nil {
		t.Fatal(err)
	}
	out, err := runEncCLI(t, "instance", "backup", "list", "--type", "snapshot")
	if err != nil || !strings.Contains(out, "encrypted, key "+keyID) || !strings.Contains(out, "can only be restored with their key") {
		t.Fatalf("list: %v\n%s", err, out)
	}

	away := filepath.Join(t.TempDir(), "elsewhere.age-key")
	content, _ := backup.StoredKey(keyID)
	if err := os.WriteFile(away, content, 0o600); err != nil {
		t.Fatal(err)
	}
	forgetKeys(t)
	sets, _ := backup.RestorableSnapshots("testinst")
	stamp := sets[0].TimestampStr

	_, err = runRestore(t, stamp, "--quiet", "--take-name", "--keep-backups")
	if err == nil || !strings.Contains(err.Error(), keyID) || !strings.Contains(err.Error(), "--key-file") {
		t.Fatalf("quiet without the key: %v", err)
	}
	if *got != nil {
		t.Fatal("restored without the key")
	}
	if _, err := runRestore(t, stamp, "--quiet", "--take-name", "--keep-backups", "--key-file", away); err != nil {
		t.Fatalf("with --key-file: %v", err)
	}
	if *got == nil || (*got).Stamp != stamp {
		t.Fatalf("restored %+v", *got)
	}

	// interactively: the path is asked for
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	backup.ResetKeyringForTest()
	*got = nil
	asked := 0
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	prompter = stubPrompter{stringFn: func() string { asked++; return away }}
	if _, err := runRestore(t, stamp, "--take-name", "--keep-backups"); err != nil {
		t.Fatal(err)
	}
	if asked != 1 || *got == nil {
		t.Errorf("asked %d times, restored %+v", asked, *got)
	}
}

// A remote duplicate ships the key of an encrypted set: the one stored
// here; a key that is not stored can't be shipped.
func TestBackupEncryptionRemoteKeyFile(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	t.Cleanup(backup.ResetKeyringForTest)
	if _, err := runEncCLI(t, "instance", "backup", "encryption", "on", "--quiet", "--i-understand-key-loss"); err != nil {
		t.Fatal(err)
	}
	set, err := backup.TakeSnapshot("testinst", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	path, keyID, remove, err := setKeyFile(set.Manifest)
	if err != nil || keyID != backup.GetEncryptionStatus("testinst").KeyID {
		t.Fatalf("setKeyFile: %s %s %v", path, keyID, err)
	}
	stored, _ := backup.StoredKey(keyID)
	if content, _ := os.ReadFile(path); string(content) != string(stored) {
		t.Error("the shipped file does not hold the key")
	}
	if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("the shipped file: %v %v", info, err)
	}
	remove()
	if core.ExistingFile(path) {
		t.Error("the shipped file stayed")
	}
	forgetKeys(t)
	if _, _, _, err := setKeyFile(set.Manifest); err == nil || !strings.Contains(err.Error(), keyID) {
		t.Errorf("a missing key: %v", err)
	}
}

// forgetKeys removes every backup key from the credentials file, as if they
// were lost here.
func forgetKeys(t *testing.T) {
	t.Helper()
	if err := core.UpdateCredentials("test", func(c *core.Credentials) error {
		for folder, entry := range c.Instances {
			entry.BackupKeys = nil
			c.Instances[folder] = entry
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
