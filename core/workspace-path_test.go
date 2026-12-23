package core

import (
	"os"
	"path/filepath"
	"testing"
)

// The explorers' check: by name, and through links on the way.
func TestWorkspacePathAllowed(t *testing.T) {
	coreTestFixture(t)
	t.Chdir(WorkDir) // the paths below are relative to the work folder
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(InstancesWord, "a", "shared"), 0o755))
	must(os.MkdirAll("keys", 0o700))
	must(os.WriteFile(filepath.Join("keys", "README.txt"), []byte("k"), 0o600))
	outside := t.TempDir()
	must(os.WriteFile(filepath.Join(outside, "x.txt"), []byte("x"), 0o600))
	linked := os.Symlink(outside, filepath.Join(InstancesWord, "a", "out")) == nil &&
		os.Symlink(filepath.Join("..", "..", "keys"), filepath.Join(InstancesWord, "a", "keys")) == nil

	for rel, want := range map[string]bool{
		"chem_orc.yml":                    true,
		"chem_orc.log":                    true,
		"logs/chem_orc.log":               true,
		"logs/chem_orc.log.1.gz":          false,
		"logs/.chem_orc.log.lock":         false,
		"logs/other.txt":                  false,
		"secret.txt":                      false,
		"../etc/passwd":                   false,
		"instances/a/shared/x.yml":        true,
		"instances/a/shared/new-file.txt": true,
		"instances/a/backup/x.age-key":    false,
		"keys/README.txt":                 false,
	} {
		if got := workspaceAllowed(rel, DefaultConfigFilepath); got != want {
			t.Errorf("%s: %v, want %v", rel, got, want)
		}
	}
	if !linked {
		t.Skip("no symlinks here")
	}
	for _, rel := range []string{"instances/a/out/x.txt", "instances/a/out/new.txt", "instances/a/keys/README.txt", "instances/a/keys/new.txt", "instances/a/out"} {
		if workspaceAllowed(rel, DefaultConfigFilepath) {
			t.Errorf("%s leads out through a link and was allowed", rel)
		}
	}
}

// A folder that is a link back to the work folder gives no way to the files
// at its top: not to create one, not to reach the configuration, not to
// slip past a folder of the top.
func TestWorkspaceResolveThroughLinkToWorkFolder(t *testing.T) {
	coreTestFixture(t)
	t.Chdir(WorkDir)
	if err := os.MkdirAll(filepath.Join(InstancesWord, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(DefaultConfigFilepath, []byte("a: b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if os.Symlink(filepath.Join("..", ".."), filepath.Join(InstancesWord, "a", "link")) != nil {
		t.Skip("no symlinks here")
	}
	if workspaceAllowed("instances/a/link/evil.txt", DefaultConfigFilepath) {
		t.Error("a new file at the top of the work folder was allowed through a link")
	}
	if got, ok := WorkspaceResolve("instances/a/link/chem_orc.yml", DefaultConfigFilepath); !ok || got != DefaultConfigFilepath {
		t.Errorf("the configuration through a link resolves to %q, %v; want %q so it is treated as the configuration", got, ok, DefaultConfigFilepath)
	}
	if got, ok := WorkspaceResolve("instances/a/new.txt", DefaultConfigFilepath); !ok || got != "instances/a/new.txt" {
		t.Errorf("a plain new file: %q, %v", got, ok)
	}
}

// workspaceAllowed is whether WorkspaceResolve accepts rel.
func workspaceAllowed(rel string, topLevel ...string) bool {
	_, ok := WorkspaceResolve(rel, topLevel...)
	return ok
}

// The files the logger appends to are read, never saved over: the log folder's
// plain files and the top-level logs of an older layout; nothing else.
func TestIsWorkspaceActiveLog(t *testing.T) {
	for rel, want := range map[string]bool{
		LogFolder + "/" + LogFilename:                  true,
		LogFolder + "/" + LogWarnFilename:              true,
		LogFolder + "/" + LogFilename + ".1":           true,
		"chem_orc.log":                                 true,
		"old.log":                                      true,
		LogFolder + "/" + LogFilename + LogGzipSuffix:  false,
		"chem_orc.yml":                                 false,
		"instances/x/notes.log":                        false,
		"instances/x/" + LogFolder + "/" + LogFilename: false,
	} {
		if got := IsWorkspaceActiveLog(rel); got != want {
			t.Errorf("IsWorkspaceActiveLog(%q) = %v, want %v", rel, got, want)
		}
	}
}
