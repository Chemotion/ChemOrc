package core

import (
	"strings"
	"testing"
)

// TestAcquireGUILockRejectsConcurrentSecondHolder is the regression guard:
// two concurrent `gui`/`gui headless`
// invocations against the same working directory must not both succeed —
// the second must fail cleanly on the chem_orc.lock file instead of racing
// the first (e.g. both binding the same port, or corrupting shared state).
func TestAcquireGUILockRejectsConcurrentSecondHolder(t *testing.T) {
	coreTestFixture(t)
	Conf.SetConfigFile(WorkDir.Join(DefaultConfigFilepath).String())

	first, err := AcquireGUILock()
	if err != nil {
		t.Fatalf("first AcquireGUILock failed: %v", err)
	}
	defer first.Unlock()

	if _, err := AcquireGUILock(); err == nil {
		t.Fatalf("expected a second concurrent AcquireGUILock to fail while the first is still held")
	} else if !strings.Contains(err.Error(), "already running") {
		t.Errorf("unexpected error: %v", err)
	}

	first.Unlock()

	// Once released, a fresh acquire must succeed again (e.g. gui headless
	// restarted after a clean shutdown).
	second, err := AcquireGUILock()
	if err != nil {
		t.Fatalf("AcquireGUILock after Unlock failed: %v", err)
	}
	second.Unlock()
}

// TestAcquireGUILockUsesChemOrcLockFilename locks in the .chem_orc.lock
// filename/location (sibling of chem_orc.yml, not chem_orc.yml.gui.lock) —
// a cosmetic rename that had no dedicated test at all before this.
func TestAcquireGUILockUsesChemOrcLockFilename(t *testing.T) {
	coreTestFixture(t)
	Conf.SetConfigFile(WorkDir.Join(DefaultConfigFilepath).String())

	lock, err := AcquireGUILock()
	if err != nil {
		t.Fatalf("AcquireGUILock failed: %v", err)
	}
	defer lock.Unlock()

	expectedPath := WorkDir.Join(".chem_orc.lock").String()
	if !ExistingFile(expectedPath) {
		t.Errorf("expected the lock file at %s", expectedPath)
	}
}
