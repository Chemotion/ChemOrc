package api

import (
	"fmt"

	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

func handleDuplicateInstance(c *marten.Ctx) error {
	defer backup.GivenForRequest()() // the files it is given are for it only
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		DuplicateName   string `json:"duplicateName"`
		IncludeExternal *bool  `json:"includeExternal,omitempty"`
		// KeyFile: as for handleRestoreInstance
		KeyFile string `json:"keyFile"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if req.DuplicateName == "" {
		return c.BadRequest("duplicateName is required")
	}
	if err := newInstanceNameValidate(req.DuplicateName); err != nil {
		return c.BadRequest(fmt.Sprintf("duplicateName is invalid: %s", err.Error()))
	}
	includeExternal := req.IncludeExternal == nil || *req.IncludeExternal
	if err := useRequestKeyFile(req.KeyFile); err != nil {
		return c.BadRequest(err.Error())
	}

	if err := engine.InstanceDuplicate(name, req.DuplicateName, includeExternal); err != nil {
		return restoreError(c, err)
	}

	return c.OK(marten.M{
		"status":  "success",
		"message": "Instance duplicated successfully.",
	})
}
