package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestJoinPath(t *testing.T) {
	sep := string(os.PathSeparator)
	root := sep
	if filepath.VolumeName(os.TempDir()) != "" {
		root = filepath.VolumeName(os.TempDir()) + sep
	}
	for _, tc := range []struct {
		name  string
		base  string
		parts []string
		want  string
	}{
		{"the current folder is kept", ".", []string{"a"}, "." + sep + "a"},
		{"several parts", "a", []string{"b", "c"}, "a" + sep + "b" + sep + "c"},
		{"no parts", "a", nil, "a"},
		{"a root gets no second separator", root, []string{"a", "b"}, root + "a" + sep + "b"},
		{"a base with a trailing separator", "dir" + sep, []string{"a"}, "dir" + sep + "a"},
		{"an empty base is not the root", "", []string{"a", "b"}, "a" + sep + "b"},
		{"slashes in a part are the platform's separator", "base", []string{"x/y"}, "base" + sep + "x" + sep + "y"},
		{"no cleaning", "a", []string{"..", "b"}, "a" + sep + ".." + sep + "b"},
	} {
		if got := JoinPath(tc.base, tc.parts...); got != tc.want {
			t.Errorf("%s: JoinPath(%q, %q) = %q, want %q", tc.name, tc.base, tc.parts, got, tc.want)
		}
	}
}

func TestWorkPathUsesWorkDir(t *testing.T) {
	orig := WorkDir
	t.Cleanup(func() { WorkDir = orig })
	WorkDir = "work"
	if got, want := WorkPath("instances", "a"), JoinPath("work", "instances", "a"); got != want {
		t.Errorf("WorkPath = %q, want %q", got, want)
	}
}

func TestPathExistsAndFileExists(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path         string
		path_, file_ bool
	}{
		{file, true, true},
		{dir, true, false},
		{filepath.Join(dir, "none"), false, false},
	} {
		if got, err := PathExists(tc.path); err != nil || got != tc.path_ {
			t.Errorf("PathExists(%s) = %v, %v", tc.path, got, err)
		}
		if got, err := FileExists(tc.path); err != nil || got != tc.file_ {
			t.Errorf("FileExists(%s) = %v, %v", tc.path, got, err)
		}
	}
}
