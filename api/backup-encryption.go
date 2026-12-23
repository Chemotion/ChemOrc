package api

import (
	"errors"
	"net/http"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

// handleGetBackupEncryption is the backup encryption state of an instance:
// on or off, its key id and algorithm, whether the key is here, and the
// key-loss warning the dashboard shows (the key itself is never sent).
func handleGetBackupEncryption(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(backup.GetEncryptionStatus(name))
}

// handleSetBackupEncryption switches the backup encryption of an instance
// on ({"enabled": true}, with "iUnderstandKeyLoss": true, the dashboard's
// confirmation of the warning; "newKey": a new key) or off.
func handleSetBackupEncryption(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Enabled            bool `json:"enabled"`
		NewKey             bool `json:"newKey"`
		IUnderstandKeyLoss bool `json:"iUnderstandKeyLoss"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if !req.Enabled {
		if err := backup.EncryptionOff(name); err != nil {
			return c.ServerError(err.Error())
		}
		return c.OK(backup.GetEncryptionStatus(name))
	}
	if !req.IUnderstandKeyLoss {
		return c.BadRequest("switching backup encryption on needs iUnderstandKeyLoss: " + core.BackupKeyLossWarning)
	}
	core.ZLog.Info().Str("instance", name).Str("decision", "backup encryption").Str("choice", "confirmed").Str("reason", "dashboard").
		Msg("The key-loss warning was acknowledged in the dashboard.")
	if _, _, err := backup.EncryptionOn(name, req.NewKey); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(backup.GetEncryptionStatus(name))
}

// useRequestKeyFile reads the key file a restore request names (a path on
// this machine; used for the request only, see backup.GivenForRequest).
func useRequestKeyFile(path string) error {
	if path == "" {
		return nil
	}
	_, err := backup.AddKeyFile(path)
	return err
}

// restoreError answers a failed restore: a missing backup key is 422 with
// its id (the dashboard then asks for the key file), anything else 500.
func restoreError(c *marten.Ctx, err error) error {
	if missing, ok := errors.AsType[*backup.MissingKeyError](err); ok {
		return c.JSON(http.StatusUnprocessableEntity, marten.M{"error": err.Error(), "missingKeyId": missing.KeyID})
	}
	return c.ServerError(err.Error())
}
