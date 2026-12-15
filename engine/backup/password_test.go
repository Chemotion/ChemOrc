package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func passwordKey(givenName string) string {
	return core.JoinKey(core.InstancesWord, givenName, core.ResticPasswordKey)
}

func assertPrivatePassword(t *testing.T, path, want string) {
	t.Helper()
	got, err := readPasswordFile(path)
	if err != nil || got != want {
		t.Errorf("%s holds %q, %v; want %q", path, got, err, want)
	}
	if info, err := os.Stat(path); err == nil && info.Mode().Perm() != core.PrivateFileMode {
		t.Errorf("%s has mode %o", path, info.Mode().Perm())
	}
}

// A new archive password goes into chem_orc.yml and, private, into the
// archive folder, and the user is told where it is and what it is for.
func TestArchivePassword_MadeAndKeptInTheArchiveFolder(t *testing.T) {
	coretest.DuplicateTestSetup(t, "pw")
	buf, _ := coretest.CaptureLog(t)
	pass, err := GetResticPassword("pw", true)
	if err != nil || pass == "" {
		t.Fatalf("GetResticPassword: %q, %v", pass, err)
	}
	if core.Conf.GetString(passwordKey("pw")) != pass {
		t.Error("the password is not in chem_orc.yml")
	}
	assertPrivatePassword(t, ArchivePasswordPath("pw"), pass)
	if log := buf.String(); !strings.Contains(log, "needed to open the archive") || !strings.Contains(log, core.BackupKeyLossWarning) || !strings.Contains(log, core.ResticPasswordFilename) || strings.Contains(log, pass) {
		t.Errorf("the notice (and no password) in the log:\n%s", log)
	}
}

// Backups moved in from another instance bring the archive's password in
// the archive folder: it is taken from there into chem_orc.yml.
func TestArchivePassword_TakenFromTheArchiveFolder(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "pw")
	dir := core.InstanceArchiveDir(internal)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "config"), []byte("x"), 0600)
	if err := os.WriteFile(filepath.Join(dir, core.ResticPasswordFilename), []byte("moved-in\n"), 0600); err != nil {
		t.Fatal(err)
	}
	pass, err := GetResticPassword("pw", false)
	if err != nil || pass != "moved-in" {
		t.Fatalf("GetResticPassword = %q, %v", pass, err)
	}
	if core.Conf.GetString(passwordKey("pw")) != "moved-in" {
		t.Error("the password was not put into chem_orc.yml")
	}
	// neither copy: a clear refusal that names where the copies are
	_ = os.Remove(filepath.Join(dir, core.ResticPasswordFilename))
	core.Conf.Set(passwordKey("pw"), "")
	if _, err := GetResticPassword("pw", true); err == nil || !strings.Contains(err.Error(), core.SnapshotResticPasswordSuffix) {
		t.Errorf("an archive without its password: %v", err)
	}
}

// Every snapshot set of an instance with an archive holds a private copy of
// the password; one without an archive has none.
func TestSnapshotCarriesTheArchivePassword(t *testing.T) {
	coretest.DuplicateTestSetup(t, "pw")
	set, err := TakeSnapshot("pw", core.PortionDB)
	if err != nil || set.ResticPassword != "" {
		t.Fatalf("no archive: %+v, %v", set, err)
	}
	core.Conf.Set(passwordKey("pw"), "s3cr3t")
	for _, portion := range []string{core.PortionFull, core.PortionDB} {
		set, err := TakeSnapshot("pw", portion)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(set.ResticPassword, core.SnapshotResticPasswordSuffix) {
			t.Fatalf("%s: the set has no copy of the password: %+v", portion, set)
		}
		assertPrivatePassword(t, set.ResticPassword, "s3cr3t")
	}
	list, _ := GetSnapshotsInfo("pw")
	for _, s := range list {
		if s.ResticPasswordFile == "" && s.FolderFile != "" {
			t.Errorf("the listing misses the password copy of %s", s.TimestampStr)
		}
	}
}
