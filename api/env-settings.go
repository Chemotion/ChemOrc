package api

import (
	"errors"
	"net/http"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/gomarten/marten"
)

// envSettingsRequest are values for settings of .env, by the variable's name.
// They can hold passwords: they are never written to a log or an answer.
type envSettingsRequest struct {
	Values map[string]string `json:"values"`
	To     string            `json:"to"` // the address of a test e-mail
}

func handleGetEnvSettings(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	settings, err := config.GetEnvSettings(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(settings)
}

// handleSetEnvSettings answers like handleSetStructuredConfig (the dashboard
// offers the restart), with the settings as they are now.
func handleSetEnvSettings(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req envSettingsRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	wasRunning := core.InstanceStatus(name) == core.StatusUp
	changed, err := config.SetEnvSettings(name, req.Values)
	if errors.Is(err, config.ErrEnvSetting) {
		return c.BadRequest(err.Error())
	}
	if err != nil {
		return c.ServerError(err.Error())
	}
	settings, err := config.GetEnvSettings(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"changed": changed, "wasRunning": wasRunning, "settings": settings})
}

func handleTestMail(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req envSettingsRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	switch err := engine.SendTestMail(name, req.To, req.Values); {
	case errors.Is(err, config.ErrEnvSetting):
		return c.BadRequest(err.Error())
	case errors.Is(err, engine.ErrTestMail):
		return c.JSON(http.StatusUnprocessableEntity, marten.M{"error": err.Error()})
	case err != nil:
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"message": "The mail server accepted the e-mail to " + req.To + ". Look whether it arrives, in the spam folder too."})
}
