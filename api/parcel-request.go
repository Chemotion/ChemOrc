package api

import (
	"net/http"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/gomarten/marten"
)

// The dashboard's side of `system maintain parcel request`: an air-gapped
// host's dashboard (often reached over an SSH tunnel) hands the request
// file to the browser, which carries it to a connected machine. Nothing is
// written on the host; reading the instance and the engine's platform only.

// parcelTarget is an ELN version a parcel request can name; upgrade says
// it is this chemOrc's own (for `parcel upgrade`), else it is the version
// the instance runs now (for `parcel load`).
type parcelTarget struct {
	Version string `json:"version"`
	Upgrade bool   `json:"upgrade"`
}

// handleParcelRequestTargets lists the ELN versions a parcel request for
// the instance can name, the default first: {"targets": [{version,
// upgrade}]}.
func handleParcelRequestTargets(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	targets := []parcelTarget{}
	for _, version := range parcel.RequestTargetsFor(name) {
		targets = append(targets, parcelTarget{Version: version, Upgrade: version == core.LatestForThisCLIRelease})
	}
	return c.OK(marten.M{"targets": targets})
}

// handleParcelRequest answers the parcel request of an instance as a file
// download (<instance>.parcel-request.yml), for the ELN version in the
// eln_version query parameter (default: the first of the targets), and the
// format of the parcel in format (default: the exporting side's choice).
func handleParcelRequest(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	req, err := parcel.BuildParcelRequest(name, c.Query("eln_version"), c.Query("format"))
	if err != nil {
		return c.BadRequest(err.Error())
	}
	content, err := parcel.MarshalParcelRequest(req)
	if err != nil {
		return c.ServerError(err.Error())
	}
	core.ZLog.Info().Str("instance", name).Str("eln_version", req.TargetElnVersion).Str("platform", req.Platform).Int("services", len(req.Services)).
		Msg("Handed out a parcel request to the dashboard")
	c.Writer.Header().Set("Content-Type", "application/yaml")
	c.Writer.Header().Set("Content-Disposition", "attachment; filename="+name+core.ParcelRequestSuffix)
	c.Writer.WriteHeader(http.StatusOK)
	_, err = c.Writer.Write(content)
	return err
}
