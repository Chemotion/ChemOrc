package api

import (
	"errors"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

// handleGetAddresses is `chemOrc system check addresses`: every internet
// address that the ELN, its services, the users' browsers, chemOrc and Docker
// contact. Contacts nothing.
func handleGetAddresses(c *marten.Ctx) error {
	return c.OK(marten.M{"addresses": engine.OutgoingAddresses(), "airgapped": core.Airgapped()})
}

type addressTestRequest struct {
	Instance string `json:"instance"`
}

// handleTestAddresses is `chemOrc system check addresses --test`: each
// address is tried once (the ELN's from inside the instance's containers).
// It answers with the table, a result per address, and one summary line.
func handleTestAddresses(c *marten.Ctx) error {
	var req addressTestRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := instanceValidate(req.Instance); err != nil {
		return c.BadRequest(err.Error())
	}
	rows, err := engine.TestOutgoingAddresses(req.Instance)
	if errors.Is(err, engine.ErrAddressTestAirgapped) {
		return c.BadRequest(err.Error())
	}
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"addresses": rows, "summary": engine.AddressSummary(rows)})
}
