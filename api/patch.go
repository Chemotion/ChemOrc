package api

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/gomarten/marten"
)

// Patching wraps the eln image's `chemotion patch` (see engine/patch/patch.go).
// Every change answers with the image's output and whether eln runs, so the
// dashboard can offer the restart that makes the change take effect.

// maxPatchUpload bounds an upload of patch files (format-patch files are text).
const maxPatchUpload = 16 << 20

// patchError answers an image without `chemotion patch` with 409 (the
// request is fine, the instance can't do it), a change that needs the
// admin's agreement with 409 and what to agree to (the dashboard asks and
// sends the request again), and anything else with 500.
func patchError(c *marten.Ctx, err error) error {
	if errors.Is(err, patch.ErrPatchUnsupported) {
		return c.JSON(http.StatusConflict, marten.M{"error": err.Error(), "unsupported": true})
	}
	if confirm, ok := errors.AsType[*patch.ConfirmationNeeded](err); ok {
		return c.JSON(http.StatusConflict, marten.M{"error": err.Error(), "confirm": []*patch.ConfirmationNeeded{confirm}})
	}
	return c.ServerError(err.Error())
}

// patchChangeDone is the answer to a successful add/revert/reset.
func patchChangeDone(c *marten.Ctx, name, message, output string) error {
	running, err := patch.ELNRunning(name)
	if err != nil {
		core.ZBoth.Debug().Err(err).Msgf("could not tell whether eln of %s runs", name)
	}
	return c.OK(marten.M{"message": message, "output": output, "running": running})
}

// GET /api/instances/:name/patches
func handleListPatches(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	list, err := patch.ListPatches(name)
	if err != nil {
		if errors.Is(err, patch.ErrPatchUnsupported) {
			return c.OK(marten.M{"supported": false, "error": err.Error(), "patches": []patch.PatchEntry{}})
		}
		return c.ServerError(err.Error())
	}
	running, err := patch.ELNRunning(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	patch.SyncLocalTrace(name, list)
	return c.OK(marten.M{
		"supported": true,
		"release":   list.Release,
		"patches":   list.Patches,
		"running":   running,
		"airgapped": core.Airgapped(),
		// the feed patches among them (by sha), as the cached index knows them
		"feed": feedMarks(list),
		// the local patches chemOrc keeps a trace of
		"localPatches": localPatchesOrEmpty(name),
	})
}

// feedMark is what the list shows next to a recognised feed patch.
type feedMark struct {
	ID       string `json:"id"`
	Version  int    `json:"version"`
	Severity string `json:"severity,omitempty"`
}

// feedMarks are the entries of list whose subject names a feed patch,
// with the severity the cached index gives.
func feedMarks(list patch.PatchList) map[string]feedMark {
	marks := map[string]feedMark{}
	fi := patch.FeedIndexCached()
	for _, p := range list.Patches {
		id, v, ok := patch.ParseFeedSubject(p.Subject)
		if !ok {
			continue
		}
		m := feedMark{ID: id, Version: v}
		if fi != nil {
			if e := fi.Lookup(id); e != nil {
				m.Severity = e.Severity
			}
		}
		marks[p.SHA] = m
	}
	return marks
}

func localPatchesOrEmpty(name string) []patch.LocalPatch {
	if l := patch.LocalPatches(name); l != nil {
		return l
	}
	return []patch.LocalPatch{}
}

type addPatchRequest struct {
	Path    string   `json:"path"`    // a file or folder on the host
	RepoURL string   `json:"repoUrl"` // with Shas: commits of a repository
	Shas    []string `json:"shas"`
	// the admin made sure the local patch fits with the instance's feed
	// patches (`--local-patches-checked`)
	LocalPatchesChecked bool `json:"localPatchesChecked"`
}

// POST /api/instances/:name/patches/add — JSON (addPatchRequest), or
// multipart form with one or more "files" (format-patch files uploaded from
// the browser).
func handleAddPatch(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var (
		output string
		err    error
	)
	if strings.HasPrefix(c.Request.Header.Get("Content-Type"), "multipart/form-data") {
		dir, target, errUp := savePatchUploads(c)
		if errUp != nil {
			return c.BadRequest(errUp.Error())
		}
		defer os.RemoveAll(dir)
		output, err = patch.AddPatchFromPath(name, target, c.Request.FormValue("localPatchesChecked") == "true")
	} else {
		var req addPatchRequest
		if errBind := c.Bind(&req); errBind != nil {
			return c.BadRequest("invalid request: " + errBind.Error())
		}
		switch {
		case req.Path != "" && req.RepoURL == "":
			output, err = patch.AddPatchFromPath(name, req.Path, req.LocalPatchesChecked)
		case req.RepoURL != "" && req.Path == "":
			output, err = patch.AddPatchFromRepo(name, req.RepoURL, req.Shas, req.LocalPatchesChecked)
		default:
			return c.BadRequest("give either path, or repoUrl with shas")
		}
	}
	if err != nil {
		return patchError(c, err)
	}
	return patchChangeDone(c, name, "Patches added.", output)
}

// savePatchUploads writes the uploaded files to a new temporary folder and
// returns it, and what to add: the file itself for a single upload, the
// folder for several (which then must all be *.patch, the files the image
// takes from a folder).
func savePatchUploads(c *marten.Ctx) (dir, target string, err error) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxPatchUpload)
	if err := c.Request.ParseMultipartForm(maxPatchUpload); err != nil {
		return "", "", errors.New("could not read the uploaded files: " + err.Error())
	}
	defer func() { _ = c.Request.MultipartForm.RemoveAll() }()
	headers := c.Request.MultipartForm.File["files"]
	if len(headers) == 0 {
		return "", "", errors.New("no files uploaded (form field \"files\")")
	}
	dir, err = os.MkdirTemp("", "chemorc-patches-*")
	if err != nil {
		return "", "", err
	}
	seen := map[string]bool{}
	for _, h := range headers {
		base := filepath.Base(filepath.Clean("/" + strings.ReplaceAll(h.Filename, "\\", "/")))
		if base == "/" || base == "." || seen[base] {
			os.RemoveAll(dir)
			return "", "", errors.New("unusable or repeated file name: " + h.Filename)
		}
		if len(headers) > 1 && !strings.HasSuffix(base, ".patch") {
			os.RemoveAll(dir)
			return "", "", errors.New("several files must all be *.patch files: " + base)
		}
		seen[base] = true
		if err := saveUpload(h, filepath.Join(dir, base)); err != nil {
			os.RemoveAll(dir)
			return "", "", err
		}
		target = filepath.Join(dir, base)
	}
	if len(headers) > 1 {
		target = dir
	}
	return dir, target, nil
}

func saveUpload(h *multipart.FileHeader, dest string) error {
	in, err := h.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

type revertPatchRequest struct {
	Sha string `json:"sha"`
}

// POST /api/instances/:name/patches/revert
func handleRevertPatch(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req revertPatchRequest
	if err := c.Bind(&req); err != nil || req.Sha == "" {
		return c.BadRequest("sha is required")
	}
	output, err := patch.RevertPatch(name, req.Sha)
	if err != nil {
		return patchError(c, err)
	}
	return patchChangeDone(c, name, "Patch reverted.", output)
}

// POST /api/instances/:name/patches/reset
func handleResetPatches(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	output, err := patch.ResetPatches(name)
	if err != nil {
		return patchError(c, err)
	}
	return patchChangeDone(c, name, "Patches removed.", output)
}

// POST /api/instances/:name/patches/restart — restart eln and worker so
// that the patch changes take effect.
func handleRestartAfterPatch(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := patch.RestartAfterPatch(name); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"message": "eln and worker restarted and the ELN answers; the change is in effect."})
}

// GET /api/instances/:name/patches/available?all=true[&from=<folder>] —
// the feed patches for the instance as a dependency tree (depth per
// line), its local patches, and where the index came from. Without all:
// the offered patches and those the instance has.
func handleAvailablePatches(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	report, err := patch.AvailablePatches(name, c.Query("all") == "true", c.Query("from"))
	if err != nil {
		if errors.Is(err, patch.ErrNoFeedIndex) {
			return c.JSON(http.StatusConflict, marten.M{"error": err.Error(), "noIndex": true})
		}
		return patchError(c, err)
	}
	if report.LocalPatches == nil {
		report.LocalPatches = []patch.LocalPatch{}
	}
	return c.OK(report)
}

type feedPatchRequest struct {
	ID                  string `json:"id"`
	From                string `json:"from"` // a local copy of the feed (air-gapped)
	WithRequires        bool   `json:"withRequires"`
	LocalPatchesChecked bool   `json:"localPatchesChecked"`
	PrivateConfirmed    bool   `json:"privateConfirmed"`
}

// POST /api/instances/:name/patches/feed — apply a feed patch with what it
// requires. What the admin has not agreed to yet (missing requirements, a
// private patch, local patches next to it) comes back as 409 with
// "confirm" and the plan; the dashboard asks and sends the request again
// with the answers.
func handleAddFeedPatch(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req feedPatchRequest
	if err := c.Bind(&req); err != nil || req.ID == "" {
		return c.BadRequest("id is required")
	}
	plan, err := patch.PlanFeedPatch(name, req.ID, req.From)
	if err != nil {
		return patchError(c, err)
	}
	agreed := map[string]bool{patch.ConfirmRequires: req.WithRequires, patch.ConfirmPrivate: req.PrivateConfirmed, patch.ConfirmLocalPatches: req.LocalPatchesChecked}
	var open []*patch.ConfirmationNeeded
	for _, need := range plan.Confirmations() {
		if !agreed[need.Kind] {
			open = append(open, need)
		}
	}
	if len(open) > 0 {
		return c.JSON(http.StatusConflict, marten.M{"error": open[0].Error(), "confirm": open, "plan": plan.Describe()})
	}
	output, err := patch.ApplyFeedPlan(plan, patch.FeedOptions{WithRequires: req.WithRequires, LocalPatchesChecked: req.LocalPatchesChecked, PrivateConfirmed: req.PrivateConfirmed})
	if err != nil {
		if output != "" {
			return c.JSON(http.StatusInternalServerError, marten.M{"error": err.Error(), "output": output})
		}
		return patchError(c, err)
	}
	return patchChangeDone(c, name, plan.Target.ID+" applied.", output)
}
