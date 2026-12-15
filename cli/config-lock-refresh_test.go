package cli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// anotherProcessWrites changes chem_orc.yml as another chemOrc process
// would: in the file only.
func anotherProcessWrites(t *testing.T, replace ...string) {
	t.Helper()
	file := core.Conf.ConfigFileUsed()
	old, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.NewReplacer(replace...).Replace(string(old))
	if changed == string(old) {
		t.Fatalf("nothing to replace in\n%s", old)
	}
	if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
}

// A scheduled backup that waited while the dashboard restored the instance
// backs up the new one: the name means another folder now.
func TestBackupAfterARestoreElsewhereMeansTheNewInstance(t *testing.T) {
	defer testSetup(t)()
	holdLockLikeTheDashboard(t)
	t.Cleanup(core.ReleaseOpsLock)
	anotherProcessWrites(t, "testinst-12345", "testinst-67890")
	if err := lockConfigFor(findCommand(t, "instance backup snapshot")); err != nil {
		t.Fatal(err)
	}
	if got := core.GetInternalName("testinst"); got != "testinst-67890" {
		t.Errorf("testinst is still %s", got)
	}
}

// A menu that was left open doesn't write its old configuration over a newer
// one, and what this run was started with stays.
func TestCommandFromAnOldMenuKeepsTheNewerConfiguration(t *testing.T) {
	defer testSetup(t)()
	core.ReleaseConfigLock()
	t.Cleanup(core.ReleaseOpsLock)
	anotherProcessWrites(t, "http://localhost:4000", "http://localhost:4321")
	menuDepth = 1
	defer func() { menuDepth = 0 }()
	if err := lockConfigFor(findCommand(t, "instance settings config set")); err != nil {
		t.Fatal(err)
	}
	if core.CurrentInstance != "testinst" {
		t.Errorf("selected: %q", core.CurrentInstance)
	}
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(core.Conf.ConfigFileUsed()); !strings.Contains(string(got), "localhost:4321") {
		t.Errorf("the newer address is lost:\n%s", got)
	}
}

// The instance the menu showed is gone: nothing is done to another one.
func TestCommandFromAMenuWhoseInstanceIsGone(t *testing.T) {
	defer testSetup(t)()
	core.ReleaseConfigLock()
	t.Cleanup(core.ReleaseOpsLock)
	anotherProcessWrites(t, "  testinst:", "  other:", "selected: testinst", "selected: other")
	menuDepth = 1
	err := lockConfigFor(findCommand(t, "instance settings config set"))
	menuDepth = 0
	if err == nil || !strings.Contains(err.Error(), "testinst is no longer an instance") {
		t.Errorf("error %v", err)
	}
	if core.CurrentInstance != "other" {
		t.Errorf("selected now: %q, want the stored selection", core.CurrentInstance)
	}
}

// Without the lock, an old copy is never written over a newer file.
func TestWriteConfigWithoutTheLockRefusesAnOldCopy(t *testing.T) {
	defer testSetup(t)()
	core.ReleaseConfigLock()
	anotherProcessWrites(t, "http://localhost:4000", "http://localhost:4321")
	if err := core.WriteConfig(false); !errors.Is(err, core.ErrConfigLocked) {
		t.Errorf("error %v", err)
	}
	if got, _ := os.ReadFile(core.Conf.ConfigFileUsed()); !strings.Contains(string(got), "localhost:4321") {
		t.Errorf("the newer file was overwritten:\n%s", got)
	}
}
