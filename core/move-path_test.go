package core

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// onAnotherDisk makes every rename fail as one onto another disk does.
func onAnotherDisk(t *testing.T) {
	t.Helper()
	orig := RenamePath
	RenamePath = func(from, to string) error {
		return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { RenamePath = orig })
}

func TestMovePathSameDisk(t *testing.T) {
	dir := t.TempDir()
	src, dest := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	if err := os.WriteFile(src, []byte("set"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := MovePath(src, dest); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "set" || lstatOK(src) {
		t.Errorf("moved %q, source left: %v", got, lstatOK(src))
	}
}

// Onto another disk a file, a folder with its tree, and a link arrive whole
// and with their modes, and the originals are gone.
func TestMovePathAcrossDisks(t *testing.T) {
	onAnotherDisk(t)
	from, to := t.TempDir(), t.TempDir()
	file := filepath.Join(from, "set.sql.gz")
	if err := os.WriteFile(file, []byte("dump"), 0600); err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(from, "archive")
	if err := os.MkdirAll(filepath.Join(repo, "data", "00"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "data", "00", "pack"), []byte("chunk"), 0400); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "config"), []byte("cfg"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(from, "latest")
	if err := os.Symlink("set.sql.gz", link); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"set.sql.gz", "archive", "latest"} {
		if err := MovePath(filepath.Join(from, name), filepath.Join(to, name)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(to, "set.sql.gz")); string(got) != "dump" {
		t.Errorf("the file: %q", got)
	}
	if info, err := os.Stat(filepath.Join(to, "set.sql.gz")); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("the file's mode: %v %v", info, err)
	}
	if got, _ := os.ReadFile(filepath.Join(to, "archive", "data", "00", "pack")); string(got) != "chunk" {
		t.Errorf("the tree: %q", got)
	}
	if info, err := os.Stat(filepath.Join(to, "archive", "data", "00", "pack")); err != nil || info.Mode().Perm() != 0400 {
		t.Errorf("a read-only pack: %v %v", info, err)
	}
	if info, err := os.Stat(filepath.Join(to, "archive")); err != nil || info.Mode().Perm() != 0700 {
		t.Errorf("the folder's mode: %v %v", info, err)
	}
	if target, err := os.Readlink(filepath.Join(to, "latest")); err != nil || target != "set.sql.gz" {
		t.Errorf("the link: %q %v", target, err)
	}
	if entries, _ := os.ReadDir(from); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
	if entries, _ := os.ReadDir(to); len(entries) != 3 {
		t.Errorf("extra files at the destination: %v", entries)
	}
}

// A copy that fails leaves the original as it was and nothing at the
// destination; an existing destination is never overwritten.
func TestMovePathFailsCleanly(t *testing.T) {
	onAnotherDisk(t)
	from, to := t.TempDir(), t.TempDir()
	src := filepath.Join(from, "set.sql.gz")
	if err := os.WriteFile(src, []byte("dump"), 0600); err != nil {
		t.Fatal(err)
	}
	taken := filepath.Join(to, "set.sql.gz")
	if err := os.WriteFile(taken, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := MovePath(src, taken); err == nil {
		t.Error("an existing destination was accepted")
	}
	if got, _ := os.ReadFile(taken); string(got) != "other" {
		t.Errorf("the destination was overwritten: %q", got)
	}
	if err := MovePath(src, filepath.Join(to, "missing", "set.sql.gz")); err == nil {
		t.Error("a copy into a missing folder succeeded")
	}
	if got, _ := os.ReadFile(src); string(got) != "dump" {
		t.Errorf("the original after a failed copy: %q", got)
	}
	if entries, _ := os.ReadDir(to); len(entries) != 1 {
		t.Errorf("left at the destination: %v", entries)
	}
}

// lstatOK is os.Lstat succeeding.
func lstatOK(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// A copy that fails after it copied a read-only folder (a container made
// it 0500) leaves no half copy behind; and the copy goes under a name of
// its own, so a hidden folder of the same name is left alone.
func TestMovePathCleansUpAReadOnlyCopy(t *testing.T) {
	onAnotherDisk(t)
	from, to := t.TempDir(), t.TempDir()
	src := filepath.Join(from, "archive")
	if err := os.MkdirAll(filepath.Join(src, "a-data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a-data", "pack"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(src, "a-data"), 0o500); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "b-unreadable"), []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(src, "a-data"), 0o700) })
	other := filepath.Join(to, MovingPathPrefix+"archive")
	if err := os.MkdirAll(other, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := MovePath(src, filepath.Join(to, "archive")); err == nil {
		t.Skip("the unreadable file was read (running as root)")
	}
	entries, _ := os.ReadDir(to)
	if len(entries) != 1 || entries[0].Name() != filepath.Base(other) {
		t.Errorf("left at the destination: %v", entries)
	}
}
