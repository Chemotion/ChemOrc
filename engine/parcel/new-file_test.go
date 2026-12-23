package parcel

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A file or a link that is already there is left as it is, and what a link
// points to is not written.
func TestWriteNewFileNeverReplacesOrFollows(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "request.yml")
	if err := writeNewFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeNewFile(path, []byte("two"), 0o644); !errors.Is(err, os.ErrExist) {
		t.Fatalf("a second write: %v, want ErrExist", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "one" {
		t.Errorf("the file was replaced: %q", got)
	}
	target := filepath.Join(dir, "elsewhere")
	link := filepath.Join(dir, "link.yml")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symbolic links here")
	}
	if err := writeNewFile(link, []byte("x"), 0o644); !errors.Is(err, os.ErrExist) {
		t.Fatalf("through a link: %v, want ErrExist", err)
	}
	if _, err := os.Lstat(target); err == nil {
		t.Error("the link's target was written")
	}
}
