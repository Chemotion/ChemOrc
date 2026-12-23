package api

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// handleCheckAddress is POST /api/system/address-check {address}: whether
// the web address is one an instance may have, as the CLI's prompts check it
// (core.AddressValidate). It answers {ok, reason}; reason is the refusal, ""
// when ok. Always 200: a wrong address is the answer, not an error. Stores
// nothing.
func handleCheckAddress(c *marten.Ctx) error {
	var req struct {
		Address string `json:"address"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body")
	}
	if err := core.AddressValidate(req.Address); err != nil {
		return c.OK(marten.M{"ok": false, "reason": err.Error()})
	}
	// publicHost: a host name the reverse proxy can route (not this
	// machine's own), for the new-instance form's proxy switch
	return c.OK(marten.M{"ok": true, "reason": "", "publicHost": core.IsPublicHost(core.GetHost(req.Address))})
}
