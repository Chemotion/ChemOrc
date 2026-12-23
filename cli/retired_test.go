package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// retire marks testinst retired, replaced by "main".
func retire(t *testing.T) {
	t.Helper()
	core.SetRetired("testinst", &core.Retired{Since: "2026-12-07", ReplacedBy: "main"})
}

// `on` refuses a retired instance in quiet mode, with the reason, unless
// --force-retired; interactively it asks (default no).
func TestOnRefusesRetired(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	retire(t)
	started := stubStartInstance(t)
	_ = started
	rootCmd.SetArgs([]string{"--quiet", "on"})
	err := rootCmd.Execute()
	resetCommandFlagsRecursively(rootCmd)
	if err == nil || !strings.Contains(err.Error(), "retired") || !strings.Contains(err.Error(), "--force-retired") {
		t.Errorf("quiet on: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	asked := 0
	prompter = stubPrompter{confirmFn: func() bool { asked++; return false }}
	rootCmd.SetArgs([]string{"on"})
	_ = rootCmd.Execute()
	resetCommandFlagsRecursively(rootCmd)
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
	if err := retiredRefusal(onRootCmd, "otherinst"); err != nil {
		t.Errorf("an instance that isn't retired: %v", err)
	}
}

// Cleanup suggests removing the retired instances, all selected, and
// removes those chosen; quiet mode only lists them.
func TestCleanupSuggestsRetired(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	retire(t)
	var removed []string
	orig := removeRetired
	t.Cleanup(func() { removeRetired = orig })
	removeRetired = func(givenName string, force, withBackups bool) (string, error) {
		if withBackups {
			t.Error("cleanup deleted the backups")
		}
		removed = append(removed, givenName)
		return "", nil
	}
	if len(engine.ListRetiredCandidates()) != 1 {
		t.Fatalf("candidates: %+v", engine.ListRetiredCandidates())
	}
	prompter = stubPrompter{}
	if count, err := cleanupRetired(); err != nil || count != 1 {
		t.Fatalf("removed %d: %v", count, err)
	}
	if strings.Join(removed, ",") != "testinst" {
		t.Errorf("removed %v", removed)
	}
}
