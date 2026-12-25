package api

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A job that ends in a panic outside the setup itself lets go of the gate
// and says that it failed.
func TestToolJobReleasesTheGateAfterAPanic(t *testing.T) {
	onboardingAPISetup(t)
	fastGateRetry(t)
	orig := historyBeforeAction
	historyBeforeAction = func(string) { panic("history broke") }
	t.Cleanup(func() { historyBeforeAction = orig })
	setupJobs.Add(1)
	runToolJob(core.OnboardingDozzle)
	t.Cleanup(func() { toolJobs.set(core.OnboardingDozzle, setupInfo{State: setupNone}) })
	if label, _, busy := currentOperation(); busy {
		t.Errorf("the gate is still held: %s", label)
	}
	if st := toolJobs.get(core.OnboardingDozzle); st.State != setupFailed || st.Error == "" {
		t.Errorf("state %+v", st)
	}
}
