package cli

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patch"
)

const cliPatchListTwo = `[patch] patches on top of v4.0.2 (git describe: v4.0.2-3-g1a2b3c4):
  989d489 2026-11-10 Fix the README
        from: 0001-Fix-the-README.patch
  5e6f7a8 2026-11-11 Speed up the search
        from: 0002-Speed-up-the-search.patch
  1a2b3c4 2026-11-12 Revert "Fix the README"
        from:
`

// patchCLIStub answers `compose ps --services` with running, and
// `chemotion patch <sub>` with outputs[sub]; everything else goes to the
// testSetup stub. It returns the virtualizer calls (restart) and the
// chemotion argvs.
func patchCLIStub(t *testing.T, running string, outputs map[string]string, errs map[string]error) (calls *[]string) {
	t.Helper()
	var recorded []string
	prevExec, prevCall := core.ExecCommandDir, core.CallVirtualizerDir
	// a restart waits for the ELN: its container is healthy
	prevHost := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = prevHost })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "ps" && args[1] == "-a" && strings.Contains(running, "eln") {
			return []byte("eln\trunning\tUp 5 seconds (healthy)\n"), nil
		}
		return prevHost(stdin, name, args...)
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "ps --status running --services") {
			return []byte(running), nil
		}
		if i := strings.Index(joined, "chemotion patch "); i >= 0 {
			recorded = append(recorded, joined)
			sub := strings.Fields(joined[i+len("chemotion patch "):])[0]
			return []byte(outputs[sub]), errs[sub]
		}
		return prevExec(dir, stdin, name, args...)
	}
	core.CallVirtualizerDir = func(dir string, args []string) error {
		recorded = append(recorded, strings.Join(args, " "))
		return prevCall(dir, args)
	}
	return &recorded
}

func TestManagePatchListShowsReverted(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	patchCLIStub(t, "eln\n", map[string]string{"list": cliPatchListTwo}, nil)

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "patch", "list"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance settings patch list: %v", err)
		}
	})
	if !strings.Contains(output, "989d489") || !strings.Contains(output, "reverted by 1a2b3c4") {
		t.Errorf("the README patch should read as reverted:\n%s", output)
	}
	if strings.Contains(output, `Revert "Fix the README"`) {
		t.Errorf("the revert commit should be folded into its patch:\n%s", output)
	}
	if !strings.Contains(output, "5e6f7a8") || !strings.Contains(output, "applied") {
		t.Errorf("the search patch should read as applied:\n%s", output)
	}
}

// An ELN 3.x image refuses before anything else happens.
func TestManagePatchRefusesOn3x(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	calls := patchCLIStub(t, "eln\n",
		map[string]string{"list": "Unknown command: patch\n"},
		map[string]error{"list": errors.New("exit status 2")})

	for _, args := range [][]string{
		{"--quiet", "instance", "settings", "patch", "list"},
		{"--quiet", "instance", "settings", "patch", "reset"},
		{"--quiet", "instance", "settings", "patch", "revert", "989d489"},
	} {
		rootCmd.SetArgs(args)
		err := rootCmd.Execute()
		if err == nil || !errors.Is(err, patch.ErrPatchUnsupported) && !strings.Contains(err.Error(), "no `chemotion patch`") {
			t.Errorf("%v: err = %v, want the unsupported-image refusal", args, err)
		}
	}
	for _, c := range *calls {
		if !strings.Contains(c, "chemotion patch list") {
			t.Errorf("ran %q on an image that cannot patch", c)
		}
	}
}

// Quiet mode restarts only with --restart; without it, it logs that a
// restart is needed.
func TestManagePatchAddRestartFlag(t *testing.T) {
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "0001-a.patch"), []byte("From x\nSubject: a\n---\ndiff --git a/README.md b/README.md\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, restart := range []bool{false, true} {
		t.Run(map[bool]string{false: "no-restart", true: "restart"}[restart], func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			testRunningState = true
			calls := patchCLIStub(t, "db\neln\nworker\n", map[string]string{
				"list": "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n",
				"add":  "[patch] applied 0001-a.patch as 1a2b3c4: a\n",
			}, nil)

			args := []string{"--quiet", "instance", "settings", "patch", "add", filepath.Join(src, "0001-a.patch")}
			if restart {
				args = append(args, "--restart")
			}
			rootCmd.SetArgs(args)
			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("instance settings patch add: %v", err)
			}
			var added, restarted bool
			for _, c := range *calls {
				added = added || strings.Contains(c, "chemotion patch add /shared/patches/add-")
				restarted = restarted || strings.Contains(c, "restart --timeout "+core.StopTimeoutSeconds+" eln worker")
			}
			if !added {
				t.Errorf("no add ran: %v", *calls)
			}
			if restarted != restart {
				t.Errorf("restarted = %v with --restart=%v: %v", restarted, restart, *calls)
			}
		})
	}
}

func TestManagePatchAddArgumentForms(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	patchCLIStub(t, "eln\n", map[string]string{"list": "[patch] no patches: /chemotion/app is the v4.0.2 release tree.\n"}, nil)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"https://example.org/eln.git"}, "not a file or folder on this host"},
		{[]string{t.TempDir(), "0123456789abcdef0123456789abcdef01234567"}, "takes no SHAs"},
		{[]string{}, "in quiet mode"},
	} {
		rootCmd.SetArgs(append([]string{"--quiet", "instance", "settings", "patch", "add"}, tc.args...))
		if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("add %v: err = %v, want %q", tc.args, err, tc.want)
		}
	}
}
