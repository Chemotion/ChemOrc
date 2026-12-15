package api

import (
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// The dashboard's side of `instance settings address`: the address the
// instance is reached at, and the change. The restart the CLI offers is the
// dashboard's own (POST /instances/:name/restart), asked for when
// restartNeeded is true.

// addressResponse is the address plus what the dashboard needs to offer.
type addressResponse struct {
	Address       string `json:"address"`
	PublicURL     string `json:"publicUrl,omitempty"`
	Changed       bool   `json:"changed"`
	RestartNeeded bool   `json:"restartNeeded"`
	Message       string `json:"message,omitempty"`
}

func handleGetAddress(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	inst, err := core.GetInstance(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(addressResponse{Address: inst.AccessAddress})
}

func handleSetAddress(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Address string `json:"address"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	address := strings.TrimSpace(req.Address)
	if err := core.AddressValidate(address); err != nil {
		return c.BadRequest("invalid address: " + err.Error())
	}
	before, err := core.GetInstance(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	accessAddress, publicURL, err := engine.InstanceSetAddress(name, address)
	if err != nil {
		return c.ServerError(err.Error())
	}
	dry := core.DryRun()
	changed := accessAddress != before.AccessAddress && !dry
	status := core.InstanceStatus(name)
	running := core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1
	res := addressResponse{Address: accessAddress, PublicURL: publicURL, Changed: changed, RestartNeeded: changed && running}
	switch {
	case dry:
		res.Message = fmt.Sprintf("[DRY-RUN] the address would be %s.", accessAddress)
	case !changed:
		res.Message = fmt.Sprintf("The address is %s already.", accessAddress)
	case running:
		res.Message = fmt.Sprintf("Address set to %s. Restart the instance so that it uses it.", accessAddress)
	default:
		res.Message = fmt.Sprintf("Address set to %s; the instance uses it from its next start.", accessAddress)
	}
	if warning := core.PlainHTTPWarningFor(accessAddress); warning != "" && !dry {
		res.Message += " " + warning
	}
	core.ZLog.Info().Str("instance", name).Str("decision", "address").Str("choice", accessAddress).Str("reason", "dashboard").
		Bool("restart_needed", res.RestartNeeded).Msg("The address was changed in the dashboard.")
	return c.OK(res)
}
