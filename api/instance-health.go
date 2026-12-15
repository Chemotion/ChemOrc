package api

import (
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// handleGetHealth is the part of `instance check status` that looks at the
// services, the background jobs and the disk of the instance.
func handleGetHealth(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	health, err := engine.ReadInstanceHealth(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(health)
}
