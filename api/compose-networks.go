package api

import (
	"fmt"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/gomarten/marten"
)

// The dashboard's side of `instance settings networks`: the instance's
// networks (shared or per-link) and the switch. The restart the CLI offers
// is the dashboard's own (POST /instances/:name/restart), asked for when
// restartNeeded is true.

// networksResponse is the setting plus what the dashboard needs to offer.
type networksResponse struct {
	Mode          string `json:"mode"`
	Changed       bool   `json:"changed"`
	RestartNeeded bool   `json:"restartNeeded"`
	Message       string `json:"message,omitempty"`
}

func handleGetNetworks(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(networksResponse{Mode: core.InstanceNetworks(name)})
}

func handleSetNetworks(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Mode string `json:"mode"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if req.Mode != core.NetworksShared && req.Mode != core.NetworksPerLink {
		return c.BadRequest(fmt.Sprintf("mode must be %s or %s", core.NetworksShared, core.NetworksPerLink))
	}
	changed, err := compose.SetNetworks(name, req.Mode)
	if err != nil {
		return c.ServerError(err.Error())
	}
	status := core.InstanceStatus(name)
	running := core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1
	res := networksResponse{Mode: core.InstanceNetworks(name), Changed: changed, RestartNeeded: changed && running}
	switch {
	case !changed:
		res.Message = fmt.Sprintf("The networks are %s already.", req.Mode)
	case running:
		res.Message = fmt.Sprintf("Networks set to %s. Restart the instance so that its services join them.", req.Mode)
	default:
		res.Message = fmt.Sprintf("Networks set to %s; the services join them at the next start.", req.Mode)
	}
	return c.OK(res)
}
