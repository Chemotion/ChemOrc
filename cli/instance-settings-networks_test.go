package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// per-link writes the setting and compose.orc.yml's link networks, shared
// takes them out; a running instance is offered a restart (--restart in
// quiet mode), a stopped one is not, and nothing changed needs none.
func TestInstanceSettingsNetworks(t *testing.T) {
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

			run := func(mode string) string {
				var err error
				out := captureOutput(func() {
					rootCmd.SetArgs(append([]string{"instance", "settings", "networks", mode}, tc.args...))
					err = rootCmd.Execute()
				})
				if err != nil {
					t.Fatalf("networks %s: %v", mode, err)
				}
				return out
			}
			out := run(core.NetworksPerLink)
			if got := core.InstanceNetworks("testinst"); got != core.NetworksPerLink {
				t.Errorf("setting = %q", got)
			}
			if orc := addressOverride(t); !strings.Contains(orc, "egress-eln-worker") {
				t.Errorf("no link networks:\n%s", orc)
			}
			if asked != tc.wantAsked {
				t.Errorf("asked = %t, want %t", asked, tc.wantAsked)
			}
			if got := len(*restarted) == 1 && (*restarted)[0] == "testinst"; got != tc.wantRestart || len(*restarted) > 1 {
				t.Errorf("restarted %v, want restart=%t", *restarted, tc.wantRestart)
			}
			if !strings.Contains(out, "are now per-link") {
				t.Errorf("output %q", out)
			}

			// again: nothing changes, so no restart is needed
			*restarted, asked = nil, false
			run(core.NetworksPerLink)
			if asked || len(*restarted) > 0 {
				t.Errorf("an unchanged setting asked %t, restarted %v", asked, *restarted)
			}

			run(core.NetworksShared)
			if strings.Contains(addressOverride(t), "egress-") || core.InstanceNetworks("testinst") != core.NetworksShared {
				t.Errorf("shared left:\n%s", addressOverride(t))
			}
		})
	}
}

// Quiet mode without a value is refused: the bare command is a menu.
func TestInstanceSettingsNetworksQuietNeedsAValue(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	addressTestInstance(t)
	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "networks", "--quiet"})
		err = rootCmd.Execute()
	})
	if err == nil {
		t.Error("quiet mode without a value was accepted")
	}
}
