package api

import (
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/gomarten/marten"
)

// The dashboard's side of `system maintain parcel` (the request is in
// parcel-request.go). A parcel is several gigabytes, so the routes that use
// one take a path on this machine (as a restore's keyFile does) rather than
// an upload: a parcel is carried to the air-gapped host and put where chemOrc
// can read it. A parcel built here is downloaded (parcel-download.go). Each
// route streams the work and ends with the status line, like the other long
// operations.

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
	if req.StartAfter {
		if refused, err := retiredGuard(c, name); refused {
			return err
		}
	}
	return streamVirtualizerActionResult(c, name, func() (string, error) {
		_, shutDown := engine.InstanceShutDownStatus(name)
		if err := engine.UpgradeFromParcel(req.Path, name); err != nil {
			return "", err
		}
		started := req.StartAfter && !core.DryRun()
		if started {
			if err := engine.InstanceStart(name); err != nil {
				return "", err
			}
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

// exportRequest is what the export routes take.
type exportRequest struct {
	Request string `json:"request"`
	// RequestContent is a parcel request's content, for one that is no file
	// on this machine; nil when none is sent.
	RequestContent *string `json:"requestContent"`
	Use            string  `json:"use"`
	Image          string  `json:"image"`
	Platform       string  `json:"platform"`
	Out            string  `json:"out"`
	Format         string  `json:"format"` // "" goes by the name of out
}

// handleExportParcel: POST /api/system/parcel/export {"request" |
// "requestContent" | "use", "platform", "out", "format"} is `parcel export`,
// for a network-connected machine: from the parcel request an air-gapped host
// wrote (its path or its content), or from a compose file or version spec.
// With out, the parcel and its checksum are written there; without it, the
// parcel is prepared for download (handleDownloadParcel).
func handleExportParcel(c *marten.Ctx) error {
	var req exportRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	fromRequest := req.Request != "" || req.RequestContent != nil
	switch {
	case req.Request != "" && req.RequestContent != nil:
		return c.BadRequest("give the parcel request as content (requestContent) or as a file (request), not both")
	case fromRequest && (req.Use != "" || req.Platform != ""):
		return c.BadRequest("a parcel request names the images and the platform; it can't be combined with use or platform")
	case req.RequestContent != nil && len(*req.RequestContent) > core.ParcelRequestMaxBytes:
		return c.BadRequest("the parcel request is too large to be one (" + core.HumanBytes(uint64(len(*req.RequestContent))) + ")")
	case req.Request != "":
		if err := parcelFile(req.Request); err != nil {
			return c.BadRequest("cannot use the parcel request: " + err.Error())
		}
	case !fromRequest && req.Use == "":
		req.Use = core.ComposeEmbedded
	}

	// sent is the request that came as content
	sent := func() (parcel.ParcelRequest, error) {
		return parcel.ParseParcelRequest([]byte(*req.RequestContent), "")
	}
	const sentFrom = "sent to the dashboard"
	if strings.TrimSpace(req.Out) == "" {
		return streamParcelDownload(c, func() (*parcel.Prepared, error) {
			beforeSave := func() { dropParcels("another parcel is being prepared") }
			if !fromRequest {
				return parcel.PrepareParcel(req.Use, req.Platform, req.Format, beforeSave)
			}
			read, source := func() (parcel.ParcelRequest, error) { return parcel.ReadParcelRequest(req.Request) }, req.Request
			if req.RequestContent != nil {
				read, source = sent, sentFrom
			}
			parsed, err := read()
			if err != nil {
				return nil, err
			}
			return parcel.PrepareRequestParcel(parsed, source, req.Format, beforeSave)
		})
	}
	return streamVirtualizerActionResult(c, core.ParcelOperationName, func() (string, error) {
		var err error
		switch {
		case req.RequestContent != nil:
			var parsed parcel.ParcelRequest
			if parsed, err = sent(); err == nil {
				err = parcel.ExportSentRequestParcel(parsed, sentFrom, req.Out, req.Format)
			}
		case req.Request != "":
			err = parcel.ExportRequestParcel(req.Request, req.Out, req.Format)
		default:
			err = parcel.ExportParcel(req.Use, req.Out, req.Platform, req.Format)
		}
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("Parcel written to %s, its checksum to %s%s", req.Out, req.Out, core.ParcelChecksumSuffix), nil
	})
}

// handleExportImageParcel: POST /api/system/parcel/image {"image",
// "platform", "out", "format"} is `parcel image`: a parcel of one image, e.g.
// another version of a service. out is as for the export.
func handleExportImageParcel(c *marten.Ctx) error {
	var req exportRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if err := core.TextValidate(req.Image); err != nil || strings.HasPrefix(req.Image, "-") {
		return c.BadRequest("name the image (image), e.g. complat/chemotion:spectra-4.0.1")
	}
	if strings.TrimSpace(req.Out) == "" {
		return streamParcelDownload(c, func() (*parcel.Prepared, error) {
			return parcel.PrepareImageParcel(req.Image, req.Platform, req.Format, func() { dropParcels("another parcel is being prepared") })
		})
	}
	return streamVirtualizerActionResult(c, core.ParcelOperationName, func() (string, error) {
		if err := parcel.ExportImageParcel(req.Image, req.Out, req.Platform, req.Format); err != nil {
			return "", err
		}
		return fmt.Sprintf("Parcel of %s written to %s, its checksum to %s%s", req.Image, req.Out, req.Out, core.ParcelChecksumSuffix), nil
	})
}

// streamParcelDownload streams the preparation of a parcel and keeps it for
// download; the status line names it: {"download": {"id", "name",
// "keptMinutes"}}. A dry run prepares nothing.
func streamParcelDownload(c *marten.Ctx, prepare func() (*parcel.Prepared, error)) error {
	return streamVirtualizerActionData(c, core.ParcelOperationName, func() (string, map[string]any, error) {
		p, err := prepare()
		if err != nil {
			return "", nil, err
		}
		if p == nil {
			return "[DRY-RUN] would build the parcel for download", nil, nil
		}
		id, err := keepParcel(p)
		if err != nil {
			return "", nil, err
		}
		download := map[string]any{"id": id, "name": p.Name, "keptMinutes": int(core.ParcelDownloadKept.Minutes())}
		return "Built the parcel " + p.Name, map[string]any{"download": download}, nil
	})
}
