//go:build !windows

package core

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A file named by the user is read only when it is a regular file of a sane
// size: a named pipe is refused at once, not waited on.
func TestReadGivenFile(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "ok")
	if err := os.WriteFile(ok, []byte("content"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadGivenFile(ok); err != nil || string(got) != "content" {
		t.Errorf("a regular file: %q, %v", got, err)
	}
	if _, err := ReadGivenFile(filepath.Join(dir, "none")); !os.IsNotExist(err) {
		t.Errorf("a missing file: %v, want a not-exist error", err)
	}
	big := filepath.Join(dir, "big")
	if err := os.WriteFile(big, make([]byte, GivenFileMaxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadGivenFile(big); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a huge file: %v", err)
	}
	pipe := filepath.Join(dir, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip("can't make a named pipe here:", err)
	}
	done := make(chan error, 1)
	go func() { _, err := ReadGivenFile(pipe); done <- err }()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Errorf("a named pipe: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("reading a named pipe blocks")
	}
}
