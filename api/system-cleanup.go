package api

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/gomarten/marten"
)

func handleListStaleResources(c *marten.Ctx) error {
	stale, err := engine.ListStaleResources()
	if err != nil {
		return c.ServerError(err.Error())
	}
	if stale == nil {
		stale = []engine.StaleResource{} // an empty list, never null: the dashboard reads its length
	}
	return c.OK(stale)
}

// pruneStaleRequest is the body of a prune: the IDs of the resources the
// user was shown. Without ids everything stale goes.
type pruneStaleRequest struct {
	IDs *[]string `json:"ids"`
}

func handlePruneStaleResources(c *marten.Ctx) error {
	var req pruneStaleRequest
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return c.BadRequest("could not read the request: " + err.Error())
	}
	if len(strings.TrimSpace(string(body))) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			return c.BadRequest("invalid request body: " + err.Error())
		}
	}
	stale, err := engine.ListStaleResources()
	if err != nil {
		return c.ServerError(err.Error())
	}
	left := 0
	if req.IDs != nil {
		// only what the user saw and is still stale
		shown := map[string]bool{}
		for _, id := range *req.IDs {
			shown[id] = true
		}
		var chosen []engine.StaleResource
		for _, r := range stale {
			if shown[r.ID] {
				chosen = append(chosen, r)
				delete(shown, r.ID)
			}
		}
		left = len(shown)
		stale = chosen
	}
	if len(stale) == 0 {
		message := "No stale resources found"
		if left > 0 {
			message = fmt.Sprintf("Nothing pruned: the %d shown resources are no longer stale", left)
		}
		return c.OK(marten.M{"status": "success", "message": message, "removed": 0, "left": left})
	}

	removed, err := engine.RemoveStaleResources(stale)
	if err != nil {
		return c.ServerError(fmt.Sprintf("%d of %d stale resources were removed; not removed: %s", removed, len(stale), err))
	}

	message := "Stale resources successfully pruned"
	if left > 0 {
		message = fmt.Sprintf("Pruned %d stale resources; %d left out (no longer stale)", len(stale), left)
	}
	return c.OK(marten.M{"status": "success", "message": message, "removed": len(stale), "left": left})
}

// Image cleanup in the dashboard: the same candidates as
// `system maintain cleanup`, and removal of an explicit list of image IDs
// only, never "everything listed". engine.RemoveImages lists again and skips
// an ID that is no longer a candidate.
var (
	listImageCandidates = engine.ListImageCandidates
	removeImageIDs      = engine.RemoveImages
)

// handleListImageCandidates: GET /api/system/cleanup/images.
func handleListImageCandidates(c *marten.Ctx) error {
	listing, err := listImageCandidates()
	if err != nil {
		return c.ServerError(err.Error())
	}
	if listing.Tracked == nil {
		listing.Tracked = []engine.ImageCandidate{}
	}
	if listing.Untracked == nil {
		listing.Untracked = []engine.ImageCandidate{}
	}
	if listing.Kept == nil {
		listing.Kept = []engine.KeptImage{}
	}
	return c.OK(listing)
}

// imageRemoveRequest names the images to remove by ID.
type imageRemoveRequest struct {
	IDs []string `json:"ids"`
}

// handleRemoveImages: POST /api/system/cleanup/images/remove {"ids": [...]}.
func handleRemoveImages(c *marten.Ctx) error {
	var req imageRemoveRequest
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if len(req.IDs) == 0 {
		return c.BadRequest("name the images to remove by ID (ids)")
	}
	for _, id := range req.IDs {
		if err := core.TextValidate(id); err != nil || strings.HasPrefix(id, "-") {
			return c.BadRequest("not an image ID: " + id)
		}
	}
	removed, freed, err := removeImageIDs(req.IDs)
	if err != nil {
		return c.ServerError(err.Error())
	}
	if removed == nil {
		removed = []engine.RemovedImage{}
	}
	return c.OK(marten.M{"removed": removed, "freed": freed})
}
