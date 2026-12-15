package api

import (
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

func handlePingInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(marten.M{
		"ping": engine.InstancePing(name),
	})
}
