//go:build !windows

package engine

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func TestOpenRegularNoFollow(t *testing.T) {
	dir := t.TempDir()
	reg := filepath.Join(dir, "reg")
	if err := os.WriteFile(reg, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, info, err := openRegularNoFollow(reg)
	if err != nil || info.Size() != 1 {
		t.Fatalf("a regular file: %v", err)
	}
	_ = f.Close()

	link := filepath.Join(dir, "link")
	if err := os.Symlink(reg, link); err != nil {
		t.Fatal(err)
	}
	if f, _, err := openRegularNoFollow(link); err == nil {
		_ = f.Close()
		t.Error("a link was opened")
	}

	fifo := filepath.Join(dir, "fifo")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	if f, _, err := openRegularNoFollow(fifo); err == nil {
		_ = f.Close()
		t.Error("a pipe was opened")
	}
}
