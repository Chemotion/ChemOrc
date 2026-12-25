package api

import (
	"errors"
	"net/http"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

// placeRequest is what the dashboard sends to try or set a remote
// place for the snapshots or the archives (kind; default the archives). It
// holds credentials, the key file and the password: it is read here and
// never written to a log, an answer or an operation record.
type placeRequest struct {
	Kind      string            `json:"kind"`
	Location  string            `json:"location"`
	Variables map[string]string `json:"variables"`
	KeyFile   string            `json:"keyFile"`
	Password  string            `json:"password"`
	TakeOver  bool              `json:"takeOver"`
	// Local keeps the backups on this computer too; unset, a new place
	// keeps them only there and a place set again keeps its choice.
	Local *bool `json:"local"`
}

func (r placeRequest) location() backup.RemotePlace {
	return backup.RemotePlace{Location: r.Location, Variables: r.Variables, KeyFile: r.KeyFile}
}

// placeKind is the kind of backups a request is about: kind, or the
// archives when it is empty; another word is an error.
func placeKind(kind string) (string, error) {
	switch kind {
	case "":
		return core.BackupKindArchive, nil
	case core.BackupKindSnapshot, core.BackupKindArchive:
		return kind, nil
	}
	return "", errors.New("kind must be snapshot or archive")
}

// bindPlace checks the instance name and reads the request.
func bindPlace(c *marten.Ctx) (name string, req placeRequest, err error) {
	name = c.Param("name")
	if err = instanceValidate(name); err != nil {
		return name, req, err
	}
	if err = c.Bind(&req); err != nil {
		return name, req, errors.New("the request is not valid JSON")
	}
	req.Kind, err = placeKind(req.Kind)
	return name, req, err
}

// queryKind checks the instance name and reads ?kind=.
func queryKind(c *marten.Ctx) (name, kind string, err error) {
	name = c.Param("name")
	if err = instanceValidate(name); err != nil {
		return name, "", err
	}
	kind, err = placeKind(c.Request.URL.Query().Get("kind"))
	return name, kind, err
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

// handleGetPlace says where the backups of a kind (?kind=, default
// the archives) of an instance are, and which storages and settings there
// are to choose from (never a value).
func handleGetPlace(c *marten.Ctx) error {
	name, kind, err := queryKind(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	place, err := backup.PlaceOf(name, kind)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(place)
}

// handleTestPlace tries a place for the backups of a kind and
// changes nothing, here or there.
func handleTestPlace(c *marten.Ctx) error {
	name, req, err := bindPlace(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	check, err := backup.CheckLocation(name, req.Kind, req.location(), req.Password)
	if err != nil {
		return locationFailed(c, err)
	}
	return c.OK(check)
}

// handleSetPlace makes a place the remote place of the instance's
// backups of a kind. Backups of another instance there need the admin's
// agreement first: the answer is 409 with "confirm": "takeOver" and
// "others", and the request is sent again with takeOver.
func handleSetPlace(c *marten.Ctx) error {
	name, req, err := bindPlace(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	before, err := backup.PlaceOf(name, req.Kind)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	l := req.location()
	l.Local = before.Location != "" && before.Local
	if req.Local != nil {
		l.Local = *req.Local
	}
	check, err := backup.SetLocation(name, req.Kind, l, req.Password, req.TakeOver)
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
	place, err := backup.PlaceOf(name, req.Kind)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"place": place, "check": check})
}

// handleRemovePlace keeps the backups of a kind (?kind=) in the
// instance's folder only again; those at the remote place stay there, and
// so do the logins that reach them, under a kept key of the credentials
// file. Kept only at the place (or at one that can't be read), the backups
// there are the only copies: without ?leaveOnlyCopies=true the answer is
// 409 with "confirm": "leaveOnlyCopies" and what it means, and nothing
// changes. The answer is the place, with the kept key and a message that
// names it.
func handleRemovePlace(c *marten.Ctx) error {
	name, kind, err := queryKind(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	before, err := backup.PlaceOf(name, kind)
	if err != nil {
		return c.ServerError(err.Error())
	}
	where := before.Location
	if before.Problem != "" {
		where = "the storage"
	}
	if (before.Location != "" || before.Problem != "") && !before.Local && !c.QueryBool("leaveOnlyCopies") {
		return c.JSON(http.StatusConflict, marten.M{"error": backup.OnlyCopiesWarning(name, kind, where), "confirm": "leaveOnlyCopies"})
	}
	keptKey, err := backup.RemoveLocationKeeping(name, kind)
	if err != nil {
		return c.ServerError(err.Error())
	}
	place, err := backup.PlaceOf(name, kind)
	if err != nil {
		return c.ServerError(err.Error())
	}
	answer := struct {
		backup.PlaceInfo
		KeptKey string `json:"keptKey"`
		Message string `json:"message"`
	}{PlaceInfo: place, KeptKey: keptKey}
	if keptKey != "" {
		answer.Message = backup.PlaceLoginsKeptNotice(name, kind, where, keptKey)
	}
	return c.OK(answer)
}

// handleSetPlaceKeepLocal keeps the backups of a kind on this computer and at
// their remote place ({kind, local: true}), or only there (local: false);
// the schedule follows (backup.SetPlaceLocal). Without a remote place it is
// refused.
func handleSetPlaceKeepLocal(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Kind  string `json:"kind"`
		Local bool   `json:"local"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	kind, err := placeKind(req.Kind)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	if err := backup.SetPlaceLocal(name, kind, req.Local); err != nil {
		return placeError(c, err)
	}
	place, err := backup.PlaceOf(name, kind)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(place)
}

// placeError answers a failure of a route that works with a remote place:
// 502 when the place refused or did not answer (the sentence is the
// message), 400 for a password that opens nothing there, a place that is not
// set, or a set that is not there, else 500.
func placeError(c *marten.Ctx, err error) error {
	var refused *backup.RemotePlaceError
	switch {
	case errors.Is(err, backup.ErrArchivePassword), errors.Is(err, backup.ErrNoRemotePlace), errors.Is(err, backup.ErrNoSuchSet),
		errors.Is(err, backup.ErrSetAmbiguous), errors.Is(err, backup.ErrSetIncomplete),
		errors.Is(err, backup.ErrRetiredSchedule):
		return c.BadRequest(err.Error())
	case errors.As(err, &refused):
		return c.JSON(http.StatusBadGateway, marten.M{"error": err.Error()})
	}
	return c.ServerError(err.Error())
}
