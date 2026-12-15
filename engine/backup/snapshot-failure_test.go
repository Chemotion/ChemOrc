package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// A full snapshot that fails after its folder and settings were written
// leaves nothing of the set behind, and leaves another set alone.
func TestTakeSnapshot_FailureLeavesNoPartialSet(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "snapfail")
	dir := core.InstanceBackupDir(internal)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, internal+"-4.0.2-20200101-000000.settings.yml")
	if err := os.WriteFile(other, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	core.CallVirtualizerDir = func(_ string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "chemotion backup") {
			return coretest.ErrStubFailed
		}
		return nil
	}
	if _, err := TakeSnapshot("snapfail", core.PortionFull); err == nil {
		t.Fatal("expected the snapshot to fail")
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != filepath.Base(other) {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("expected only the earlier set's file to remain, found %v", names)
	}
}

// The interrupt's clean-up removes the files of its stamp, the hidden
// temporary names and the encrypted copies, and no other set's.
func TestRemoveSnapshotStamp(t *testing.T) {
	dir := t.TempDir()
	mine := []string{"m-4.0.2-20261209-045356.folder.tar.gz", "m-4.0.2-20261209-045356.sql.gz.age", ".partial-m-4.0.2-20261209-045356.sql.gz", ".copying-m-4.0.2-20261209-045356.data.tar.gz"}
	theirs := []string{"m-4.0.2-20261209-045357.folder.tar.gz", "m-4.0.2-20261208-045356.settings.yml", "notes.txt"}
	for _, f := range append(append([]string{}, mine...), theirs...) {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	removeSnapshotStamp(dir, "m", "20261209-045356")
	for _, f := range mine {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s was not removed", f)
		}
	}
	for _, f := range theirs {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s was removed: %v", f, err)
		}
	}
}
