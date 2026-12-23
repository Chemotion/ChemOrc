package core

import (
	"os"
	"path/filepath"
	"testing"
)

// withTestHome points os.UserHomeDir() at a temp dir for the duration of the
// test, so ChemOrcStateFilePath() never touches the real user's home.
func withTestHome(t *testing.T) string {
	t.Helper()
	tempDir := t.TempDir()
	origHome, hadHome := os.LookupEnv("HOME")
	if err := os.Setenv("HOME", tempDir); err != nil {
		t.Fatalf("failed to set HOME: %v", err)
	}
	t.Cleanup(func() {
		if hadHome {
			_ = os.Setenv("HOME", origHome)
		} else {
			_ = os.Unsetenv("HOME")
		}
	})
	return tempDir
}

func TestWriteStateSectionKeepsSectionsIndependent(t *testing.T) {
	home := withTestHome(t)

	if err := WriteStateSection("dozzle_state", map[string]any{"port": 8090}); err != nil {
		t.Fatalf("writeStateSection(dozzle_state) failed: %v", err)
	}
	if err := WriteStateSection("goaccess_state", map[string]any{"port": 7890}); err != nil {
		t.Fatalf("writeStateSection(goaccess_state) failed: %v", err)
	}

	statePath := filepath.Join(home, ChemOrcStateFilename)
	if _, err := os.Stat(statePath); err != nil {
		t.Fatalf("expected shared state file to exist at %s: %v", statePath, err)
	}

	sections := ReadStateSections()
	dozzle, ok := sections["dozzle_state"].(map[string]any)
	if !ok {
		t.Fatalf("expected dozzle_state section, got: %v", sections)
	}
	if dozzle["port"] != 8090 {
		t.Errorf("expected dozzle_state.port=8090, got %v", dozzle["port"])
	}
	goaccess, ok := sections["goaccess_state"].(map[string]any)
	if !ok {
		t.Fatalf("expected goaccess_state section (writing dozzle_state should not clobber it), got: %v", sections)
	}
	if goaccess["port"] != 7890 {
		t.Errorf("expected goaccess_state.port=7890, got %v", goaccess["port"])
	}

	// Removing one section must leave the other untouched.
	RemoveStateSection("dozzle_state")
	sections = ReadStateSections()
	if _, stillThere := sections["dozzle_state"]; stillThere {
		t.Error("expected dozzle_state to be removed")
	}
	if _, stillThere := sections["goaccess_state"]; !stillThere {
		t.Error("expected goaccess_state to survive removing dozzle_state")
	}

	// Removing an already-absent (or never-present) section is a no-op, not
	// an error.
	RemoveStateSection("dozzle_state")
	RemoveStateSection("nonexistent_state")
}

func TestGUIStateFileDelegatesToSharedState(t *testing.T) {
	withTestHome(t)

	if err := WriteGUIStateFile(9999, "acid-zoom-crane-jolt"); err != nil {
		t.Fatalf("WriteGUIStateFile failed: %v", err)
	}
	sections := ReadStateSections()
	gui, ok := sections["gui_state"].(map[string]any)
	if !ok {
		t.Fatalf("expected gui_state section, got: %v", sections)
	}
	if gui["port"] != 9999 || gui["token"] != "acid-zoom-crane-jolt" {
		t.Errorf("unexpected gui_state contents: %v", gui)
	}

	RemoveGUIStateFile()
	sections = ReadStateSections()
	if _, stillThere := sections["gui_state"]; stillThere {
		t.Error("expected gui_state to be removed")
	}
}

// TestWriteStateSectionConcurrentWritesDontLoseUpdates is the regression
// test: writeStateSection/removeStateSection must not do
// an unlocked read-modify-write: two concurrent writers (e.g. a GUI
// headless start racing a Dozzle configure) could read the same "before"
// state and each write back a version missing the other's section. Fires
// many concurrent writers, each to its own section, and asserts every one
// survived - a lost-update race would show up as a missing section here.
func TestWriteStateSectionConcurrentWritesDontLoseUpdates(t *testing.T) {
	withTestHome(t)

	const n = 20
	done := make(chan error, n)
	for i := range n {
		go func(i int) {
			section := ToSprintf("section_%d", i)
			done <- WriteStateSection(section, map[string]any{"i": i})
		}(i)
	}
	for range n {
		if err := <-done; err != nil {
			t.Fatalf("writeStateSection failed: %v", err)
		}
	}

	sections := ReadStateSections()
	for i := range n {
		section := ToSprintf("section_%d", i)
		if _, ok := sections[section]; !ok {
			t.Errorf("expected %s to survive %d concurrent writers, but it's missing (lost update)", section, n)
		}
	}
}

func TestWriteStateSectionKeepsACopyOfUnparsableFile(t *testing.T) {
	home := withTestHome(t)
	path := filepath.Join(home, ChemOrcStateFilename)
	bad := "gui_state: [unclosed\n  : :\n"
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteStateSection("dozzle_state", map[string]any{"port": 1}); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(path + CorruptStateSuffix)
	if err != nil || string(kept) != bad {
		t.Fatalf("the unreadable file was not kept: %q, %v", kept, err)
	}
}
