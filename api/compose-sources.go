package api

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// handleGetComposeSources: GET /api/system/compose-sources?for=new|upgrade&instance=<name>
// -> engine.ComposeSourceList, the compose sources the CLI menu offers too:
// the built-in file (the default), the other ELN versions this chemOrc
// ships, a not-selectable note when a newer ELN needs a newer chemOrc, and
// a file of the user's own. for=upgrade needs the instance, whose version
// is marked current and below which nothing is offered.
func handleGetComposeSources(c *marten.Ctx) error {
	purpose := c.Query("for")
	switch purpose {
	case "", engine.ComposeForNew:
		return c.OK(engine.ComposeSources(engine.ComposeForNew, ""))
	case engine.ComposeForUpgrade:
		name := c.Query("instance")
		if err := instanceValidate(name); err != nil {
			return c.BadRequest(err.Error())
		}
		return c.OK(engine.ComposeSources(engine.ComposeForUpgrade, instanceELNVersion(name)))
	}
	return c.BadRequest("for must be one of: new, upgrade")
}

// instanceELNVersion is the ELN version of an instance as the upgrade reads
// it: its eln image, else its recorded version.
func instanceELNVersion(name string) string {
	if inst, err := core.GetInstance(name); err == nil {
		if version := core.ElnVersionFromImage(inst.Image); version != "" {
			return version
		}
	}
	return core.GetELNVersion(name)
}
