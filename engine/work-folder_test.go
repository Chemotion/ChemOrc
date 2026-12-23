package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// TestNoInstanceInAFolderComposeCannotRead: Docker Compose fails in a folder
// whose path has a "%" that starts no code; the creation says so at once.
func TestNoInstanceInAFolderComposeCannotRead(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	orig := core.WorkDir
	t.Cleanup(func() { core.WorkDir = orig })
	core.WorkDir = "." // as in a run
	details := map[string]string{"givenName": "beta", "name": "beta-d4e5f6"}
	for name, refused := range map[string]bool{"odd (100%) x": true, "a%20b": false, "plain #1": false} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		err := checkNewNames(details)
		if got := err != nil && strings.Contains(err.Error(), "Docker Compose can't work in a folder"); got != refused {
			t.Errorf("in %q: %v, want refused: %v", dir, err, refused)
		}
	}
}
