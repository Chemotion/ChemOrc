package api

import (
	"fmt"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/gomarten/marten"
)

// The dashboard's side of `system maintain parcel` (the request is in
// parcel-request.go). A parcel is several gigabytes, so the routes take a
// path on this machine (as a restore's keyFile does) rather than an upload:
// a parcel is built on a connected machine, carried to the air-gapped host
// and put where chemOrc can read it. Each route streams the work and ends
// with the status line, like the other long operations.

// parcelFile checks that path names an existing file; the refusal is the
// 400 answer.
func parcelFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return fmt.Errorf("name the parcel file on this machine (path)")
	}
	if !core.ExistingFile(path) {
		return fmt.Errorf("%s is not a file on this machine", path)
	}
	return nil
}

// handleSuggestParcel: GET /api/system/parcel/suggest?request=<path> or
// ?instance=<name> is the file name to offer for a parcel: {"name", "path"}.
// For a request file the instance, target version and platform are read from
// it and path is in the request's folder; for an instance they are its own
// (path is empty: no folder is known).
func handleSuggestParcel(c *marten.Ctx) error {
	request, instance := c.Query("request"), c.Query("instance")
	if (request == "") == (instance == "") {
		return c.BadRequest("give either request (the path of a parcel request) or instance")
	}
	if request != "" {
		if err := parcelFile(request); err != nil {
			return c.BadRequest("cannot use the parcel request: " + err.Error())
		}
		name, path, err := parcel.SuggestParcelForRequest(request, time.Now())
		if err != nil {
			return c.BadRequest(err.Error())
		}
		return c.OK(marten.M{"name": name, "path": path})
	}
	if err := instanceValidate(instance); err != nil {
		return c.BadRequest(err.Error())
	}
	name, err := parcel.SuggestParcelForInstance(instance, time.Now())
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(marten.M{"name": name, "path": ""})
}

// handleLoadParcel: POST /api/system/parcel/load {"path"} is `parcel load`:
// the images of the parcel are loaded, no instance is created or upgraded.
func handleLoadParcel(c *marten.Ctx) error {
	var req struct {
		Path string `json:"path"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if err := parcelFile(req.Path); err != nil {
		return c.BadRequest(err.Error())
	}
	message := "Loaded the images of the parcel"
	return streamVirtualizerActionResult(c, core.ParcelOperationName, func() (string, error) {
		images, err := engine.LoadParcel(req.Path)
		if err != nil {
			return "", err
		}
		if len(images) > 0 {
			return message + ": " + strings.Join(images, ", "), nil
		}
		return message, nil
	})
}

// handleImportParcel: POST /api/system/parcel/import {"path", "name",
// "address"} is `parcel import`: a new instance from the parcel.
func handleImportParcel(c *marten.Ctx) error {
	var req struct {
		Path    string `json:"path"`
		Name    string `json:"name"`
		Address string `json:"address"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if err := parcelFile(req.Path); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := newInstanceNameValidate(req.Name); err != nil {
		return c.BadRequest("name is invalid: " + err.Error())
	}
	if req.Address == "" {
		req.Address = core.AddressDefault
	}
	if err := core.AddressValidate(req.Address); err != nil {
		return c.BadRequest("address is invalid: " + err.Error())
	}
	details := map[string]string{
		"givenName":     req.Name,
		"name":          fmt.Sprintf("%s-%s", req.Name, core.GetNewUniqueID()),
		"accessAddress": req.Address,
	}
	return streamVirtualizerActionResult(c, details["name"], func() (string, error) {
		if err := engine.ImportParcel(req.Path, details); err != nil {
			return "", err
		}
		return fmt.Sprintf("Created the instance %s from the parcel; once switched on, it is at %s", req.Name, req.Address), nil
	})
}

// handleUpgradeFromParcel: POST /api/instances/:name/parcel/upgrade
// {"path", "startAfter"} is `parcel upgrade`: the instance is upgraded with
// the images of the parcel; no network is used. A running instance is turned
// off once the parcel is verified and loaded, and started again if startAfter.
func handleUpgradeFromParcel(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Path       string `json:"path"`
		StartAfter bool   `json:"startAfter"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if err := parcelFile(req.Path); err != nil {
		return c.BadRequest(err.Error())
	}
	return streamVirtualizerActionResult(c, name, func() (string, error) {
		_, shutDown := engine.InstanceShutDownStatus(name)
		if err := engine.UpgradeFromParcel(req.Path, name); err != nil {
			return "", err
		}
		started := req.StartAfter && !core.DryRun()
		if started {
			engine.InstanceStart(name)
		}
		return parcelUpgradeResult(name, !shutDown, started), nil
	})
}

// parcelUpgradeResult is the message of a parcel upgrade: whether the
// instance had to be turned off and whether it was started again.
func parcelUpgradeResult(name string, wasRunning, started bool) string {
	msg := fmt.Sprintf("Upgraded %s from the parcel", name)
	switch {
	case wasRunning && started:
		msg += "; it was turned off for the upgrade, and started again"
	case wasRunning:
		msg += "; it was turned off for the upgrade"
	case started:
		msg += ", and started it again"
	}
	return msg
}

// handleExportParcel: POST /api/system/parcel/export {"request" | "use",
// "platform", "out", "format"} is `parcel export`, for a network-connected machine:
// from the parcel request an air-gapped host wrote, or from a compose
// file or version spec. The parcel and its checksum are written to out.
func handleExportParcel(c *marten.Ctx) error {
	var req struct {
		Request  string `json:"request"`
		Use      string `json:"use"`
		Platform string `json:"platform"`
		Out      string `json:"out"`
		Format   string `json:"format"` // "" goes by the name of out
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if strings.TrimSpace(req.Out) == "" {
		return c.BadRequest("name the parcel file to write (out)")
	}
	if req.Request != "" {
		if req.Use != "" || req.Platform != "" {
			return c.BadRequest("a parcel request names the images and the platform; it can't be combined with use or platform")
		}
		if err := parcelFile(req.Request); err != nil {
			return c.BadRequest("cannot use the parcel request: " + err.Error())
		}
	} else if req.Use == "" {
		req.Use = core.ComposeEmbedded
	}
	return streamVirtualizerActionResult(c, core.ParcelOperationName, func() (string, error) {
		var err error
		if req.Request != "" {
			err = parcel.ExportRequestParcel(req.Request, req.Out, req.Format)
		} else {
			err = parcel.ExportParcel(req.Use, req.Out, req.Platform, req.Format)
		}
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Parcel written to %s, its checksum to %s%s", req.Out, req.Out, core.ParcelChecksumSuffix), nil
	})
}

// handleExportImageParcel: POST /api/system/parcel/image {"image",
// "platform", "out", "format"} is `parcel image`: a parcel of one image, e.g. another
// version of a service.
func handleExportImageParcel(c *marten.Ctx) error {
	var req struct {
		Image    string `json:"image"`
		Platform string `json:"platform"`
		Out      string `json:"out"`
		Format   string `json:"format"` // "" goes by the name of out
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if err := core.TextValidate(req.Image); err != nil || strings.HasPrefix(req.Image, "-") {
		return c.BadRequest("name the image (image), e.g. complat/chemotion:spectra-4.0.1")
	}
	if strings.TrimSpace(req.Out) == "" {
		return c.BadRequest("name the parcel file to write (out)")
	}
	return streamVirtualizerActionResult(c, core.ParcelOperationName, func() (string, error) {
		if err := parcel.ExportImageParcel(req.Image, req.Out, req.Platform, req.Format); err != nil {
			return "", err
		}
		return fmt.Sprintf("Parcel of %s written to %s, its checksum to %s%s", req.Image, req.Out, req.Out, core.ParcelChecksumSuffix), nil
	})
}
