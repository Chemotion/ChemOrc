package api

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/alerts"
	"github.com/gomarten/marten"
)

// The alerts about failed scheduled jobs (`system plugins alerts`). No
// answer holds the mail password or the address of the webhook.

// handleGetAlerts returns what is set up, and the e-mail settings of the
// instances' ELNs (sources), which the form can start from.
func handleGetAlerts(c *marten.Ctx) error {
	return c.OK(marten.M{"status": alerts.GetStatus(), "sources": alerts.MailSources()})
}

// handleSetAlertMail stores where alerts go by e-mail; an empty password
// keeps the stored one for the same server and user name, or takes the one of
// the ELN of the instance passwordFrom names.
func handleSetAlertMail(c *marten.Ctx) error {
	var req struct {
		To       string `json:"to"`
		From     string `json:"from"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		Security string `json:"security"`
		Username string `json:"username"`
		Password string `json:"password"`
		// an instance: its ELN's password, for the ELN's server and user name
		PasswordFrom string `json:"passwordFrom"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body")
	}
	return alertsChanged(c, alerts.SetMailLike(req.PasswordFrom, alerts.MailSettings{To: []string{req.To}, From: req.From, Host: req.Host, Port: req.Port, Security: req.Security, Username: req.Username}, req.Password))
}

// handleSetAlertWebhook stores the address alerts are posted to.
func handleSetAlertWebhook(c *marten.Ctx) error {
	var req struct {
		URL string `json:"url"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body")
	}
	return alertsChanged(c, alerts.SetWebhook(req.URL))
}

// handleRemoveAlert stops the alerts of one way (mail, webhook).
func handleRemoveAlert(c *marten.Ctx) error {
	var req struct {
		Way string `json:"way"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body")
	}
	return alertsChanged(c, alerts.Remove(req.Way))
}

func alertsChanged(c *marten.Ctx, err error) error {
	if err != nil {
		return c.BadRequest(err.Error())
	}
	// the credentials file changed too: the dashboard asks for a new copy
	return c.OK(marten.M{"status": alerts.GetStatus(), "credentials": credentialsStatus()})
}

// handleTestAlerts sends a test alert by every way that is set up. A way
// that failed is no error of the request: problem says which, and why.
func handleTestAlerts(c *marten.Ctx) error {
	sent, err := alerts.Test()
	if errors.Is(err, alerts.ErrNotSetUp) || errors.Is(err, alerts.ErrAirgapped) {
		return c.BadRequest(err.Error())
	}
	problem := ""
	if err != nil {
		problem = strings.ReplaceAll(err.Error(), "\n", "; ")
	}
	return c.OK(marten.M{"sent": append([]string{}, sent...), "problem": problem, "dryRun": core.DryRun()})
}
