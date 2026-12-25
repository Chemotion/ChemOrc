package cli

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// What is offered before a command changes nothing while another chemOrc
// process has the configuration, nor in a dry run, and gives back the locks
// it took.
func TestOffersTakeTheLocks(t *testing.T) {
	defer testSetup(t)()
	addressTestInstance(t)
	applied, held := 0, false
	orig := applyKnownBadImages
	t.Cleanup(func() { applyKnownBadImages = orig })
	applyKnownBadImages = func() []engine.KnownBadImages {
		applied++
		held = core.HoldsConfigLock() && core.OpsLockHeld()
		return nil
	}
	if err := announceKnownBadImages(nil); err != nil || applied != 1 || !held {
		t.Errorf("free: %v, applied %d times, locks held %v", err, applied, held)
	}
	if core.HoldsConfigLock() || core.OpsLockHeld() {
		t.Error("the locks stay taken")
	}
	for _, cmd := range []*cobra.Command{guiRootCmd, headlessGuiCmd} {
		if err := announceKnownBadImages(cmd); err != nil || applied != 1 {
			t.Errorf("before `%s`, whose dashboard tells it: %v, applied %d times", commandPath(cmd), err, applied)
		}
	}
	other, err := core.AcquireGUILock()
	if err != nil {
		t.Fatal(err)
	}
	if err := announceKnownBadImages(nil); err != nil || applied != 1 {
		t.Errorf("beside a dashboard: %v, applied %d times", err, applied)
	}
	other.Unlock()
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := announceKnownBadImages(nil); err != nil || applied != 1 {
		t.Errorf("dry run: %v, applied %d times", err, applied)
	}
}

func TestDryRunSetsUpNoAdmin(t *testing.T) {
	defer testSetup(t)()
	orig := setUpAdminAccount
	t.Cleanup(func() { setUpAdminAccount = orig })
	setUpAdminAccount = func(string, engine.AdminAccount) error { t.Error("the account was set up"); return nil }
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	setUpGivenAdmin("testinst", &engine.AdminAccount{})
}
