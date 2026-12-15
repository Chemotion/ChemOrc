package core

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The old file is never touched: a second name of it keeps the old content,
// and when the new one can't be written the old one is still there.
func TestWriteFileAtomicNeverTouchesTheOldFile(t *testing.T) {
	dir := t.TempDir()
	path, second := filepath.Join(dir, "c.yml"), filepath.Join(dir, "second.yml")
	if err := WriteFileAtomic(path, []byte("old"), PrivateFileMode); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(path, second); err != nil {
		t.Skip(err)
	}
	if err := WriteFileAtomic(path, []byte("new"), PrivateFileMode); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("new content %q", got)
	}
	if got, _ := os.ReadFile(second); string(got) != "old" {
		t.Errorf("the old file was written to: %q", got)
	}
	if info, _ := os.Stat(path); runtime.GOOS != "windows" && info.Mode().Perm() != PrivateFileMode {
		t.Errorf("mode %v", info.Mode())
	}

	// something in the way of the partial file that can't be removed
	if err := os.MkdirAll(filepath.Join(path+PartialSuffix, "x"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(path, []byte("newer"), PrivateFileMode); err == nil {
		t.Error("no error")
	}
	if got, _ := os.ReadFile(path); string(got) != "new" {
		t.Errorf("after a failed write: %q", got)
	}
}

// A configuration kept elsewhere and linked into the folder stays there.
func TestWriteFileAtomicKeepsALink(t *testing.T) {
	dir := t.TempDir()
	real, link := filepath.Join(dir, "real.yml"), filepath.Join(dir, "link.yml")
	if err := os.WriteFile(real, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	if err := WriteFileAtomic(link, []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced by a file")
	}
	if got, _ := os.ReadFile(real); string(got) != "new" {
		t.Errorf("the linked file has %q", got)
	}
}

// WriteConfig and the state file replace their files whole.
func TestConfigAndStateAreReplacedWhole(t *testing.T) {
	dir := t.TempDir()
	orig, origDir := Conf, WorkDir
	defer func() { Conf, WorkDir = orig, origDir }()
	Conf = NewSafeViper()
	file := filepath.Join(dir, DefaultConfigFilepath)
	Conf.SetConfigFile(file)
	Conf.Set("a.b", "old")
	if err := Conf.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(dir, "second.yml")
	if err := os.Link(file, second); err != nil {
		t.Skip(err)
	}
	before, _ := os.ReadFile(second)
	Conf.Set("a.b", "new")
	if err := Conf.WriteConfig(); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(second); string(got) != string(before) || string(before) != "a:\n  b: old\n" {
		t.Errorf("the old configuration was written to: %q, before %q", got, before)
	}
	if got, _ := os.ReadFile(file); string(got) != "a:\n  b: new\n" {
		t.Errorf("configuration %q", got)
	}
}
