package core

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeFree(t *testing.T, free uint64, err error) *string {
	t.Helper()
	orig := FreeSpace
	t.Cleanup(func() { FreeSpace = orig })
	var asked string
	FreeSpace = func(dir string) (uint64, error) {
		asked = dir
		return free, err
	}
	return &asked
}

// A step that needs more than is free is refused with what it needs, what
// is free and the folder checked; one that fits goes on. A folder still to
// be made is checked through its nearest existing parent.
func TestRequireFreeSpace(t *testing.T) {
	root := t.TempDir()
	asked := fakeFree(t, 1<<30, nil)
	target := filepath.Join(root, "not", "yet")

	err := RequireFreeSpace("", "a test step", target, 2<<30)
	if err == nil {
		t.Fatal("2 GiB needed, 1 GiB free: want a refusal")
	}
	for _, want := range []string{"a test step", "1.0 GiB free", root, "needed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal %q lacks %q", err, want)
		}
	}
	if *asked != root {
		t.Errorf("checked %q, want the existing parent %q", *asked, root)
	}
	if err := RequireFreeSpace("", "a test step", root, 1<<20); err != nil {
		t.Errorf("1 MiB needed, 1 GiB free: %v", err)
	}
	// the margin counts
	fakeFree(t, 100<<20, nil)
	if err := RequireFreeSpace("", "a test step", root, 100<<20); err == nil {
		t.Error("what exactly fits without the margin must be refused")
	}
	// free space that can't be told doesn't stop the step
	fakeFree(t, 0, errors.New("no statfs"))
	if err := RequireFreeSpace("", "a test step", root, 1<<40); err != nil {
		t.Errorf("unknown free space: %v", err)
	}
}

func TestDirBytesSkipsTopLevelFolders(t *testing.T) {
	root := t.TempDir()
	for name, size := range map[string]int{"a.txt": 10, "sub/b.txt": 20, "backup/c.txt": 1000, "sub/backup/d.txt": 5} {
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, make([]byte, size), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if got := DirBytes(root, "backup"); got != 35 {
		t.Errorf("DirBytes = %d, want 35 (only the top-level backup is skipped)", got)
	}
}

// Images are checked where Docker keeps them; where that can't be looked at
// the check is skipped.
func TestRequireImageSpace(t *testing.T) {
	orig := dockerRootDir
	t.Cleanup(func() { dockerRootDir = orig })
	root := t.TempDir()
	dockerRootDir = func() string { return root }
	asked := fakeFree(t, 1<<30, nil)
	if err := RequireImageSpace("", "pulling", 5<<30); err == nil || !strings.Contains(err.Error(), root) {
		t.Errorf("want a refusal naming %s, got %v", root, err)
	}
	if *asked != root {
		t.Errorf("checked %q", *asked)
	}
	dockerRootDir = func() string { return "" }
	if err := RequireImageSpace("", "pulling", 5<<30); err != nil {
		t.Errorf("unreachable storage: %v", err)
	}
	// the real lookup: Docker's answer must be a folder this host has
	dockerRootDir = orig
	origExec := ExecCommand
	t.Cleanup(func() { ExecCommand = origExec })
	ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return []byte(root + "\n"), nil }
	if got := dockerRootDir(); got != root {
		t.Errorf("dockerRootDir = %q", got)
	}
}
