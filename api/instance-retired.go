package api

import (
	"net/http"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// retiredGuard refuses (409, with the reason) to turn a retired instance on
// unless the dashboard confirmed it (?forceRetired=true); refused says
// whether it answered the request.
func retiredGuard(c *marten.Ctx, name string) (refused bool, err error) {
	r := core.InstanceRetired(name)
	if r == nil || c.QueryBool("forceRetired") {
		return false, nil
	}
	return true, c.JSON(http.StatusConflict, marten.M{
		"error":   name + " is retired: " + r.ReplacedBy + " replaced it on " + r.Since + " and has its address and port. Turn it on only to look at it, and remove it when it is no longer needed.",
		"retired": r,
	})
}

// handleListRetired lists the retired instances with the space removing
// them frees (the dashboard's cleanup view suggests removing them).
func handleListRetired(c *marten.Ctx) error {
	list := engine.ListRetiredCandidates()
	if list == nil {
		list = []engine.RetiredCandidate{}
	}
	return c.OK(list)
}
