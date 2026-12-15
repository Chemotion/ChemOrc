package api

import (
	"errors"
	"net/http"

	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

// archiveLocationRequest is what the dashboard sends to try or set a place
// for the archives. It holds credentials, the key file and the password: it
// is read here and never written to a log, an answer or an operation record.
type archiveLocationRequest struct {
	Location  string            `json:"location"`
	Variables map[string]string `json:"variables"`
	KeyFile   string            `json:"keyFile"`
	Password  string            `json:"password"`
	TakeOver  bool              `json:"takeOver"`
}

func (r archiveLocationRequest) location() backup.ArchiveLocation {
	return backup.ArchiveLocation{Location: r.Location, Variables: r.Variables, KeyFile: r.KeyFile}
}

// bindArchiveLocation checks the instance name and reads the request.
func bindArchiveLocation(c *marten.Ctx) (name string, req archiveLocationRequest, err error) {
	name = c.Param("name")
	if err = instanceValidate(name); err != nil {
		return name, req, err
	}
	if err = c.Bind(&req); err != nil {
		return name, req, errors.New("the request is not valid JSON")
	}
	return name, req, nil
}

// locationFailed answers a try or a save that failed: 400 with the engine's
// message, and needsPassword when archives are there that the password given
// (or none) does not open, so the form asks for theirs.
func locationFailed(c *marten.Ctx, err error) error {
	if errors.Is(err, backup.ErrArchivePassword) {
		return c.JSON(http.StatusBadRequest, marten.M{"error": err.Error(), "needsPassword": true})
	}
	return c.BadRequest(err.Error())
}

// handleGetArchiveLocation says where the archives of an instance are, and
// which storages and settings there are to choose from (never a value).
func handleGetArchiveLocation(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	place, err := backup.ArchivePlaceOf(name)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(place)
}

// handleTestArchiveLocation tries a place for the archives and changes
// nothing, here or there.
func handleTestArchiveLocation(c *marten.Ctx) error {
	name, req, err := bindArchiveLocation(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	check, err := backup.CheckArchiveLocation(name, req.location(), req.Password)
	if err != nil {
		return locationFailed(c, err)
	}
	return c.OK(check)
}

// handleSetArchiveLocation makes a place the one of the instance's archives.
// Archives of another instance there need the admin's agreement first: the
// answer is 409 with "confirm": "takeOver" and "others", and the request is
// sent again with takeOver.
func handleSetArchiveLocation(c *marten.Ctx) error {
	name, req, err := bindArchiveLocation(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	check, err := backup.SetArchiveLocation(name, req.location(), req.Password, req.TakeOver)
	if errors.Is(err, backup.ErrArchivesOfOthers) {
		others := check.Others
		if others == nil {
			others = []string{}
		}
		return c.JSON(http.StatusConflict, marten.M{"error": err.Error(), "confirm": "takeOver", "others": others})
	}
	if err != nil {
		return locationFailed(c, err)
	}
	place, err := backup.ArchivePlaceOf(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"place": place, "check": check})
}

// handleArchiveLocationLocal keeps the archives in the instance's folder
// again; those elsewhere stay there.
func handleArchiveLocationLocal(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := backup.ArchiveLocationLocal(name); err != nil {
		return c.ServerError(err.Error())
	}
	place, err := backup.ArchivePlaceOf(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(place)
}
