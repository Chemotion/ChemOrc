package api

import (
	"fmt"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/gomarten/marten"
)

// The dashboard's side of `instance settings privileges`: the privileges of
// the instance (the level, what compose.orc.yml gives which service and what
// compose.override.yml changes about it), and the switch. The restart the CLI offers is
// the dashboard's own (POST /instances/:name/restart), asked for when
// restartNeeded is true.

// privilegesResponse is the state plus what the dashboard needs to offer.
type privilegesResponse struct {
	compose.PrivilegesState
	Changed       bool   `json:"changed"`
	RestartNeeded bool   `json:"restartNeeded"`
	Message       string `json:"message,omitempty"`
}

func handleGetPrivileges(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	state, err := compose.ReadPrivileges(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(privilegesResponse{PrivilegesState: state})
}

func handleSetPrivileges(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Level string `json:"level"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if req.Level != core.PrivilegesMinimal && req.Level != core.PrivilegesStandard {
		return c.BadRequest(fmt.Sprintf("level must be %s or %s", core.PrivilegesMinimal, core.PrivilegesStandard))
	}
	state, changed, err := compose.SetPrivileges(name, req.Level)
	if err != nil {
		return c.ServerError(err.Error())
	}
	status := core.InstanceStatus(name)
	running := core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) == -1
	res := privilegesResponse{PrivilegesState: state, Changed: changed, RestartNeeded: changed && running}
	switch {
	case !changed:
		res.Message = fmt.Sprintf("Privileges are %s already.", req.Level)
	case running:
		res.Message = fmt.Sprintf("Privileges set to %s. Restart the instance so that its services take them.", req.Level)
	default:
		res.Message = fmt.Sprintf("Privileges set to %s; the services take them at the next start.", req.Level)
	}
	return c.OK(res)
}
