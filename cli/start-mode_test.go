package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/spf13/cobra"
)

// startModeSetup puts the start decision under test: a terminal, a display (or
// none), and a recorded dashboard start instead of the server.
func startModeSetup(t *testing.T, display bool) *int {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	origTerm, origDisplay, origStart := stdioIsTerminal, core.DisplayAvailable, startDashboard
	t.Cleanup(func() { stdioIsTerminal, core.DisplayAvailable, startDashboard = origTerm, origDisplay, origStart })
	stdioIsTerminal = func() bool { return true }
	core.DisplayAvailable = func() bool { return display }
	started := 0
	startDashboard = func(*cobra.Command) error { started++; return nil }
	return &started
}

func startCmd(t *testing.T, cli bool) *cobra.Command {
	t.Helper()
	c := &cobra.Command{Use: "x"}
	c.Flags().Bool(startTextMenuFlag, false, "")
	if cli {
		if err := c.Flags().Set(startTextMenuFlag, "true"); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

func TestStartChoice(t *testing.T) {
	t.Run("first start with a display opens the dashboard and stores it", func(t *testing.T) {
		startModeSetup(t, true)
		if !startsInDashboard(startCmd(t, false)) {
			t.Fatal("want dashboard")
		}
		if text, stored := core.StartTextMenu(); !stored || text {
			t.Errorf("stored=%v text=%v, want stored dashboard", stored, text)
		}
	})
	t.Run("first start without a display keeps the text menu and stores it", func(t *testing.T) {
		startModeSetup(t, false)
		if startsInDashboard(startCmd(t, false)) {
			t.Fatal("want text menu")
		}
		if text, stored := core.StartTextMenu(); !stored || !text {
			t.Errorf("stored=%v text=%v, want stored text menu", stored, text)
		}
	})
	t.Run("a later start follows the stored choice", func(t *testing.T) {
		startModeSetup(t, true)
		_ = core.PersistStartTextMenu(false)
		if !startsInDashboard(startCmd(t, false)) {
			t.Fatal("stored dashboard must hold")
		}
	})
	t.Run("a stored dashboard without a display now (e.g. over ssh) gives the text menu and keeps the choice", func(t *testing.T) {
		startModeSetup(t, false)
		_ = core.PersistStartTextMenu(false)
		if startsInDashboard(startCmd(t, false)) {
			t.Fatal("no display: want the text menu")
		}
		if text, stored := core.StartTextMenu(); !stored || text {
			t.Errorf("stored=%v text=%v, want the dashboard still stored", stored, text)
		}
	})
	t.Run("--cli switches the stored choice to the text menu", func(t *testing.T) {
		startModeSetup(t, true)
		_ = core.PersistStartTextMenu(false)
		if startsInDashboard(startCmd(t, true)) {
			t.Fatal("want text menu")
		}
		if text, _ := core.StartTextMenu(); !text {
			t.Error("--cli did not store the text menu")
		}
		if startsInDashboard(startCmd(t, false)) {
			t.Error("the next plain start must follow --cli")
		}
	})
	t.Run("no terminal, quiet, dry run and nested menus never open it or store", func(t *testing.T) {
		for name, arrange := range map[string]func(){
			"no terminal": func() { stdioIsTerminal = func() bool { return false } },
			"quiet":       func() { core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true) },
			"dry run":     func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true) },
			"nested":      func() { menuDepth = 1 },
		} {
			t.Run(name, func(t *testing.T) {
				startModeSetup(t, true)
				t.Cleanup(func() { menuDepth = 0 })
				arrange()
				if startsInDashboard(startCmd(t, false)) {
					t.Error("must not open the dashboard")
				}
				if _, stored := core.StartTextMenu(); stored {
					t.Error("must not store a choice")
				}
			})
		}
	})
}

func TestRootStartsDashboardOnce(t *testing.T) {
	started := startModeSetup(t, true)
	if err := rootCmd.RunE(rootCmd, nil); err != nil {
		t.Fatal(err)
	}
	if *started != 1 {
		t.Errorf("dashboard started %d times, want 1", *started)
	}
}

// A manage command does not act on an instance whose creation still runs.
func TestGetTargetInstanceRefusesAnInstanceBeingCreated(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "fresh", "name"), "fresh-1")
	cmd := &cobra.Command{Use: "x"}
	cmd.Flags().String("name", "", "")
	if err := cmd.Flags().Set("name", "fresh"); err != nil {
		t.Fatal(err)
	}
	if got, err := getTargetInstance(cmd); err != nil || got != "fresh" {
		t.Fatalf("a settled instance: %q, %v", got, err)
	}
	done := core.MarkInstanceCreating("fresh")
	defer done()
	if _, err := getTargetInstance(cmd); err == nil || !strings.Contains(err.Error(), "still being created") {
		t.Errorf("--name: %v", err)
	}
	orig := core.CurrentInstance
	defer func() { core.CurrentInstance = orig }()
	core.CurrentInstance = "fresh"
	if _, err := getTargetInstance(&cobra.Command{Use: "y"}); err == nil || !strings.Contains(err.Error(), "still being created") {
		t.Errorf("selected: %v", err)
	}
}

// With no instance, the commands that act on one say so.
func TestPowerAndSwitchCommandsNeedAnInstance(t *testing.T) {
	coretest.CoreTestFixture(t)
	for _, cmd := range []*cobra.Command{onRootCmd, offRootCmd, restartRootCmd, switchInstanceRootCmd} {
		err := cmd.RunE(cmd, nil)
		if err == nil || !strings.Contains(err.Error(), "no instances found") {
			t.Errorf("%s: %v", cmd.Name(), err)
		}
	}
}
