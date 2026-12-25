package api

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// A plugin of the onboarding (a web tool) answered "yes" can be set up in
// the background: the request answers at once and a job pulls the images and
// starts it, so the questions go on meanwhile. The job waits for the setup of
// an instance to end before it asks for the gate (the instance comes first),
// and then holds the gate like any operation. Its state is told with the
// onboarding (toolJobs), by step name; a failed job stays until it is run
// again, and the step is offered again.
var toolJobs jobStates

// instanceSetupIdle says that no instance is being set up.
func instanceSetupIdle() bool { return !instanceSetups.active() }

// startToolJob runs the setup of the tool of an onboarding step in the
// background.
func startToolJob(step string) {
	toolJobs.set(step, setupInfo{State: setupWaiting})
	setupJobs.Add(1)
	go runToolJob(step)
}

func runToolJob(step string) {
	defer setupJobs.Done()
	defer recoverToLog("plugin setup")
	defer trackActiveOp()()
	tool := engine.OnboardingTool(step)
	label := "onboarding " + step
	release := waitForGate(label, "Downloading and starting the "+tool.Title, instanceSetupIdle)
	defer release()
	// whatever ends this early must not leave the job running for ever
	ended := false
	defer func() {
		if !ended {
			toolJobs.set(step, setupInfo{State: setupFailed, Error: "the setup ended unexpectedly; see the log"})
		}
	}()
	historyBeforeAction(historyIfaceGUI)
	toolJobs.set(step, setupInfo{State: setupDownloading})
	err := runRecovered(func() error {
		_, err := engine.OnboardingStartTool(step)
		return err
	})
	final := setupInfo{State: setupNone}
	if err != nil {
		final = setupInfo{State: setupFailed, Error: core.RedactSecrets(err.Error())}
		core.ZBoth.Error().Err(err).Str("step", step).Msg("The setup of the plugin failed")
	}
	toolJobs.set(step, final)
	ended = true
	historyRecord(label, historyIfaceGUI, err != nil)
}
