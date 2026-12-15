package api

import (
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

func handleResetInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return streamVirtualizerAction(c, name, func() error {
		return engine.ResetInstance(name)
	})
}
