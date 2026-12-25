//go:build unix

package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// The ELN container may write to the folder: a link it made there is not
// followed out of it.
func TestWritePulledInFollowsNoLink(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	outside := t.TempDir()
	victim := filepath.Join(outside, "database.yml")
	if err := os.WriteFile(victim, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := core.WorkPath(core.InstancesWord, "alpha-123", core.PullinFolder)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.RemoveAll(filepath.Join(folder, "config"))
	if err := os.Symlink(outside, filepath.Join(folder, "config")); err != nil {
		t.Fatal(err)
	}
	if err := writePulledIn("alpha", "config/database.yml", "theirs"); err == nil {
		t.Error("written through a linked folder")
	}
	if got, _ := os.ReadFile(victim); string(got) != "mine" {
		t.Errorf("the file outside is %q", got)
	}
}
