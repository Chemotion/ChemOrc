package api

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// handleGetTelemetry returns the telemetry state and the exact report that
// would be sent now (the CLI's `system telemetry status` and `preview`). It
// sends and stores nothing.
func handleGetTelemetry(c *marten.Ctx) error {
	body, _, example, err := engine.TelemetryPreview()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"state": engine.GetTelemetryState(),
		"preview": marten.M{
			"body":    string(engine.TelemetryPreviewDisplay(body)),
			"note":    core.TelemetryPreviewNote,
			"example": example,
		},
		"privacyUrl":        core.TelemetryPrivacyURL,
		"registerAvailable": engine.RegisterAvailable(),
	})
}

// handleEnableTelemetry records consent (`system telemetry enable`).
func handleEnableTelemetry(c *marten.Ctx) error {
	if err := engine.EnableTelemetry(); err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(marten.M{"status": "success", "state": engine.GetTelemetryState()})
}

// handleDisableTelemetry withdraws consent (`system telemetry disable`).
func handleDisableTelemetry(c *marten.Ctx) error {
	delivered, err := engine.DisableTelemetry()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success", "noticeDelivered": delivered, "state": engine.GetTelemetryState()})
}

// handleRegisterMailingList sends an e-mail address, alone, for the mailing
// list (`system telemetry register`). The address is neither stored nor
// logged. A failed delivery answers 200 with sent false, so the page can say
// it may be tried again; only an unusable address, or an installation that
// cannot register, is refused.
func handleRegisterMailingList(c *marten.Ctx) error {
	var req struct {
		Email string `json:"email"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body")
	}
	if reason := engine.RegisterUnavailable(); reason != "" {
		return c.BadRequest(reason + ": nothing can be sent for the mailing list")
	}
	if err := engine.RegisterEmailValidate(strings.TrimSpace(req.Email)); err != nil {
		return c.BadRequest(err.Error())
	}
	result, _ := engine.RegisterForMailingList(strings.TrimSpace(req.Email))
	return c.OK(marten.M{"status": "success", "sent": result == engine.RegisterSent, "dryRun": result == engine.RegisterDryRun})
}
