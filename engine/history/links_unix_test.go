//go:build unix

package history

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A restored file goes to the instance's folder, never through a link in it.
func TestHistoryRestoreFollowsNoLink(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	repo, err := historyForReading()
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	instance := filepath.Join(work, core.InstancesWord, "alpha-x1")
	if err := os.Rename(instance, instance+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, instance+"-link"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(instance, 0o755); err != nil {
		t.Fatal(err)
	}
	path := core.InstancesWord + "/alpha-x1/" + core.ComposeFilename
	if err := os.Symlink(filepath.Join(outside, "victim"), filepath.Join(work, path)); err != nil {
		t.Fatal(err)
	}
	if err := repo.restoreFile("HEAD", path); err == nil {
		t.Error("restored over a link")
	}
	if err := os.Remove(filepath.Join(work, path)); err != nil {
		t.Fatal(err)
	}
	if err := repo.restoreFile("HEAD", path); err != nil {
		t.Fatal(err)
	}
	if left, _ := filepath.Glob(filepath.Join(instance, ".chemorc-restore-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestRemoveAtUninstall(t *testing.T) {
	_, work := historyFixture(t)
	if err := HistoryEnable("cli"); err != nil {
		t.Fatal(err)
	}
	RemoveAtUninstall()
	if _, err := os.Stat(filepath.Join(work, core.HistoryDirName)); !os.IsNotExist(err) {
		t.Errorf("the history is left: %v", err)
	}
	HistoryRecord("system maintain uninstall", "cli", false)
	if HistoryRepoExists() {
		t.Error("the history was started again")
	}
}
