package api

import (
	"errors"
	"net/http"

	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

// localFolderRequest is what the dashboard sends to try or choose the folder
// on this computer of a kind of backups: path "" is the instance's own
// folder; move confirms moving the backups there.
type localFolderRequest struct {
	Kind string `json:"kind"`
	Path string `json:"path"`
	Move bool   `json:"move"`
}

// bindLocalFolder checks the instance name and reads the request; the kind
// must be given.
func bindLocalFolder(c *marten.Ctx) (name string, req localFolderRequest, err error) {
	name = c.Param("name")
	if err = instanceValidate(name); err != nil {
		return name, req, err
	}
	if err = c.Bind(&req); err != nil {
		return name, req, errors.New("the request is not valid JSON")
	}
	if req.Kind == "" {
		return name, req, errors.New("kind must be snapshot or archive")
	}
	req.Kind, err = placeKind(req.Kind)
	return name, req, err
}

// handleGetLocalFolder says where on this computer the backups of a kind
// (?kind=, default the archives) are kept, and what they take.
func handleGetLocalFolder(c *marten.Ctx) error {
	name, kind, err := queryKind(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	folder, err := backup.LocalFolderOf(name, kind)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(folder)
}

// handleCheckLocalFolder tries a folder for a kind and says what choosing it
// moves, with its warnings; nothing is changed.
func handleCheckLocalFolder(c *marten.Ctx) error {
	name, req, err := bindLocalFolder(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	change, err := backup.CheckLocalFolder(name, req.Kind, req.Path)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(change)
}

// setLocalFolder is backup.SetLocalFolder; a seam for tests.
var setLocalFolder = backup.SetLocalFolder

// handleSetLocalFolder makes a folder the one of a kind, moving the backups
// there. When there are backups to move and move is not set, the answer is
// 409 with "confirm": "move" and the change (how much moves), and the
// request is sent again with move.
func handleSetLocalFolder(c *marten.Ctx) error {
	name, req, err := bindLocalFolder(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	change, err := setLocalFolder(name, req.Kind, req.Path, req.Move)
	var refused backup.LocalFolderRefusedError
	switch {
	case errors.Is(err, backup.ErrLocalFolderMove):
		return c.JSON(http.StatusConflict, marten.M{"error": change.Message, "confirm": "move", "change": change})
	case errors.As(err, &refused):
		return c.BadRequest(err.Error())
	case err != nil:
		return c.ServerError(err.Error()) // the move or its record failed
	}
	folder, err := backup.LocalFolderOf(name, req.Kind)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"folder": folder, "change": change})
}
