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
	return c.OK(marten.M{"status": "success", "message": message, "onboarding": engine.OnboardingStatus()})
}

// handleGetOnboarding: GET /api/system/onboarding.
func handleGetOnboarding(c *marten.Ctx) error {
	return onboardingAnswer(c, "")
}

// handleOnboardingStep: POST /api/system/onboarding/:step {"choice": "do"|"skip"}.
// "do" of the telemetry step also takes what is agreed to: {"telemetry":
// bool, "email": string}. The proxy is set up with the Plugins page's own
// form (it counts as done once configured), so it takes "skip" only.
func handleOnboardingStep(c *marten.Ctx) error {
	step := c.Param("step")
	var req struct {
		Choice    string `json:"choice"`
		Telemetry bool   `json:"telemetry"`
		Email     string `json:"email"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if req.Choice != onboardingChoiceDo && req.Choice != onboardingChoiceSkip {
		return c.BadRequest(`choice must be "do" or "skip"`)
	}
	current := engine.OnboardingStatus().Step(step)
	if current == nil {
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
	if current.State == core.OnboardingUnavailable || current.State == core.OnboardingBlocked {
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
	if _, err := engine.OnboardingStartTool(step); err != nil {
		return c.ServerError(err.Error())
	}
	return onboardingAnswer(c, tool.Title+" is running.")
}
