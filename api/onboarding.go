package api

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// The dashboard's side of the onboarding (engine/onboarding.go): its "Getting
// started" page while there is no instance.

// onboardingChoiceDo and onboardingChoiceSkip are the answers
// POST /api/system/onboarding/:step takes.
const (
	onboardingChoiceDo   = "do"
	onboardingChoiceSkip = "skip"
)

// onboardingAnswer is the state the dashboard shows: the steps with their
// explanations, and whether to show the page.
func onboardingAnswer(c *marten.Ctx, message string) error {
	return c.OK(marten.M{"status": "success", "message": message, "onboarding": engine.OnboardingStatus(), "toolJobs": toolJobs.all()})
}

// handleGetOnboarding: GET /api/system/onboarding.
func handleGetOnboarding(c *marten.Ctx) error {
	return onboardingAnswer(c, "")
}

// handleOnboardingStep: POST /api/system/onboarding/:step {"choice": "do"|"skip"}.
// "do" of the telemetry step also takes what is agreed to: {"telemetry":
// bool, "email": string}. "do" of a plugin may take {"background": true}: it
// is then set up by a job that follows the setup of an instance
// (onboarding-tool-jobs.go), and the answer lists the jobs (toolJobs). The proxy is set up with the Plugins page's own
// form (it counts as done once configured), so it takes "skip" only.
func handleOnboardingStep(c *marten.Ctx) error {
	step := c.Param("step")
	var req struct {
		Choice    string `json:"choice"`
		Telemetry bool   `json:"telemetry"`
		Email     string `json:"email"`
		// Background sets a plugin up after the answer (see startToolJob).
		Background bool `json:"background"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if req.Choice != onboardingChoiceDo && req.Choice != onboardingChoiceSkip {
		return c.BadRequest(`choice must be "do" or "skip"`)
	}
	current := engine.OnboardingStatus().Step(step)
	if current == nil {
		if engine.OnboardingTool(step) != nil {
			return c.BadRequest("the onboarding does not offer that step now (the Network Dashboard needs a reverse proxy first)")
		}
		return c.BadRequest("unknown onboarding step: " + step)
	}
	if req.Choice == onboardingChoiceSkip {
		skip := func() error {
			return engine.RecordOnboarding(step, core.OnboardingSkipped, "skipped in the dashboard")
		}
		if step == core.OnboardingTelemetry {
			skip = engine.OnboardingShareNothing
		}
		if err := skip(); err != nil {
			return c.ServerError(err.Error())
		}
		return onboardingAnswer(c, "Skipped.")
	}
	if current.State == core.OnboardingUnavailable {
		return c.BadRequest(current.Reason)
	}
	switch step {
	case core.OnboardingProxy:
		return c.BadRequest("the reverse proxy is set up on the Plugins page")
	case core.OnboardingHistory:
		if err := engine.OnboardingEnableHistory(historyIfaceGUI); err != nil {
			return c.ServerError(err.Error())
		}
		return onboardingAnswer(c, "The history of chemOrc's files is on.")
	case core.OnboardingTelemetry:
		if err := engine.OnboardingShare(req.Telemetry, req.Email); err != nil {
			return c.BadRequest(err.Error())
		}
		return onboardingAnswer(c, "Thank you for helping.")
	}
	tool := engine.OnboardingTool(step)
	if req.Background {
		if st := toolJobs.get(step).State; st != setupNone && st != setupFailed {
			return c.BadRequest(tool.Title + " is already being set up")
		}
		if core.DryRun() {
			return onboardingAnswer(c, "[DRY-RUN] would download and start "+tool.Title)
		}
		startToolJob(step)
		return onboardingAnswer(c, "Setting up "+tool.Title)
	}
	release, ok := beginTitledOperation(c.Request.Method+" "+c.Request.URL.Path, "Setting up "+tool.Title)
	if !ok {
		return busyAnswer(c, c.Request.Method, c.Request.URL.Path)
	}
	defer release()
	historyBeforeAction(historyIfaceGUI)
	_, err := engine.OnboardingStartTool(step)
	historyRecord("onboarding "+step, historyIfaceGUI, err != nil)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return onboardingAnswer(c, tool.Title+" is running.")
}
