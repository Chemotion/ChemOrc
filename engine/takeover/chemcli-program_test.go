package takeover

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The takeover sets chemCLI's program aside as <name>.old, not executable,
// so the folder's old program is not started by mistake.
func TestTakeOverSetsChemCLIProgramAside(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	for _, name := range core.ChemCLIProgramNames {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("program "+name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	done, err := takeOverFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(done.RetiredPrograms) != len(core.ChemCLIProgramNames) {
		t.Fatalf("retired %v", done.RetiredPrograms)
	}
	for _, name := range core.ChemCLIProgramNames {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s is still there (%v)", name, err)
		}
		info, err := os.Stat(filepath.Join(dir, name+core.RetiredProgramSuffix))
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 != 0 {
			t.Errorf("%s is still executable: %v", name, info.Mode())
		}
		if got, _ := os.ReadFile(filepath.Join(dir, name+core.RetiredProgramSuffix)); string(got) != "program "+name {
			t.Errorf("%s changed: %q", name, got)
		}
	}
}

// A folder without chemCLI's program has nothing to set aside.
func TestTakeOverWithoutChemCLIProgram(t *testing.T) {
	takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	done, err := takeOverFixture(t)
	if err != nil {
		t.Fatal(err)
	}
	if len(done.RetiredPrograms) != 0 {
		t.Errorf("retired %v", done.RetiredPrograms)
	}
}
