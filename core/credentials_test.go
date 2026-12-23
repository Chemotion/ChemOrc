package core

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestCredentialsFileWrittenPrivateAndWhole(t *testing.T) {
	coreTestFixture(t)
	ResetCredentialsChangedForTest()
	t.Cleanup(ResetCredentialsChangedForTest)
	if _, exists := CredentialsVersion(); exists {
		t.Fatal("a fresh work folder has a credentials file")
	}
	// nothing to keep: no file is made
	if err := UpdateCredentials("nothing", func(*Credentials) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if ExistingFile(CredentialsPath()) || CredentialsChangedThisRun() {
		t.Fatal("an empty change made a file")
	}
	err := UpdateInstanceCredentials("eln-ab12", "archive password", func(c *InstanceCredentials) error {
		c.ArchivePassword = "s3cret-pass"
		c.Places = map[string]CredentialsPlace{BackupKindArchive: {Location: "s3:https://example.org/b/eln", Variables: map[string]string{"AWS_SECRET_ACCESS_KEY": "xyz"}, KeyFile: "line1\nline2\n"}}
		c.BackupKeys = map[string]string{"0123456789ab": "# created\nAGE-SECRET-KEY-PQ-1X\n"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !CredentialsChangedThisRun() {
		t.Error("the change is not remembered for the notice")
	}
	info, err := os.Stat(CredentialsPath())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != CredentialsFileMode {
		t.Errorf("mode %v", info.Mode().Perm())
	}
	content, _ := os.ReadFile(CredentialsPath())
	if !strings.HasPrefix(string(content), "# "+CredentialsFilename) || !strings.Contains(string(content), "apart from the backups") {
		t.Errorf("no header:\n%s", content)
	}
	c, err := ReadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	got := c.Of("eln-ab12")
	if got.ArchivePassword != "s3cret-pass" || got.Places[BackupKindArchive].KeyFile != "line1\nline2\n" || got.BackupKeys["0123456789ab"] != "# created\nAGE-SECRET-KEY-PQ-1X\n" {
		t.Errorf("read back %+v", got)
	}
	if c.Version != CredentialsFileVersion {
		t.Errorf("version %d", c.Version)
	}
}

func TestCredentialsDamagedFileIsNeverWrittenOver(t *testing.T) {
	coreTestFixture(t)
	damaged := "version: 1\ninstances: [unclosed: secret-value\n"
	if err := os.WriteFile(CredentialsPath(), []byte(damaged), 0600); err != nil {
		t.Fatal(err)
	}
	err := UpdateInstanceCredentials("x", "password", func(c *InstanceCredentials) error { c.ArchivePassword = "p"; return nil })
	if err == nil {
		t.Fatal("a damaged file was changed")
	}
	if strings.Contains(err.Error(), "secret-value") {
		t.Errorf("the error quotes the file: %v", err)
	}
	if content, _ := os.ReadFile(CredentialsPath()); string(content) != damaged {
		t.Error("the damaged file was written over")
	}
	if _, err := ReadCredentials(); err == nil || strings.Contains(err.Error(), "secret-value") {
		t.Errorf("read: %v", err)
	}
}

func TestCredentialsOfNewerVersionAreNotChanged(t *testing.T) {
	coreTestFixture(t)
	if err := os.WriteFile(CredentialsPath(), []byte("version: 99\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := UpdateCredentials("changed x", func(*Credentials) error { return nil }); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Errorf("err %v", err)
	}
}

func TestMoveCredentialsMergesAndRefusesAClash(t *testing.T) {
	coreTestFixture(t)
	set := func(folder string, c InstanceCredentials) {
		t.Helper()
		if err := UpdateInstanceCredentials(folder, "test", func(e *InstanceCredentials) error { *e = c; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	set("old", InstanceCredentials{ArchivePassword: "p1", BackupKeys: map[string]string{"k1": "key1"},
		Places: map[string]CredentialsPlace{BackupKindSnapshot: {Location: "sftp:u@example.org:/s"}}})
	set("new", InstanceCredentials{BackupKeys: map[string]string{"k2": "key2"}})
	if err := MoveCredentials("old", "new"); err != nil {
		t.Fatal(err)
	}
	c, _ := ReadCredentials()
	if _, ok := c.Instances["old"]; ok {
		t.Error("the old entry stayed")
	}
	moved := c.Of("new")
	if moved.ArchivePassword != "p1" || len(moved.BackupKeys) != 2 || moved.Places[BackupKindSnapshot].Location != "sftp:u@example.org:/s" {
		t.Errorf("merged %+v", moved)
	}
	set("other", InstanceCredentials{ArchivePassword: "p2"})
	if err := MoveCredentials("other", "new"); err == nil || strings.Contains(err.Error(), "p2") {
		t.Errorf("a second password was taken, or told: %v", err)
	}
	if c, _ := ReadCredentials(); c.Of("other").ArchivePassword != "p2" || c.Of("new").ArchivePassword != "p1" {
		t.Error("a refused move changed the file")
	}
	// nothing to move: nothing changes
	if err := MoveCredentials("absent", "new"); err != nil {
		t.Error(err)
	}
}

func TestCredentialsSavedVersion(t *testing.T) {
	coreTestFixture(t)
	cfg := filepath.Join(WorkDir, DefaultConfigFilepath)
	if err := os.WriteFile(cfg, []byte("version: \"1\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	Conf.SetConfigFile(cfg)
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if _, unsaved := CredentialsUnsaved(); unsaved {
		t.Fatal("no file is unsaved")
	}
	if err := UpdateInstanceCredentials("a", "password", func(c *InstanceCredentials) error { c.ArchivePassword = "p"; return nil }); err != nil {
		t.Fatal(err)
	}
	version, unsaved := CredentialsUnsaved()
	if !unsaved || len(version) != 64 {
		t.Fatalf("a new file is saved (%q, %v)", version, unsaved)
	}
	if err := MarkCredentialsSaved(version, "test"); err != nil {
		t.Fatal(err)
	}
	if _, unsaved := CredentialsUnsaved(); unsaved {
		t.Error("still unsaved after the copy")
	}
	// recorded in its own private file; chem_orc.yml is not written
	if content, _ := os.ReadFile(cfg); string(content) != "version: \"1\"\n" {
		t.Errorf("chem_orc.yml was written: %s", content)
	}
	if content, _ := os.ReadFile(CredentialsSavedPath()); !strings.Contains(string(content), version) {
		t.Errorf("%s: %s", CredentialsSavedFilename, content)
	}
	if info, err := os.Stat(CredentialsSavedPath()); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != PrivateFileMode) {
		t.Errorf("%s: %v %v", CredentialsSavedFilename, info, err)
	}
	if err := UpdateInstanceCredentials("a", "password", func(c *InstanceCredentials) error { c.ArchivePassword = "q"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, unsaved := CredentialsUnsaved(); !unsaved {
		t.Error("a changed file counts as saved")
	}
	if ShortCredentialsVersion(version) != version[:CredentialsVersionLength] {
		t.Error("short version")
	}
}

// A copy is written private, never over a file that is there, and marks
// its version saved.
func TestCopyCredentials(t *testing.T) {
	coreTestFixture(t)
	cfg := filepath.Join(WorkDir, DefaultConfigFilepath)
	if err := os.WriteFile(cfg, []byte("version: \"1\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	Conf.SetConfigFile(cfg)
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "copy")
	if _, err := CopyCredentials(dest); err == nil {
		t.Fatal("a copy of no file was written")
	}
	if err := UpdateInstanceCredentials("a", "password", func(c *InstanceCredentials) error { c.ArchivePassword = "p"; return nil }); err != nil {
		t.Fatal(err)
	}
	version, err := CopyCredentials(dest)
	if err != nil {
		t.Fatal(err)
	}
	if _, unsaved := CredentialsUnsaved(); unsaved || version != CredentialsSavedVersion() {
		t.Error("the copy did not mark its version saved")
	}
	want, _ := os.ReadFile(CredentialsPath())
	got, _ := os.ReadFile(dest)
	if !bytes.Equal(got, want) {
		t.Error("the copy differs from the file")
	}
	if info, _ := os.Stat(dest); runtime.GOOS != "windows" && info.Mode().Perm() != CredentialsFileMode {
		t.Errorf("the copy has mode %v", info.Mode().Perm())
	}
	if _, err := CopyCredentials(dest); err == nil {
		t.Error("a copy was written over a file")
	}
	content, version2, err := CredentialsContent()
	if err != nil || version2 != version || !bytes.Equal(content, want) {
		t.Errorf("content: %v %v", err, version2 == version)
	}
}

// MergeInstanceCredentials fills what dst lacks from src and keeps the
// backup keys of both; the same password or place is no clash, another one
// is refused, and dst is left as it was.
func TestMergeInstanceCredentials(t *testing.T) {
	place := CredentialsPlace{Location: "s3:https://s3.example.org/b/x", Variables: map[string]string{"AWS_ACCESS_KEY_ID": "id"}}
	dst := InstanceCredentials{BackupKeys: map[string]string{"k1": "one"}}
	src := InstanceCredentials{ArchivePassword: "pw", Places: map[string]CredentialsPlace{BackupKindArchive: place}, BackupKeys: map[string]string{"k2": "two"}}
	merged, err := MergeInstanceCredentials(dst, src)
	if err != nil || merged.ArchivePassword != "pw" || merged.Places[BackupKindArchive].Location != place.Location || len(merged.BackupKeys) != 2 {
		t.Fatalf("merged %+v, %v", merged, err)
	}
	if again, err := MergeInstanceCredentials(merged, src); err != nil || again.ArchivePassword != "pw" {
		t.Errorf("merging the same again: %+v, %v", again, err)
	}
	if _, err := MergeInstanceCredentials(merged, InstanceCredentials{ArchivePassword: "other"}); err == nil || !strings.Contains(err.Error(), "archive password") {
		t.Errorf("another password: %v", err)
	}
	moved := place
	moved.Variables = map[string]string{"AWS_ACCESS_KEY_ID": "another"}
	if _, err := MergeInstanceCredentials(merged, InstanceCredentials{Places: map[string]CredentialsPlace{BackupKindArchive: moved}}); err == nil || !strings.Contains(err.Error(), place.Location) {
		t.Errorf("another place: %v", err)
	}
	if kept, err := MergeInstanceCredentials(InstanceCredentials{ArchivePassword: "pw"}, InstanceCredentials{}); err != nil || kept.ArchivePassword != "pw" {
		t.Errorf("merging nothing: %+v, %v", kept, err)
	}
}
