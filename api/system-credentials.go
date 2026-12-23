package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// credentialsStatus is what the dashboard shows of the credentials file:
// whether a copy of its current version is kept. Never a secret; the
// version is a short hash of the file.
func credentialsStatus() marten.M {
	version, unsaved := core.CredentialsUnsaved()
	return marten.M{
		"exists":   version != "",
		"unsaved":  unsaved,
		"version":  core.ShortCredentialsVersion(version),
		"filename": core.CredentialsFilename,
		"warning":  core.CredentialsLossWarning,
	}
}

// handleGetCredentialsStatus is `system maintain credentials status`.
func handleGetCredentialsStatus(c *marten.Ctx) error {
	return c.OK(credentialsStatus())
}

// handleDownloadCredentials is `system maintain credentials copy` for the
// dashboard: the file as a download that no cache keeps. It changes nothing:
// the dashboard marks the version saved
// with the acknowledge request once the download has arrived. The content is
// never logged.
func handleDownloadCredentials(c *marten.Ctx) error {
	content, _, err := core.CredentialsContent()
	if err != nil {
		return c.JSON(http.StatusNotFound, marten.M{"error": err.Error()})
	}
	h := c.Writer.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", attachmentDisposition(core.CredentialsFilename))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	c.Writer.WriteHeader(http.StatusOK)
	if _, err := c.Writer.Write(content); err != nil {
		core.ZLog.Warn().Err(err).Msgf("The download of %s did not end; it still needs a copy.", core.CredentialsFilename)
	}
	return nil
}

// handleAcknowledgeCredentials is `system maintain credentials
// acknowledge`: {version} is the version the dashboard showed; another
// one (the file changed since) is refused.
func handleAcknowledgeCredentials(c *marten.Ctx) error {
	var req struct {
		Version string `json:"version"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("the request is not valid JSON")
	}
	version, exists := core.CredentialsVersion()
	if !exists {
		return c.JSON(http.StatusNotFound, marten.M{"error": "there is no " + core.CredentialsFilename + " yet"})
	}
	if req.Version == "" || req.Version != core.ShortCredentialsVersion(version) {
		return c.JSON(http.StatusConflict, marten.M{"error": core.CredentialsFilename + " changed since it was shown; keep a copy of the new version", "credentials": credentialsStatus()})
	}
	if err := core.MarkCredentialsSaved(version, "acknowledged on the dashboard"); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(credentialsStatus())
}

// handleGetKeptCredentials is the list of `system maintain credentials
// forget`: the entries of the credentials file that belong to no instance
// (a removal kept the logins of the remote places there). Never a secret.
func handleGetKeptCredentials(c *marten.Ctx) error {
	kept, err := core.KeptCredentials()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"kept": kept, "credentials": credentialsStatus()})
}

// handleForgetCredentials is `system maintain credentials forget`: {key} is
// an entry of a removed instance. 404 for no such entry, 400 for an
// instance's entry, 409 when backups kept in a folder here need it. The
// answer carries the new status of the file: a copy of it is needed again.
func handleForgetCredentials(c *marten.Ctx) error {
	var req struct {
		Key string `json:"key"`
	}
	if err := c.Bind(&req); err != nil || strings.TrimSpace(req.Key) == "" {
		return c.BadRequest("the request needs the key of the entry to forget")
	}
	err := core.CheckForgetCredentials(req.Key)
	if err == nil {
		err = core.ForgetCredentials(req.Key)
	}
	switch {
	case err == nil:
		kept, _ := core.KeptCredentials()
		return c.OK(marten.M{"kept": kept, "credentials": credentialsStatus()})
	case errors.Is(err, core.ErrCredentialsNoEntry):
		return c.JSON(http.StatusNotFound, marten.M{"error": err.Error()})
	case errors.Is(err, core.ErrCredentialsOfInstance):
		return c.BadRequest(err.Error())
	case errors.Is(err, core.ErrCredentialsBackupsKept):
		return c.JSON(http.StatusConflict, marten.M{"error": err.Error()})
	}
	return c.ServerError(err.Error())
}
