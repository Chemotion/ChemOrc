package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/Chemotion/chemOrc/engine/signin"
	"github.com/gomarten/marten"
)

// idpRequest names an IdP's metadata: its address, or the content of a file.
type idpRequest struct {
	Source  string `json:"source"`
	Content string `json:"content"`
	// Contact: the address the error pages name; absent keeps the stored one.
	Contact *string `json:"contact"`
	// KeyBits: the RSA size of a new service provider key; 0 (absent) keeps
	// the stored size. Only for chemOrc's own Apache.
	KeyBits int `json:"keyBits"`
}

// bindIdp reads an idpRequest; a federation's file is refused by its size
// before all of it is read into memory.
func bindIdp(c *marten.Ctx) (req idpRequest, err error) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, core.APIIdpBodyMaxBytes))
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		return req, proxy.ErrIdpTooLarge
	}
	if err != nil || json.Unmarshal(body, &req) != nil {
		return req, errors.New("the request is not valid JSON")
	}
	if len(req.Content) > core.IdpMetadataMaxBytes {
		return req, proxy.ErrIdpTooLarge
	}
	if (req.Source == "") == (req.Content == "") {
		return req, errors.New("give either the address of the IdP's metadata or the content of its file")
	}
	return req, nil
}

// shibbolethFailure answers an error of the Shibboleth setup: 400 for what
// the user can change, 500 for the rest.
func shibbolethFailure(c *marten.Ctx, err error) error {
	if errors.Is(err, signin.ErrShibbolethSetup) || errors.Is(err, proxy.ErrIdpMetadata) || errors.Is(err, proxy.ErrShibbolethAirgapped) {
		return c.BadRequest(err.Error())
	}
	return c.ServerError(err.Error())
}

func handleGetShibboleth(c *marten.Ctx) error {
	guide, err := signin.ShibbolethSetup()
	if err != nil {
		return c.ServerError(err.Error())
	}
	// help and choices of the form, as the command line has them
	return c.OK(struct {
		signin.ShibbolethGuide
		ContactHelp    string `json:"contactHelp"`
		KeyBitsDefault int    `json:"keyBitsDefault"`
		KeyBitsAllowed []int  `json:"keyBitsAllowed"`
	}{guide, proxy.ShibbolethContactHelp, core.ShibbolethSPKeyBits, core.ShibbolethSPKeyBitsAllowed})
}

// handleShibbolethApache: restartInstances are the running instances whose
// port opens differently after a restart.
func handleShibbolethApache(c *marten.Ctx) error {
	var req struct {
		Apache    string `json:"apache"`
		Elsewhere bool   `json:"elsewhere"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	restart, err := signin.ChooseShibbolethApache(req.Apache, req.Elsewhere)
	if err != nil {
		return shibbolethFailure(c, err)
	}
	return c.OK(marten.M{"restartInstances": append([]string{}, restart...)})
}

func handleShibbolethOff(c *marten.Ctx) error {
	stillOn, err := signin.DisableShibboleth()
	if err != nil {
		return shibbolethFailure(c, err)
	}
	return c.OK(marten.M{"stillOn": append([]string{}, stillOn...)})
}

func handleCheckIdp(c *marten.Ctx) error {
	req, err := bindIdp(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	var report proxy.IdpReport
	if req.Content != "" {
		report, err = proxy.CheckIdpMetadataContent([]byte(req.Content))
	} else {
		report, err = proxy.CheckIdpMetadata(req.Source)
	}
	if err != nil {
		return shibbolethFailure(c, err)
	}
	return c.OK(report)
}

func handleSetIdp(c *marten.Ctx) error {
	req, err := bindIdp(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	oldType, report, err := signin.EnableShibboleth(req.Source, []byte(req.Content), req.Contact, req.KeyBits)
	if err != nil {
		return shibbolethFailure(c, err)
	}
	// restartInstances: as in the answer of proxy/configure
	restartInstances := proxy.InstancesToRestart(oldType)
	if restartInstances == nil {
		restartInstances = []string{}
	}
	return c.OK(marten.M{"idp": report, "restartInstances": restartInstances})
}

func handleGetSPMetadata(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	content, err := signin.ShibbolethSPMetadata(name)
	if err != nil {
		return shibbolethFailure(c, err)
	}
	c.Writer.Header().Set("Content-Type", "application/samlmetadata+xml")
	c.Writer.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": signin.ShibbolethSPMetadataFilename(name)}))
	_, err = c.Writer.Write(content)
	return err
}

func handleShibbolethRegistration(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		State string `json:"state"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	if err := signin.SetShibbolethRegistration(name, req.State); err != nil {
		return shibbolethFailure(c, err)
	}
	return c.OK(marten.M{"status": "success"})
}

// handleShibbolethSignIn changes the ELN's own setting; the dashboard offers
// the restart it needs.
func handleShibbolethSignIn(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req signin.ELNShibboleth
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	changed, err := signin.SetELNShibboleth(name, req)
	if err != nil {
		return shibbolethFailure(c, err)
	}
	return c.OK(marten.M{"changed": changed})
}

func handleShibbolethAppID(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		AppID string `json:"appId"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	if err := signin.ChangeShibbolethAppID(name, req.AppID); err != nil {
		return shibbolethFailure(c, err)
	}
	return c.OK(marten.M{"status": "success"})
}

func handleCheckShibboleth(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceUpValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	checks, err := signin.CheckShibboleth(name)
	if err != nil {
		return shibbolethFailure(c, err)
	}
	return c.OK(marten.M{"checks": checks})
}
