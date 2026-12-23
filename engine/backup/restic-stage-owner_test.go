package backup

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// stageOwnerFixture runs ArchiveToSnapshotSet with everything in the staging
// folder reported as another user's, the busybox scripts run by the host's
// sh, and records them; claimFails makes the hand-over fail.
func stageOwnerFixture(t *testing.T, claimFails bool) (claims [][]string, execCalls *[]string, err error) {
	t.Helper()
	if _, errTar := exec.LookPath("tar"); errTar != nil {
		t.Skip("needs tar")
	}
	f, _ := resticRestoreSetup(t)
	t.Cleanup(f.install())
	origOwned, origCall := core.OwnedByCurrentUser, core.CallVirtualizer
	t.Cleanup(func() { core.OwnedByCurrentUser, core.CallVirtualizer = origOwned, origCall })
	core.OwnedByCurrentUser = func(path string) (bool, error) {
		return !strings.Contains(path, ".restic-stage"), nil
	}
	core.CallVirtualizer = func(args []string) error {
		mounts := map[string]string{}
		for i, a := range args {
			if a == "-v" {
				parts := strings.Split(args[i+1], ":")
				mounts[parts[1]] = parts[0]
			}
		}
		if i := slices.Index(args, "-c"); i > 0 {
			if strings.Contains(args[i+1], "chown") {
				claims = append(claims, args[i+1:])
				if claimFails {
					return errors.New("chown refused")
				}
			}
			script := strings.ReplaceAll(strings.ReplaceAll(args[i+1], "/stage", mounts["/stage"]), "/out/", mounts["/out"]+"/")
			out, errRun := exec.Command("sh", append([]string{"-c", script}, args[i+2:]...)...).CombinedOutput()
			if errRun != nil {
				t.Logf("%s", out)
			}
			return errRun
		}
		if slices.Contains(args, "rm") {
			return os.RemoveAll(filepath.Join(mounts["/w"], strings.TrimPrefix(args[len(args)-1], "/w/")))
		}
		return nil
	}
	_, err = ArchiveToSnapshotSet("inst1", resticTestSnapID[:12])
	return claims, &f.calls, err
}

// An archive restored by root is handed to the current user only where the
// host reads it: the staging folders on the way and the files copied into
// the set, and the instance folder's own entry (it may be private to its
// old owner, and the host looks for its compose file). The data and what is in
// the instance folder are packed as root and keep the owners they were
// archived with, so nothing in them is handed over.
func TestArchiveToSetClaimsOnlyWhatTheHostReads(t *testing.T) {
	claims, execCalls, err := stageOwnerFixture(t, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range *execCalls {
		if strings.Contains(c, "chown -R") {
			t.Errorf("the whole staging folder was handed over: %s", c)
		}
	}
	if len(claims) != 1 {
		t.Fatalf("hand-overs: %q", claims)
	}
	named := strings.Join(claims[0], " ")
	if strings.Contains(named, "-R") {
		t.Errorf("recursive hand-over: %s", named)
	}
	dump := strings.TrimPrefix(core.ResticArchiveDBDump, "/")
	if !slices.Contains(claims[0], dump) {
		t.Errorf("the dump is not handed over: %s", named)
	}
	for _, kept := range []string{core.ResticArchiveData, core.ResticArchiveInstance} {
		rel := strings.TrimPrefix(kept, "/")
		for _, a := range claims[0] {
			if (a == rel && kept != core.ResticArchiveInstance) || strings.HasPrefix(a, rel+"/") {
				t.Errorf("%s was handed over: %s", rel, named)
			}
		}
	}
}

// When the hand-over fails the set is not made, and says why.
func TestArchiveToSetStopsWhenTheHandOverFails(t *testing.T) {
	_, _, err := stageOwnerFixture(t, true)
	if err == nil || !strings.Contains(err.Error(), "chown refused") {
		t.Fatalf("err = %v", err)
	}
	if list, _ := RestorableSnapshots("inst1"); len(list) != 0 {
		t.Errorf("a set was made: %+v", list)
	}
}

// The instance folder of an archive that is private to its old owner is
// handed over, so its compose file can be found.
func TestArchiveToSetClaimsTheInstanceFolderEntry(t *testing.T) {
	claims, _, err := stageOwnerFixture(t, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(claims) != 1 || !slices.Contains(claims[0], strings.TrimPrefix(core.ResticArchiveInstance, "/")) {
		t.Errorf("hand-overs: %q", claims)
	}
}

// A backup folder that was there already with a wide mode is made private.
func TestEnsurePrivateFolder(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "backup")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ensurePrivateFolder(dir); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != core.PrivateFolderMode {
		t.Errorf("mode %v %v", info, err)
	}
}
