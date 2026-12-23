package engine

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/rs/zerolog"
)

// resetTestSetup registers a shut-down instance "rst" and stubs docker:
// volumeRm and composeUp say whether those steps succeed. It returns the
// compose/virtualizer calls in order.
func resetTestSetup(t *testing.T, volumeRm, composeUp bool) *[]string {
	t.Helper()
	coretest.CoreTestFixture(t)
	origZBoth, origExecDir, origCallDir := core.ZBoth, core.ExecCommandDir, core.CallVirtualizerDir
	t.Cleanup(func() {
		core.ZBoth, core.ExecCommandDir, core.CallVirtualizerDir = origZBoth, origExecDir, origCallDir
	})
	core.ZBoth = zerolog.New(io.Discard)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "rst", "name"), "rst-1a2b3c")
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "rst-1a2b3c")); err != nil {
		t.Fatal(err)
	}
	calls := &[]string{}
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		*calls = append(*calls, joined)
		switch {
		case args[0] == "ps":
			return []byte("eln\tExited (0) 1 hour ago rst-1a2b3c-eln-1\n"), nil
		case joined == "compose volumes --quiet":
			return []byte("rst-1a2b3c_chemotion_app\nrst-1a2b3c_chemotion_db\n"), nil
		case strings.HasPrefix(joined, "volume rm"):
			if !volumeRm {
				return []byte("Error response from daemon: volume is in use"), coretest.ErrStubFailed
			}
			return []byte("rst-1a2b3c_chemotion_app\n"), nil
		}
		return nil, nil
	}
	core.CallVirtualizerDir = func(_ string, args []string) error {
		joined := strings.Join(args, " ")
		*calls = append(*calls, joined)
		if joined == "compose up --no-start" && !composeUp {
			return coretest.ErrStubFailed
		}
		return nil
	}
	return calls
}

func lastCall(calls []string) string {
	if len(calls) == 0 {
		return ""
	}
	return calls[len(calls)-1]
}

// Re-creating the containers after the app volume is gone must not end the
// command with a panic (logFatal); it is a returned error that says the
// volume was removed and how the instance gets it back.
func TestResetInstanceComposeUpFailureIsAClearError(t *testing.T) {
	resetTestSetup(t, true, false)
	var err error
	if didFatal(func() { err = ResetInstance("rst") }) {
		t.Fatal("ResetInstance panicked instead of returning an error")
	}
	if err == nil {
		t.Fatal("ResetInstance succeeded although the containers were not re-created")
	}
	if !strings.Contains(err.Error(), "rst-1a2b3c_chemotion_app") || !strings.Contains(err.Error(), "removed") {
		t.Errorf("error %q doesn't say the app volume was removed", err)
	}
}

// A failed volume removal comes after compose down: the containers are
// re-created, so the instance is left as it was (shut down, volume intact),
// not without containers.
func TestResetInstanceVolumeRemovalFailureRecreatesContainers(t *testing.T) {
	calls := resetTestSetup(t, false, true)
	err := ResetInstance("rst")
	if err == nil || !strings.Contains(err.Error(), "volume") {
		t.Fatalf("error = %v, want the failed volume removal", err)
	}
	if lastCall(*calls) != "compose up --no-start" {
		t.Errorf("calls %q: the containers were not re-created after the failed removal", *calls)
	}
}

func TestResetInstanceSucceeds(t *testing.T) {
	calls := resetTestSetup(t, true, true)
	if err := ResetInstance("rst"); err != nil {
		t.Fatal(err)
	}
	want := []string{"compose down --timeout " + core.StopTimeoutSeconds, "volume rm rst-1a2b3c_chemotion_app", "compose up --no-start"}
	got := *calls
	if len(got) < len(want) || strings.Join(got[len(got)-len(want):], "|") != strings.Join(want, "|") {
		t.Errorf("calls = %q, want them to end with %q", got, want)
	}
}

// The app volume is gone once its removal succeeded, so the record of local
// patches in it goes too, even when re-creating the containers fails.
func TestResetInstanceClearsLocalPatchesWhenComposeUpFails(t *testing.T) {
	resetTestSetup(t, true, false)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	key := core.JoinKey(core.InstancesWord, "rst", core.LocalPatchesKey)
	core.Conf.Set(key, []any{map[string]any{"sha": "abc", "subject": "s", "source": "x", "added": "now"}})
	if err := ResetInstance("rst"); err == nil {
		t.Fatal("ResetInstance succeeded although the containers were not re-created")
	}
	if left := patch.LocalPatches("rst"); len(left) != 0 {
		t.Errorf("local patches %v survived the removal of the app volume", left)
	}
}
