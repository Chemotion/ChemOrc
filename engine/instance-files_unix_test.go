//go:build !windows

package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fileTestRun runs the helper script of a recorded docker argv on the host,
// with /src and /dest mapped to the two folders: the script and its
// parameters are exactly what the helper container would get.
func fileTestRun(t *testing.T, argv []string, src, dest string) {
	t.Helper()
	n := len(argv)
	if argv[n-3] != "sh" {
		t.Fatalf("argv does not end in sh <dest> <src>: %v", argv)
	}
	script := argv[n-4]
	if strings.Contains(script, "/dest/") || strings.Contains(script, "/src/") {
		t.Fatalf("the script has paths formatted into it: %s", script)
	}
	mapPath := func(p string) string {
		if rest, ok := strings.CutPrefix(p, "/dest"); ok {
			return dest + rest
		}
		return src + strings.TrimPrefix(p, "/src")
	}
	cmd := exec.Command("sh", "-c", script, "sh", mapPath(argv[n-2]), mapPath(argv[n-1]))
	cmd.Dir = t.TempDir()
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("script failed: %v: %s", err, out)
	}
}

var fileTestNames = []string{
	"plain.txt",
	"with space.txt",
	`quo"te.txt`,
	"single'quote.txt",
	"dollar$(touch PWNED).txt",
	"back`touch PWNED`tick.txt",
	"-leading.txt",
	"$HOME.txt",
}

func TestCopyIntoInstance_AwkwardNamesCopyAsText(t *testing.T) {
	for _, name := range fileTestNames {
		t.Run(name, func(t *testing.T) {
			fileTestFixture(t, "inst1", "inst1-123")
			calls := fileTestStubCallVirtualizer(t, true)
			hostDir, instDir := t.TempDir(), t.TempDir()
			if err := os.WriteFile(filepath.Join(hostDir, name), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := CopyIntoInstance("inst1", filepath.Join(hostDir, name), "shared/"+name); err != nil {
				t.Fatal(err)
			}
			fileTestRun(t, (*calls)[0], hostDir, instDir)
			if _, err := os.Stat(filepath.Join(instDir, "shared", name)); err != nil {
				t.Errorf("file not copied under its own name: %v", err)
			}
			if _, err := os.Stat(filepath.Join(instDir, "PWNED")); err == nil {
				t.Error("a command in the name ran")
			}
		})
	}
}

func TestCopyOutInstance_AwkwardNamesCopyAsText(t *testing.T) {
	for _, name := range fileTestNames {
		t.Run(name, func(t *testing.T) {
			fileTestFixture(t, "inst1", "inst1-123")
			calls := fileTestStubCallVirtualizer(t, true)
			hostDir, instDir := t.TempDir(), t.TempDir()
			if err := os.MkdirAll(filepath.Join(instDir, "shared"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(instDir, "shared", name), []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := CopyOutInstance("inst1", "shared/"+name, filepath.Join(hostDir, name)); err != nil {
				t.Fatal(err)
			}
			fileTestRun(t, (*calls)[0], instDir, hostDir)
			if _, err := os.Stat(filepath.Join(hostDir, name)); err != nil {
				t.Errorf("file not copied under its own name: %v", err)
			}
			if _, err := os.Stat(filepath.Join(hostDir, "PWNED")); err == nil {
				t.Error("a command in the name ran")
			}
		})
	}
}
