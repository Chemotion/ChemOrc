//go:build !windows

package engine

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// A signal while an upgrade runs: it ends where that leaves a usable
// instance, and goes on to the end once the app volume is being removed.
func TestInstanceUpgradeInterruptedAtEveryStep(t *testing.T) {
	const signal = "interrupted by the signal terminated"
	at := func(command string) func(*testing.T, *upgradeTestFixture, *stepTrace) {
		return func(t *testing.T, _ *upgradeTestFixture, s *stepTrace) {
			t.Cleanup(core.ForgetInterrupt)
			s.during[command] = func() { interruptThisProcess(t) }
		}
	}
	for _, tc := range []upgradeFailure{
		{name: "pull", setup: at("pull"), err: []string{signal}, commands: upgradeCommands(upgradePull)},
		{
			name:     "looking for the new image",
			setup:    at(upgradeInspect),
			err:      []string{"The upgrade of upginst was stopped; its containers are removed and the instance is off: repeat the upgrade, or turn it on to use it as before: " + signal},
			commands: upgradeCommands(upgradeDown),
		},
		{
			name:     "removing the containers",
			setup:    at("compose down"),
			err:      []string{"The upgrade of upginst was stopped; its containers are removed", signal},
			commands: upgradeCommands(upgradeDown),
		},
		{
			name: "removing the containers, which fails",
			setup: func(t *testing.T, fx *upgradeTestFixture, s *stepTrace) {
				at("compose down")(t, fx, s)
				s.fail["compose down"] = coretest.ErrStubFailed
			},
			err:      []string{signal + ": Failed to stop upginst. Check log. ABORT!: " + coretest.ErrStubFailed.Error()},
			commands: upgradeCommands(upgradeDown),
		},
		{
			name: "making the containers, which fails",
			setup: func(t *testing.T, fx *upgradeTestFixture, s *stepTrace) {
				at("compose up")(t, fx, s)
				s.fail["compose up"] = coretest.ErrStubFailed
			},
			err:      []string{signal + ": Failed to initialize upgraded upginst."},
			changes:  []string{"modified: chem_orc.yml"},
			commands: upgradeCommands(upgradeUp),
			memory:   withoutPatches,
		},
	} {
		t.Run(tc.name, tc.run)
	}
	for _, command := range []string{"volume rm", "compose up"} {
		t.Run(command+" goes on", func(t *testing.T) {
			fx, s := upgradeSteps(t)
			at(command)(t, fx, s)
			r := runTraced(t, s, func() error { return InstanceUpgrade(fx.givenName, fx.newComposeSource, true) })
			if r.err != nil {
				t.Fatal(r.err)
			}
			wantLines(t, "changed files", r.changes, upgradeSuccess)
			wantLines(t, "Docker commands", r.commands, upgradeCommands(upgradeUp))
			if !strings.Contains(r.config, "eln-4.0.2") {
				t.Errorf("in memory: %s", r.config)
			}
		})
	}
}

// A signal while an instance is created: nothing of it stays.
func TestInstanceCreateInterruptedAtEveryStep(t *testing.T) {
	const signal = "interrupted by the signal terminated"
	at := func(command string, fails error) func(*testing.T, *stepTrace) {
		return func(t *testing.T, s *stepTrace) {
			t.Cleanup(core.ForgetInterrupt)
			s.during[command] = func() { interruptThisProcess(t) }
			if fails != nil {
				s.fail[command] = fails
			}
		}
	}
	for _, tc := range []createFailure{
		{name: "download", setup: at("pull", nil), err: []string{signal}, commands: []string{createPull}},
		{
			name:     "download, which fails",
			setup:    at("pull", coretest.ErrStubFailed),
			err:      []string{signal + ": Failed to download the images of gamma"},
			commands: []string{createPull},
		},
		{name: "making the containers", setup: at("compose up", nil), err: []string{signal}, commands: createdAndTakenBack},
		{
			name:     "making the containers, which fails",
			setup:    at("compose up", coretest.ErrStubFailed),
			err:      []string{signal + ": Failed to setup an instance of Chemotion ELN"},
			commands: createdAndTakenBack,
		},
	} {
		t.Run(tc.name, tc.run)
	}
}

// What of a failed instance can't be removed stays, with a warning that
// names it; the error is the one of the failed creation.
func TestInstanceCreateFolderThatStays(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root removes it all the same")
	}
	s := createSteps(t)
	locked := core.WorkPath("instances/gamma-0a0b0c/shared")
	s.during["compose up"] = func() { _ = os.Chmod(locked, 0o500) }
	s.fail["compose up"] = coretest.ErrStubFailed
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
	r := runTraced(t, s, func() error { return InstanceCreate(createDetails(nil)) })
	r.wantError(t, false, "Failed to setup an instance of Chemotion ELN")
	if !slices.Contains(r.changes, "created: instances/gamma-0a0b0c/shared/pullin") || strings.Contains(r.config, "gamma") {
		t.Errorf("changes %v, in memory %s", r.changes, r.config)
	}
	if want := "warn: Could not remove the folder <work>/instances/gamma-0a0b0c of the failed instance."; !slices.Contains(r.events, want) {
		t.Errorf("the log lacks %q: %q", want, r.events)
	}
}
