package api

import (
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/gomarten/marten"
)

// The dashboard's side of `system history`: the history of chemOrc's own
// files in a local git repository. Records are made by every operation the
// dashboard runs (operations gate, historyIfaceGUI); these routes read it,
// turn it on or off, prune it and put files back from it. A diff can hold
// secrets (keys in compose.orc.yml, passwords in chem_orc.yml): it is sent to
// the caller only, and never written to the log.

// historyEntry is one record of the list.
type historyEntry struct {
	ID      string `json:"id"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

// historyState is the state of the history and, while it is on, its records
// (newest first).
type historyState struct {
	Enabled bool           `json:"enabled"`
	Entries []historyEntry `json:"entries"`
	// RepoExists: a repository is kept while the history is off (it holds
	// secrets; turning the history off with delete drops it).
	RepoExists bool `json:"repoExists"`
	// GitProblem is why git can't serve the history here (missing, or too
	// old), as the message to show; empty when git is fine.
	GitProblem string `json:"gitProblem"`
}

// historyStateNow reads the state; the error is the one of listing the
// records of a history that is on.
func historyStateNow() (historyState, error) {
	state := historyState{Enabled: history.HistoryEnabled(), Entries: []historyEntry{}, RepoExists: history.HistoryRepoExists(), GitProblem: history.HistoryGitProblem()}
	if !state.Enabled || state.GitProblem != "" {
		return state, nil
	}
	entries, err := history.HistoryList()
	if err != nil {
		return state, err
	}
	for _, e := range entries {
		state.Entries = append(state.Entries, historyEntry{ID: e.ID, Date: e.Date, Subject: e.Subject})
	}
	return state, nil
}

// handleGetHistory: GET /api/system/history.
func handleGetHistory(c *marten.Ctx) error {
	state, err := historyStateNow()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(state)
}

// handleShowHistory: GET /api/system/history/show?id=<id>, one record and
// the files it changed.
func handleShowHistory(c *marten.Ctx) error {
	out, err := history.HistoryShow(c.Query("id"))
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(marten.M{"id": c.Query("id"), "text": out})
}

// handleDiffHistory: GET /api/system/history/diff?from=<id>[&to=<id>], the
// changes of one record, or between two (the older first).
func handleDiffHistory(c *marten.Ctx) error {
	out, err := history.HistoryDiff(c.Query("from"), c.Query("to"))
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(marten.M{"from": c.Query("from"), "to": c.Query("to"), "text": out})
}

// handleEnableHistory: POST /api/system/history/enable.
func handleEnableHistory(c *marten.Ctx) error {
	if err := history.HistoryEnable(historyIfaceGUI); err != nil {
		return c.ServerError(err.Error())
	}
	return historyAnswer(c, "The history of chemOrc's files is on.")
}

// handleDisableHistory: POST /api/system/history/disable {"delete": bool}:
// off, and the repository (with its secrets) dropped too with delete.
func handleDisableHistory(c *marten.Ctx) error {
	var req struct {
		Delete bool `json:"delete"`
	}
	{
		if err := bindOptional(c, &req); err != nil {
			return c.BadRequest("invalid request body: " + err.Error())
		}
	}
	if err := history.HistoryDisable(req.Delete); err != nil {
		return c.ServerError(err.Error())
	}
	return historyAnswer(c, "The history of chemOrc's files is off.")
}

// handlePruneHistory: POST /api/system/history/prune, the history restarted
// at the current state (older records and their secrets dropped).
func handlePruneHistory(c *marten.Ctx) error {
	if err := history.HistoryPrune(historyIfaceGUI); err != nil {
		return c.ServerError(err.Error())
	}
	return historyAnswer(c, "The history now starts at the current state.")
}

// handleRestoreHistory: POST /api/system/history/restore {"id": "<id>"}:
// chemOrc's files back as they were in a record (files only, refused while an
// instance it touches runs). composeRestored names the instances whose
// compose file went back: from before an upgrade it does not fit the
// upgraded database (restore the pre-upgrade snapshot instead).
func handleRestoreHistory(c *marten.Ctx) error {
	var req struct {
		ID string `json:"id"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	if req.ID == "" {
		return c.BadRequest("name the record to go back to (id)")
	}
	result, err := history.HistoryRestore(req.ID, historyIfaceGUI)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"status":          "success",
		"id":              result.ID,
		"restored":        nonNil(result.Restored),
		"kept":            nonNil(result.Kept),
		"composeRestored": nonNil(result.ComposeRestored),
	})
}

// historyAnswer is the new state with a message.
func historyAnswer(c *marten.Ctx, message string) error {
	state, err := historyStateNow()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success", "message": message, "history": state})
}

// nonNil is list, or an empty one: a JSON array, never null.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}
