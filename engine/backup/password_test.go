package backup

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// assertNowhereBut fails when any file below root other than the
// credentials file holds secret.
func assertNowhereBut(t *testing.T, root, secret string) {
	t.Helper()
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path == core.CredentialsPath() {
			return nil
		}
		if content, _ := os.ReadFile(path); strings.Contains(string(content), secret) {
			t.Errorf("%s holds the secret", path)
		}
		return nil
	})
}

// A new archive password goes into the credentials file only, and the user
// is told where it is and what it is for.
func TestArchivePassword_MadeAndKeptInTheCredentialsFile(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "pw")
	buf, _ := coretest.CaptureLog(t)
	pass, err := GetResticPassword("pw", true)
	if err != nil || pass == "" {
		t.Fatalf("GetResticPassword: %q, %v", pass, err)
	}
	c, err := core.ReadCredentials()
	if err != nil || c.Of(internal).ArchivePassword != pass {
		t.Fatalf("the password is not in the credentials file: %v", err)
	}
	if ArchivePassword("pw") != pass {
		t.Error("ArchivePassword does not read it")
	}
	assertNowhereBut(t, core.WorkDir, pass)
	if log := buf.String(); !strings.Contains(log, "needed to open the archive") || !strings.Contains(log, core.CredentialsLossWarning) || !strings.Contains(log, core.CredentialsFilename) || strings.Contains(log, pass) {
		t.Errorf("the notice (and no password) in the log:\n%s", log)
	}
	// asked again: the same one
	if again, _ := GetResticPassword("pw", true); again != pass {
		t.Error("a second password was made")
	}
}

// An archive whose password is not in the credentials file is refused,
// never given a new password.
func TestArchivePassword_ArchiveWithoutItIsRefused(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "pw")
	dir := core.InstanceArchiveDir(internal)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "config"), []byte("x"), 0600)
	if _, err := GetResticPassword("pw", true); err == nil || !strings.Contains(err.Error(), core.CredentialsFilename) {
		t.Errorf("an archive without its password: %v", err)
	}
	if _, exists := core.CredentialsVersion(); exists {
		t.Error("a password was made for an archive that has one")
	}
}

// No snapshot set, and no settings file in it, holds the archive password.
func TestSnapshotCarriesNoArchivePassword(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "pw")
	if err := SetArchivePasswordOf(internal, "s3cr3t-of-the-archive"); err != nil {
		t.Fatal(err)
	}
	for _, portion := range []string{core.PortionFull, core.PortionDB} {
		if _, err := TakeSnapshot("pw", portion); err != nil {
			t.Fatal(err)
		}
	}
	assertNowhereBut(t, core.WorkDir, "s3cr3t-of-the-archive")
}
