//go:build !windows

package core

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestClaimFolder: only a folder that isn't the current user's is handed
// over, by one busybox chown of that folder; a failure doesn't stop anything.
func TestClaimFolder(t *testing.T) {
	dir := t.TempDir()
	backup := filepath.Join(dir, "backup")
	if err := os.Mkdir(backup, 0755); err != nil {
		t.Fatal(err)
	}
	origExec, origOwned := ExecCommand, OwnedByCurrentUser
	t.Cleanup(func() { ExecCommand, OwnedByCurrentUser = origExec, origOwned })
	var calls []string
	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil, nil
	}

	ClaimFolder(backup) // the user's already
	if len(calls) != 0 {
		t.Errorf("claimed a folder that already is the user's: %q", calls)
	}

	OwnedByCurrentUser = func(string) (bool, error) { return false, nil }
	ClaimFolder(backup)
	want := ToSprintf("docker run --rm -v %s:/claim %s sh -c chown -Rh %d:%d /claim/'backup'", dir, ImageBusybox, os.Getuid(), os.Getgid())
	if len(calls) != 1 || calls[0] != want {
		t.Errorf("claimFolder ran %q; want [%q]", calls, want)
	}

	calls = nil
	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, "failed")
		return []byte("permission denied\n"), errors.New("exit status 1")
	}
	ClaimFolder(backup) // logged, not fatal
	ClaimFolder(filepath.Join(dir, "missing"))
	if len(calls) != 1 {
		t.Errorf("want one attempt (none for a missing folder), got %q", calls)
	}
}

// TestClaimFolderContents: a folder of the user's own that holds a file of
// another user is handed over whole; one without is left alone.
func TestClaimFolderContents(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "archive")
	if err := os.MkdirAll(filepath.Join(repo, "data", "00"), 0o755); err != nil {
		t.Fatal(err)
	}
	origExec, origOwned := ExecCommand, OwnedByCurrentUser
	t.Cleanup(func() { ExecCommand, OwnedByCurrentUser = origExec, origOwned })
	calls := 0
	ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		calls++
		if joined := strings.Join(args, " "); !strings.Contains(joined, "chown -Rh") || !strings.Contains(joined, "/claim/'archive'") {
			t.Errorf("ran %s", joined)
		}
		return nil, nil
	}
	ClaimFolderContents(repo)
	ClaimFolderContents(filepath.Join(dir, "missing"))
	if calls != 0 {
		t.Errorf("%d containers for a folder that is the user's", calls)
	}
	OwnedByCurrentUser = func(path string) (bool, error) { return filepath.Base(path) != "00", nil }
	ClaimFolderContents(repo)
	if calls != 1 {
		t.Errorf("%d containers for a folder with a foreign file, want 1", calls)
	}
}
