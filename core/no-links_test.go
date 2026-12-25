//go:build unix

package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRefuseLinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "real", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"away": outside, "real/file": filepath.Join(outside, "f")} {
		if err := os.Symlink(to, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	for rel, refused := range map[string]bool{
		"real/sub/new": false, "not/there/yet": false, "away/x": true, "away": true, "real/file": true, "real/../away/x": true,
	} {
		if err := RefuseLinks(root, rel); (err != nil) != refused {
			t.Errorf("%s: %v, want refused %v", rel, err, refused)
		}
	}
}
