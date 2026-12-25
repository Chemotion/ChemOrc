package cli

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// elnGuardSetup makes testinst run ELN image (and selects it).
func elnGuardSetup(t *testing.T, image string) {
	t.Helper()
	t.Cleanup(testSetup(t))
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), image)
}

// An instance below ELN 4 may only be upgraded,
// stopped, backed up, listed or removed.
func TestELNGuardBelowMinimum(t *testing.T) {
	elnGuardSetup(t, "complat/chemotion:eln-3.1.5")
	for _, path := range []string{"instance upgrade", "off", "instance backup snapshot", "instance backup archive", "instance backup list", "instance backup prune", "instance check logs", "instance check log-dump", "instance", "instance maintain remove", "system instances", "switch", "instance new fresh", "system check info"} {
		if err := refuseBelowMinimumELN(rootCmd, path, "testinst"); err != nil {
			t.Errorf("%s refused on an ELN 3.1.5 instance: %v", path, err)
		}
	}
	for _, path := range []string{"on", "restart", "instance backup restore", "instance maintain reset", "instance settings config set", "instance settings services", "instance users", "instance maintain console", "instance settings patch", "instance check status", "instance backup schedule", "instance new duplicate local", "instance new duplicate remote", "instance maintain files in"} {
		err := refuseBelowMinimumELN(rootCmd, path, "testinst")
		if !errors.Is(err, core.ErrELNBelowMinimum) {
			t.Errorf("%s on an ELN 3.1.5 instance: err = %v, want a refusal", path, err)
			continue
		}
		if want := "chemOrc instance upgrade -i testinst"; !strings.Contains(err.Error(), want) {
			t.Errorf("%s: refusal %q doesn't say %q", path, err, want)
		}
	}
}

// Supported and unreadable versions are not refused.
func TestELNGuardAllowsSupportedAndUnknown(t *testing.T) {
	for _, image := range []string{"complat/chemotion:eln-4.0.2", "complat/chemotion:eln-4.0.0-rc1", "my-registry:5000/chemotion", "my/eln:custom"} {
		t.Run(image, func(t *testing.T) {
			elnGuardSetup(t, image)
			for _, path := range []string{"on", "restart", "instance settings config set"} {
				if err := refuseBelowMinimumELN(rootCmd, path, "testinst"); err != nil {
					t.Errorf("%s refused: %v", path, err)
				}
			}
		})
	}
}

// End to end: `on` is refused before anything starts; `off` runs.
func TestELNGuardRefusesOnAllowsOff(t *testing.T) {
	elnGuardSetup(t, "complat/chemotion:eln-3.1.5")
	err := runCLI(t, "-q", "on")
	if !errors.Is(err, core.ErrELNBelowMinimum) && (err == nil || !strings.Contains(err.Error(), "instance upgrade -i testinst")) {
		t.Fatalf("on: err = %v, want the upgrade refusal", err)
	}
	if testRunningState {
		t.Error("the instance was started although refused")
	}
	if err := runCLI(t, "-q", "off"); err != nil {
		t.Errorf("off refused on an ELN 3.1.5 instance: %v", err)
	}
}

// Menus offer an instance below ELN 4 only what it may still do.
func TestELNGuardMenuOffersOnlyAllowed(t *testing.T) {
	elnGuardSetup(t, "complat/chemotion:eln-3.1.5")
	var offered []string
	prompter = stubPrompter{selectFn: func(options []string) string {
		offered = options
		return core.ColoredExit
	}}
	_ = runMenu(findCommand(t, "instance"), []menuItem{
		{"status", []string{"instance", "check", "status"}},
		{"snapshot", []string{"instance", "backup", "snapshot"}},
		{"upgrade", []string{"instance", "upgrade"}},
		{"config", []string{"instance", "settings", "config"}},
		{"on", []string{"on"}},
		{"off", []string{"off"}},
		{"instance", []string{"instance"}},
	}, "")
	for _, want := range []string{"snapshot", "upgrade", "off", "instance"} {
		if !slices.Contains(offered, want) {
			t.Errorf("menu %v lacks %s", offered, want)
		}
	}
	for _, refused := range []string{"status", "config", "on"} {
		if slices.Contains(offered, refused) {
			t.Errorf("menu %v offers %s on an ELN 3.1.5 instance", offered, refused)
		}
	}
}

// --name (-n) names the instance the command acts on, so it is the one checked.
func TestELNGuardChecksTheNamedInstance(t *testing.T) {
	elnGuardSetup(t, "complat/chemotion:eln-4.0.2")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "oldinst", "image"), "complat/chemotion:eln-3.1.5")
	if err := listServicesCmd.Flags().Set("name", "oldinst"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = listServicesCmd.Flags().Set("name", "")
		listServicesCmd.Flags().Lookup("name").Changed = false
	})
	if err := elnGuardFor(listServicesCmd); !errors.Is(err, core.ErrELNBelowMinimum) {
		t.Errorf("err = %v, want a refusal for oldinst", err)
	}
}

// --all-instances acts on no one instance, so the selected one is not the one
// checked; an instance below ELN 4 stays among those backed up.
func TestELNGuardIgnoresTheSelectionForAllInstances(t *testing.T) {
	elnGuardSetup(t, "complat/chemotion:eln-3.1.5")
	t.Cleanup(func() { resetCommandFlagsRecursively(rootCmd) })
	for _, path := range []string{"instance backup snapshot", "instance backup archive", "instance backup prune", "instance backup schedule"} {
		cmd := findCommand(t, path)
		if err := cmd.Flags().Set(core.AllInstancesFlag, "true"); err != nil {
			t.Fatal(err)
		}
		if err := elnGuardFor(cmd); err != nil {
			t.Errorf("%s --all-instances refused over the selected instance: %v", path, err)
		}
	}
	if !slices.Contains(backupTargets(), "testinst") {
		t.Errorf("the ELN 3.1.5 instance is not among %v", backupTargets())
	}
	resetCommandFlagsRecursively(rootCmd)
	if err := elnGuardFor(findCommand(t, "instance backup schedule")); !errors.Is(err, core.ErrELNBelowMinimum) {
		t.Errorf("schedule of the selected instance: err = %v, want a refusal", err)
	}
}

// Setting up a sign-in changes the instance's ELN: refused below ELN 4,
// also though the commands are among the system's.
func TestELNGuardCoversTheSignIns(t *testing.T) {
	elnGuardSetup(t, "complat/chemotion:eln-3.1.5")
	guarded := 0
	var walk func(cmd *cobra.Command, path string)
	walk = func(cmd *cobra.Command, path string) {
		for _, sub := range cmd.Commands() {
			walk(sub, path+" "+sub.Name())
		}
		err := refuseBelowMinimumELN(rootCmd, path, "testinst")
		if want := readsInstance(cmd); errors.Is(err, core.ErrELNBelowMinimum) != want {
			t.Errorf("%s: err = %v, want refused %v", path, err, want)
		} else if want {
			guarded++
		}
	}
	for _, sub := range commandAt(rootCmd, "system plugins sign-in").Commands() {
		walk(sub, "system plugins sign-in "+sub.Name())
	}
	if guarded == 0 {
		t.Error("no sign-in command works on an instance")
	}
}
