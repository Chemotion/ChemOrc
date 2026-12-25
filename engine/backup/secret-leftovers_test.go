package backup

import (
	"os"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// A killed run can't take its secret files away: the next use of restic
// does, but leaves those a running command may still need, and other files.
func TestSecretLeftoversAreRemoved(t *testing.T) {
	resticTestSetup(t)
	old := time.Now().Add(-core.SecretScratchAge - time.Hour)
	files := map[string]struct {
		at   time.Time
		gone bool
	}{
		".restic-password-1": {old, true},
		".archive-env-1":     {old, true},
		".archive-key-1":     {old, true},
		".backup-key-1":      {old, true},
		".restic-password-2": {time.Now(), false},
		".archive-env-2":     {time.Now(), false},
		".archive-compose-1": {old, false},
		"chem_orc.old":       {old, false},
	}
	for name, f := range files {
		path := core.WorkPath(name)
		if err := os.WriteFile(path, []byte("secret"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, f.at, f.at); err != nil {
			t.Fatal(err)
		}
	}
	folder := core.WorkPath(".archive-key-folder")
	if err := os.Mkdir(folder, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(folder, old, old); err != nil {
		t.Fatal(err)
	}
	path, remove, err := resticPasswordFile(core.WorkDir, "pw")
	if err != nil {
		t.Fatal(err)
	}
	remove()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("its own file stays: %v", err)
	}
	for name, f := range files {
		if _, err := os.Stat(core.WorkPath(name)); os.IsNotExist(err) != f.gone {
			t.Errorf("%s: gone should be %v (%v)", name, f.gone, err)
		}
	}
	if _, err := os.Stat(folder); err != nil {
		t.Errorf("a folder was removed: %v", err)
	}
}

// The folder with keys or a decrypted copy that a killed run left goes with
// the next run; one that may still be in use, and other folders, stay.
func TestOldScratchFoldersAreRemoved(t *testing.T) {
	resticTestSetup(t)
	old := time.Now().Add(-core.SecretScratchAge - time.Hour)
	folders := map[string]bool{core.RestoreFolderScratchPrefix + "1": true, core.RestoreFolderScratchPrefix + "2": false, "other": false}
	for name := range folders {
		path := core.WorkPath(name)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if name == core.RestoreFolderScratchPrefix+"2" {
			continue
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	removeOldScratchFolders(core.WorkDir, core.RestoreFolderScratchPrefix)
	for name, gone := range folders {
		if core.ExistingDir(core.WorkPath(name)) == gone {
			t.Errorf("%s: gone should be %v", name, gone)
		}
	}
}
