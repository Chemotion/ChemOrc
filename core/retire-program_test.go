//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"testing"
)

// Taking the execute permission off a link leaves what it points to alone.
func TestRemoveExecutePermissionLeavesALinksTargetAlone(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := RemoveExecutePermission(link); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm()&0o111 == 0 {
		t.Errorf("the target lost its execute permission: %v %v", info, err)
	}
}
