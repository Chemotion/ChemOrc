package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func privilegesFile(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(core.WorkDir.Join(core.InstancesWord, "testinst-12345", name).String())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// minimal writes the keys into compose.orc.yml and standard takes them out
// again, without touching compose.override.yml; a running instance is
// offered a restart (--restart in quiet mode), a stopped one is not, and
// nothing changed needs none.
func TestInstanceSettingsPrivileges(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		answer      bool
		running     bool
		wantAsked   bool
		wantRestart bool
	}{
		{"running, answer yes", nil, true, true, true, true},
		{"running, answer no", nil, false, true, true, false},
		{"stopped", nil, true, false, false, false},
		{"quiet", []string{"--quiet"}, true, true, false, false},
		{"quiet with --restart", []string{"--quiet", "--restart"}, false, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			addressTestInstance(t)
			testRunningState = tc.running
			restarted := stubRestartInstance(t)
			asked := false
			prompter = restartPrompter{answer: tc.answer, asked: &asked}

			run := func(level string) string {
				var err error
				out := captureOutput(func() {
					rootCmd.SetArgs(append([]string{"instance", "settings", "privileges", level}, tc.args...))
					err = rootCmd.Execute()
				})
				if err != nil {
					t.Fatalf("privileges %s: %v", level, err)
				}
				return out
			}
			out := run("minimal")
			if !strings.Contains(privilegesFile(t, core.OrcComposeFilename), "cap_drop: [ALL]") {
				t.Fatalf("no keys:\n%s", privilegesFile(t, core.OrcComposeFilename))
			}
			admin := privilegesFile(t, core.AdminComposeFilename)
			if strings.Contains(admin, "chemorc-privileges") {
				t.Errorf("minimal wrote %s:\n%s", core.AdminComposeFilename, admin)
			}
			if asked != tc.wantAsked {
				t.Errorf("asked = %t, want %t", asked, tc.wantAsked)
			}
			if got := len(*restarted) == 1 && (*restarted)[0] == "testinst"; got != tc.wantRestart || len(*restarted) > 1 {
				t.Errorf("restarted %v, want restart=%t", *restarted, tc.wantRestart)
			}
			if !strings.Contains(out, "Minimal privileges for: eln") {
				t.Errorf("output %q", out)
			}

			// again: nothing changes, so no restart is needed
			*restarted, asked = nil, false
			run("minimal")
			if asked || len(*restarted) > 0 {
				t.Errorf("an unchanged file asked %t, restarted %v", asked, *restarted)
			}

			run("standard")
			if orc := privilegesFile(t, core.OrcComposeFilename); strings.Contains(orc, "cap_drop") {
				t.Errorf("standard left:\n%s", orc)
			}
			if privilegesFile(t, core.AdminComposeFilename) != admin {
				t.Errorf("standard wrote %s", core.AdminComposeFilename)
			}
		})
	}
}

// Quiet mode without a level is refused: the bare command is a menu.
func TestInstanceSettingsPrivilegesQuietNeedsALevel(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	addressTestInstance(t)
	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "privileges", "--quiet"})
		err = rootCmd.Execute()
	})
	if err == nil {
		t.Error("quiet mode without a level was accepted")
	}
}
