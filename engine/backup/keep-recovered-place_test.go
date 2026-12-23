package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// The snapshot place a recovery read from becomes the recovered instance's,
// kept here too, with its password; only the snapshot folder is made.
func TestKeepRecoveredPlace_Snapshots(t *testing.T) {
	resticTestSetup(t)
	l := s3SnapshotLocation()
	if err := KeepRecoveredPlace("inst1", "inst1-123", core.BackupKindSnapshot, l, "place-pw"); err != nil {
		t.Fatal(err)
	}
	place, err := PlaceOf("inst1", core.BackupKindSnapshot)
	if err != nil || place.Location != l.Location || !place.Local {
		t.Errorf("place %+v, %v; want %s kept here too", place, err, l.Location)
	}
	if got := ArchivePassword("inst1"); got != "place-pw" {
		t.Errorf("password %q", got)
	}
	if !core.ExistingDir(core.InstanceBackupDir("inst1-123")) {
		t.Error("the snapshot folder was not made")
	}
	if core.ExistingDir(resticRepoDir("inst1-123")) {
		t.Error("an archive folder was made for snapshots")
	}
}

// The archive place a recovery read from becomes the recovered instance's
// as it was (kept only there, here), with its password and its folder.
func TestKeepRecoveredPlace_Archives(t *testing.T) {
	resticTestSetup(t)
	l := s3Location()
	if err := KeepRecoveredPlace("inst1", "inst1-123", core.BackupKindArchive, l, "place-pw"); err != nil {
		t.Fatal(err)
	}
	place, err := PlaceOf("inst1", core.BackupKindArchive)
	if err != nil || place.Location != l.Location || place.Local {
		t.Errorf("place %+v, %v; want %s, kept only there", place, err, l.Location)
	}
	if got := ArchivePassword("inst1"); got != "place-pw" || !core.ExistingDir(resticRepoDir("inst1-123")) {
		t.Errorf("password %q, archive folder made %v", got, core.ExistingDir(resticRepoDir("inst1-123")))
	}
}

// The place's password replaces one stored before, unless a repository
// here was made with the stored one: then the place is refused and nothing
// changes. A place another instance uses is refused too.
func TestKeepRecoveredPlace_Refusals(t *testing.T) {
	resticTestSetup(t)
	coretest.SetArchivePassword(t, "inst1-123", "made-here")
	if err := KeepRecoveredPlace("inst1", "inst1-123", core.BackupKindArchive, s3Location(), "place-pw"); err != nil {
		t.Fatal(err)
	}
	if got := ArchivePassword("inst1"); got != "place-pw" {
		t.Errorf("nothing used the stored password, yet it stayed: %q", got)
	}

	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	madeHere := ArchivePassword("inst1")
	err := KeepRecoveredPlace("inst1", "inst1-123", core.BackupKindSnapshot, s3SnapshotLocation(), "place-pw")
	if err == nil || !strings.Contains(err.Error(), "password") {
		t.Fatalf("a place with another password than the archives here: %v", err)
	}
	if got := ArchivePassword("inst1"); madeHere == "" || got != madeHere {
		t.Errorf("the password of the archives here changed: %q, was %q", got, madeHere)
	}
	if c, _ := core.ReadCredentials(); len(c.Of("inst1-123").Places) != 0 {
		t.Errorf("the refused place was stored: %+v", c.Of("inst1-123"))
	}

	resticTestSetup(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "other", "name"), "other-456")
	_ = os.MkdirAll(filepath.Join(core.WorkDir, core.InstancesWord, "other-456"), 0o700)
	coretest.SetPlace(t, "other-456", core.BackupKindArchive, s3Location().Location)
	if err := KeepRecoveredPlace("inst1", "inst1-123", core.BackupKindArchive, s3Location(), "pw"); err == nil || !strings.Contains(err.Error(), "other") {
		t.Errorf("a place another instance uses: %v", err)
	}
}
