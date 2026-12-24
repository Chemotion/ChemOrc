package api

import (
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

func handleStartInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	if refused, err := retiredGuard(c, name); refused {
		return err
	}
	return streamVirtualizerAction(c, name, func() error {
		if err := engine.InstanceStart(name); err != nil {
			return err
		}
		afterStartFromDashboard(name) // the ELN answers now
		return nil
	})
}

func handleStopInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return streamVirtualizerAction(c, name, func() error {
		return engine.InstanceStop(name)
	})
}

func handleRestartInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	if refused, err := retiredGuard(c, name); refused {
		return err
	}
	return streamVirtualizerAction(c, name, func() error {
		if err := engine.InstanceRestart(name); err != nil {
			return err
		}
		afterStartFromDashboard(name) // the ELN answers now
		return nil
	})
}
