package api

import (
	"errors"

	"github.com/Chemotion/chemOrc/engine/signin"
	"github.com/gomarten/marten"
)

// oidcFailure answers an error of the OpenID Connect setup: 400 for what the
// user can change, 500 for the rest. The client secret is in no answer.
func oidcFailure(c *marten.Ctx, err error) error {
	if errors.Is(err, signin.ErrOIDCSetup) {
		return c.BadRequest(err.Error())
	}
	return c.ServerError(err.Error())
}

func handleGetOIDC(c *marten.Ctx) error {
	guide, err := signin.OIDCSetup()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(guide)
}

// oidcRequest is the sign-in to set. The secret comes only in the body of
// this request; empty keeps the stored one. Switching it on is what setting
// it means: the sign-in is switched off with its own request.
type oidcRequest struct {
	Label    string `json:"label"`
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	Secret   string `json:"secret"`
}

// handleOIDCSignIn changes the ELN's own setting; the dashboard offers the
// restart it needs.
func handleOIDCSignIn(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req oidcRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	changed, err := signin.SetELNOIDC(name, signin.ELNOIDC{Enable: true, Label: req.Label, Issuer: req.Issuer, ClientID: req.ClientID}, req.Secret)
	if err != nil {
		return oidcFailure(c, err)
	}
	return c.OK(marten.M{"changed": changed})
}

func handleOIDCDisable(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	changed, err := signin.DisableELNOIDC(name)
	if err != nil {
		return oidcFailure(c, err)
	}
	return c.OK(marten.M{"changed": changed})
}

func handleOIDCTest(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	checks, err := signin.CheckOIDC(name)
	if err != nil {
		return oidcFailure(c, err)
	}
	return c.OK(marten.M{"checks": checks})
}
