//go:build !windows

package core

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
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
	want := ToSprintf("docker run --rm -v %s:/claim %s sh -c chown -Rh %d:%d /claim", backup, ImageBusybox, os.Getuid(), os.Getgid())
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
		if joined := strings.Join(args, " "); !strings.Contains(joined, "chown -Rh") || !strings.Contains(joined, repo+":/claim") {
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

// A link to a folder is never handed over: the chown runs as root and would
// follow it out of the work folder. A folder is made enterable and writable
// by its new owner when it is claimed to be deleted.
func TestClaimFolderTreeNotThroughALink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "real")
	link := filepath.Join(dir, "link")
	if err := os.Mkdir(real, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	origExec, origOwned := ExecCommand, OwnedByCurrentUser
	t.Cleanup(func() { ExecCommand, OwnedByCurrentUser = origExec, origOwned })
	OwnedByCurrentUser = func(string) (bool, error) { return false, nil }
	var calls []string
	ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		return nil, nil
	}
	if err := ClaimFolderTree(link); err != nil || len(calls) != 0 {
		t.Errorf("ClaimFolderTree of a link: %v, %q", err, calls)
	}
	if err := ClaimFolderErr(link); err != nil || len(calls) != 0 {
		t.Errorf("ClaimFolderErr of a link: %v, %q", err, calls)
	}
	ClaimFolderContents(link)
	if len(calls) != 0 {
		t.Errorf("ClaimFolderContents of a link: %q", calls)
	}
	if err := ClaimFolderTree(real); err != nil || len(calls) != 1 || !strings.Contains(calls[0], "chmod u+rwx") {
		t.Errorf("ClaimFolderTree of a folder: %v, %q", err, calls)
	}
}

// TestClaimFilesErr: only regular files of another user are handed over, as
// arguments and some at a time; never through a link to the folder.
func TestClaimFilesErr(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "backup")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"it's mine", "gone", "link", "sub"}
	for i := range claimFilesAtOnce {
		names = append(names, ToSprintf("backup-%d.sql.gz", i))
	}
	for _, name := range append([]string{"it's mine", "other"}, names[4:]...) {
		if err := os.WriteFile(filepath.Join(folder, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(os.Symlink("other", filepath.Join(folder, "link")), os.Mkdir(filepath.Join(folder, "sub"), 0o755), os.Symlink(folder, filepath.Join(dir, "to-it"))); err != nil {
		t.Fatal(err)
	}
	origExec, origOwned := ExecCommand, OwnedByCurrentUser
	t.Cleanup(func() { ExecCommand, OwnedByCurrentUser = origExec, origOwned })
	OwnedByCurrentUser = func(string) (bool, error) { return false, nil }
	var given []string
	calls := 0
	ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		calls++
		at := slices.Index(args, "-c")
		if !slices.Contains(args, folder+":/claim") || at < 0 || strings.Contains(args[at+1], "mine") {
			t.Fatalf("ran %.300q", args)
		}
		given = append(given, args[at+3:]...)
		return nil, nil
	}
	if claimed, err := ClaimFilesErr(filepath.Join(dir, "to-it"), names); err != nil || len(claimed) > 0 || calls > 0 {
		t.Errorf("through a link: %d files, %d containers, %v", len(claimed), calls, err)
	}
	claimed, err := ClaimFilesErr(folder, names)
	want := append([]string{"it's mine"}, names[4:]...)
	if err != nil || calls != 2 || !slices.Equal(claimed, want) || !slices.Equal(given, want) {
		t.Errorf("%d containers, %d files claimed, %d given, want %d; %v", calls, len(claimed), len(given), len(want), err)
	}
}
