package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The `system` commands that act on an instance read -i, and don't say it has
// no effect on them.
func TestSelectedInstanceUsedBySystemCommands(t *testing.T) {
	t.Cleanup(testSetup(t))
	t.Cleanup(func() { resetCommandFlagsRecursively(rootCmd) })
	if err := rootCmd.PersistentFlags().Set("selected-instance", "testinst"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"system check addresses", "system maintain parcel request", "system maintain parcel upgrade",
		"system plugins sign-in oidc show", "system plugins sign-in oidc set", "system plugins sign-in oidc test", "system plugins sign-in oidc disable",
		"system plugins sign-in shibboleth register", "system plugins sign-in shibboleth sign-in",
		"system plugins sign-in shibboleth app-id", "system plugins sign-in shibboleth check",
	} {
		cmd := findCommand(t, path)
		output := captureOutput(func() {
			if err := systemCmd.PersistentPreRunE(cmd, nil); err != nil {
				t.Errorf("%s: %v", path, err)
			}
		})
		if strings.Contains(output, "has no effect") {
			t.Errorf("%s: -i is called ineffective:\n%s", path, output)
		}
	}
}

func TestInstanceSwitch(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Switch requires >1 instances to swtich
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	_ = core.Conf.WriteConfig()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"switch", "otherinst"})
		_ = rootCmd.Execute()
	})

	// Check components independently to avoid ANSI escape sequences (color codes) mismatch
	if !strings.Contains(output, "switched to") || !strings.Contains(output, "otherinst") {
		t.Errorf("switch failed, output: %s", output)
	}
}

// TestInstanceSwitchViaSelectedInstanceFlag covers the equivalence the user
// specified: `-i <name> instance switch` (no positional) must have the same
// effect as `instance switch <name>` (positional, no -i) — -i is a valid
// alternate source for switch's target when no positional is given.
func TestInstanceSwitchViaSelectedInstanceFlag(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	_ = core.Conf.WriteConfig()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"-i", "otherinst", "switch"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "switched to") || !strings.Contains(output, "otherinst") {
		t.Errorf("switch via -i failed, output: %s", output)
	}

	persisted := ""
	_ = core.Conf.UnmarshalKey(core.JoinKey(core.StateWord, core.SelectorWord), &persisted)
	if persisted != "otherinst" {
		t.Errorf("expected the switch to persist to chem_orc.yml, got selected=%q", persisted)
	}
}

// TestInstanceSwitchAmbiguousUsageErrors covers the rule that -i and switch's
// own positional target must never both be given — even when the values
// agree — and that neither source is silently preferred over the other.
func TestInstanceSwitchAmbiguousUsageErrors(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "third", "name"), "third-11111")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "fourth", "name"), "fourth-22222")
	_ = core.Conf.WriteConfig()

	cases := [][]string{
		{"-i", "third", "switch", "third"}, // matching values — still ambiguous
		{"-i", "two", "switch", "fourth"},  // conflicting values
	}
	for _, args := range cases {
		var runErr error
		_ = captureOutput(func() {
			rootCmd.SetArgs(args)
			runErr = rootCmd.Execute()
		})
		if runErr == nil {
			t.Errorf("expected an ambiguous-usage error for args %v, got nil", args)
		}
	}

	// Neither case should have persisted a switch.
	persisted := ""
	_ = core.Conf.UnmarshalKey(core.JoinKey(core.StateWord, core.SelectorWord), &persisted)
	if persisted == "third" || persisted == "fourth" {
		t.Errorf("ambiguous usage must not persist a switch, got selected=%q", persisted)
	}
}

// TestSelectedInstanceIgnoredUnderAdvancedGuiWorkspace covers the warning
// that must fire (not error) whenever -i is passed under advanced/gui/
// workspace — trees where instance selection has no meaning — and that it
// fires for real subcommands under each tree, not just the bare menu.
func TestSelectedInstanceIgnoredUnderAdvancedGuiWorkspace(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	cases := []struct {
		name string
		args []string
	}{
		{"advanced", []string{"-i", "testinst", "system", "check", "info"}},
		{"workspace", []string{"-i", "testinst", "system", "maintain", "files", "list"}},
	}
	for _, c := range cases {
		output := captureOutput(func() {
			rootCmd.SetArgs(c.args)
			_ = rootCmd.Execute()
		})
		if !strings.Contains(output, "has no effect on") {
			t.Errorf("%s: expected the -i-ignored warning, output was:\n%s", c.name, output)
		}
	}
}

// `instance new` makes a new instance: -i has no effect there, and says so.
func TestSelectedInstanceIgnoredByInstanceNew(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { return false }} // no extra options, no start
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"-i", "testinst", "instance", "new", "fresh", "--name", "another", "--address", "http://localhost:4003"})
		_ = rootCmd.Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	if !strings.Contains(output, "has no effect on `chemOrc instance new` commands") {
		t.Errorf("-i was not called ineffective for instance new fresh:\n%s", output)
	}
	if !strings.Contains(output, "Successfully created a new instance") {
		t.Errorf("instance new fresh with -i failed:\n%s", output)
	}
}

// TestSelectedInstanceNotPersistedByUnrelatedWriteConfig is a regression test:
// Conf.BindPFlag on
// selected-instance meant Viper's WriteConfig()/AllSettings() always
// serialized -i's live value, so ANY unrelated WriteConfig() call (e.g.
// proxy/dozzle configure, unrelated to instance selection at all) silently
// persisted the transient -i override to chem_orc.yml. Fixed by not binding
// selected-instance at all (cli/initialize.go's bindFlags).
func TestSelectedInstanceNotPersistedByUnrelatedWriteConfig(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "testinst")
	_ = core.Conf.WriteConfig()

	// Run any command with -i set to a DIFFERENT instance than the persisted
	// selection — this is what actually registers/parses the flag (and, before
	// the fix, would have bound it into Viper). core.CurrentInstance is left
	// holding the flag's value afterward, same as any real invocation.
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "-i", "otherinst", "system", "check", "info"})
		_ = rootCmd.Execute()
	})
	if core.CurrentInstance != "otherinst" {
		t.Fatalf("expected -i to set core.CurrentInstance in-memory, got %q", core.CurrentInstance)
	}

	// Simulate one of the ~12 unrelated WriteConfig() call sites elsewhere in
	// the codebase (none of which have anything to do with instance selection).
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("WriteConfig failed: %v", err)
	}

	persisted := ""
	_ = core.Conf.UnmarshalKey(core.JoinKey(core.StateWord, core.SelectorWord), &persisted)
	if persisted != "testinst" {
		t.Errorf("an unrelated WriteConfig() call must not persist -i's transient value; expected selected=testinst, got %q", persisted)
	}
}
