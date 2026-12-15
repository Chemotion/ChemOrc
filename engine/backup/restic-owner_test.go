package backup

import (
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// restic runs as root: what it writes into an instance's archive folder is
// handed to the user. Commands that only read, and a repository mounted
// read-only, claim nothing.
func TestResticRepositoryIsTheUsers(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	origExec, origOwned := core.ExecCommand, core.OwnedByCurrentUser
	t.Cleanup(func() { core.ExecCommand, core.OwnedByCurrentUser = origExec, origOwned })
	core.OwnedByCurrentUser = func(path string) (bool, error) { return filepath.Base(path) != "config", nil }
	claims := 0
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "chown -R") {
			claims++
		}
		return []byte("[]"), nil
	}
	for _, tc := range []struct {
		args []string
		want int
	}{{[]string{"backup", "/archive"}, 1}, {[]string{"forget", "abc", "--prune"}, 1}, {[]string{"snapshots"}, 0}, {[]string{"check"}, 0}} {
		claims = 0
		if _, err := RunResticCommand("inst1", tc.args, nil); err != nil {
			t.Fatal(err)
		}
		if claims != tc.want {
			t.Errorf("%v: claimed %d times, want %d", tc.args, claims, tc.want)
		}
	}
	claims = 0
	repo, err := InstanceResticRepo("inst1")
	if err != nil {
		t.Fatal(err)
	}
	repo.ReadOnly = true
	if _, err := repo.Run([]string{"backup", "/archive"}, nil); err != nil || claims != 0 {
		t.Errorf("read-only repository: claimed %d times, error %v", claims, err)
	}
}
