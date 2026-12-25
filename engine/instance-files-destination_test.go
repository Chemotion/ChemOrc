//go:build unix

package engine

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A copy never goes over the files chemOrc keeps in the instance's folder.
func TestCopyIntoInstanceSparesOwnFiles(t *testing.T) {
	fileTestFixture(t, "inst1", "inst1-123")
	calls := fileTestStubCallVirtualizer(t, true)
	src := t.TempDir()
	for _, name := range []string{core.OrcComposeFilename, "notes.txt"} {
		if err := writeTestFile(src, name, "x"); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range [][2]string{
		{"notes.txt", core.OrcComposeFilename}, {"notes.txt", "sub/../" + core.OrcComposeFilename},
		{core.OrcComposeFilename, "."}, {core.OrcComposeFilename, ""},
	} {
		if err := CopyIntoInstance("inst1", filepath.Join(src, c[0]), c[1]); !errors.Is(err, ErrInstanceDestination) {
			t.Errorf("%s to %q: %v", c[0], c[1], err)
		}
	}
	if len(*calls) != 0 {
		t.Errorf("containers were run: %v", *calls)
	}
	if err := CopyIntoInstance("inst1", filepath.Join(src, "notes.txt"), "."); err != nil {
		t.Errorf("a file into the folder itself: %v", err)
	}
}

// Copying into a folder that is there leaves the permissions of its other
// files alone.
func TestCopyScriptOpensOnlyTheCopy(t *testing.T) {
	dir := t.TempDir()
	dest, private := filepath.Join(dir, "dest"), filepath.Join(dir, "dest", "private")
	src := filepath.Join(dir, "-new.txt")
	if err := os.Mkdir(dest, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{private, src} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mode := func(p string) os.FileMode {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		return info.Mode().Perm()
	}
	for _, to := range []string{dest, filepath.Join(dest, "sub", "as.txt")} {
		if out, err := exec.Command("sh", "-c", core.CopyScript, "sh", to, src).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	if mode(private) != 0o600 || mode(dest) != 0o700 {
		t.Errorf("modes of what was there: %v %v", mode(private), mode(dest))
	}
	if mode(filepath.Join(dest, "-new.txt")) != 0o666 || mode(filepath.Join(dest, "sub", "as.txt")) != 0o666 {
		t.Error("the copy is not open")
	}
}
