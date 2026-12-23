package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// `patch revert` without a SHA offers the patches still in effect (not those
// already reverted) and reverts the chosen one; quiet mode names the way to
// give the SHA instead of guessing.
func TestPatchRevertPicksFromThePatchesInEffect(t *testing.T) {
	defer testSetup(t)()
	testRunningState = true
	calls := patchCLIStub(t, "db\neln\nworker\n", map[string]string{
		"list":   cliPatchListTwo,
		"revert": "[patch] reverted 5e6f7a8\n",
	}, nil)

	var offered []string
	prompter = stubPrompter{selectFn: func(options []string) string {
		offered = options
		return options[0]
	}}
	if _, err := runEncCLI(t, "instance", "settings", "patch", "revert", "--restart=false"); err != nil {
		t.Fatal(err)
	}
	if len(offered) != 1 || !strings.HasPrefix(offered[0], "5e6f7a8") {
		t.Errorf("offered %q, want only the patch in effect (5e6f7a8)", offered)
	}
	ran := false
	for _, c := range *calls {
		ran = ran || strings.Contains(c, "chemotion patch revert 5e6f7a8")
	}
	if !ran {
		t.Errorf("the chosen patch was not reverted: %v", *calls)
	}

	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	defer core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	if _, err := runEncCLI(t, "--quiet", "instance", "settings", "patch", "revert"); err == nil || !strings.Contains(err.Error(), "SHA") {
		t.Errorf("quiet mode without a SHA: %v", err)
	}
}

// `system maintain files view` without a path offers the readable files of
// the work folder (the log, chem_orc.yml, files under instances/), and shows
// the one chosen; quiet mode needs the path.
func TestWorkspaceViewPicksAFile(t *testing.T) {
	defer testSetup(t)()
	if err := os.MkdirAll(core.LogFolder, core.LogFolderMode); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.LogDisplayName, []byte("a log line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("notes.txt", []byte("not offered"), 0o600); err != nil {
		t.Fatal(err)
	}
	var offered []string
	prompter = stubPrompter{selectFn: func(options []string) string {
		offered = options
		for _, o := range options {
			if o == core.LogDisplayName {
				return o
			}
		}
		return options[0]
	}}
	out, err := runEncCLI(t, "system", "maintain", "files", "view")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range offered {
		if o == "notes.txt" {
			t.Errorf("a file outside the allowed ones was offered: %v", offered)
		}
	}
	if !strings.Contains(out, "a log line") {
		t.Errorf("the chosen file was not shown:\n%s", out)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	defer core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	if _, err := runEncCLI(t, "--quiet", "system", "maintain", "files", "view"); err == nil || !strings.Contains(err.Error(), "required in quiet mode") {
		t.Errorf("quiet mode without a path: %v", err)
	}
}
