package cli

import (
	"strings"
	"testing"
)

// --remove-retired asks engine to remove the old instance once the new one
// runs, --keep-retired to keep it; naming both is refused before anything
// is restored.
func TestRestoreRemoveRetiredFlag(t *testing.T) {
	defer testSetup(t)()
	got := restoreFixture(t)
	testRunningState = true // a running instance has to be told what to do with the old one

	if _, err := runRestore(t, "--quiet", "--take-name", "--move-backups", "--remove-retired"); err != nil {
		t.Fatal(err)
	}
	if o := *got; o == nil || !o.RemoveRetired {
		t.Errorf("--remove-retired: options %+v", o)
	}
	*got = nil
	if _, err := runRestore(t, "--quiet", "--take-name", "--move-backups", "--keep-retired"); err != nil {
		t.Fatal(err)
	}
	if o := *got; o == nil || o.RemoveRetired {
		t.Errorf("--keep-retired: options %+v", o)
	}
	*got = nil
	if _, err := runRestore(t, "--quiet", "--take-name", "--move-backups", "--remove-retired", "--keep-retired"); err == nil || !strings.Contains(err.Error(), "contradict") {
		t.Errorf("both flags: %v", err)
	}
	if *got != nil {
		t.Error("restored although the flags contradict")
	}
	*got = nil
	if _, err := runRestore(t, "--quiet", "--take-name", "--move-backups"); err == nil || !strings.Contains(err.Error(), "--remove-retired or --keep-retired") {
		t.Errorf("a running instance without a choice: %v", err)
	}
}
