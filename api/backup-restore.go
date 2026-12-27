package api

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

func handleBackupInstance(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Portion string `json:"portion"` // "full" (default) or "db" (not restorable)
		Type    string `json:"type"`    // "snapshot", "archive"
		Verify  bool   `json:"verify"`  // read the new snapshot through at once
	}
	if err := bindOptional(c, &req); err != nil {
		return c.BadRequest(err.Error())
	}
	if req.Portion == "" {
		req.Portion = core.PortionFull
	}
	if req.Portion != core.PortionFull && req.Portion != core.PortionDB {
		return c.BadRequest("portion must be full or db")
	}

	if req.Type == "" {
		req.Type = c.Request.URL.Query().Get("type")
	}
	if req.Type != "" && req.Type != core.BackupKindSnapshot && req.Type != core.BackupKindArchive {
		return c.BadRequest("type must be " + core.BackupKindSnapshot + " or " + core.BackupKindArchive)
	}

	if req.Type == core.BackupKindArchive {
		if err := backup.InstanceArchive(name); err != nil {
			return placeError(c, err)
		}
		return c.OK(marten.M{
			"status":  "success",
			"message": "Archive completed successfully.",
		})
	}

	snapshot := backup.InstanceSnapshot
	if req.Verify {
		snapshot = backup.InstanceSnapshotVerified
	}
	if err := snapshot(name, req.Portion); err != nil {
		return placeError(c, err)
	}

	return c.OK(marten.M{
		"status":  "success",
		"message": "Backup completed successfully.",
	})
}

// instanceRestore is a variable so that tests can see what a restore gets.
var instanceRestore = engine.InstanceRestore

func handleRestoreInstance(c *marten.Ctx) error {
	defer backup.GivenForRequest()() // the files it is given are for it only
	var req struct {
		GivenName     string `json:"givenName"`
		AccessAddress string `json:"accessAddress"`
		Port          string `json:"port"`
		Use           string `json:"use"`
		DBFile        string `json:"dbFile"`
		DataFile      string `json:"dataFile"`
		// FolderFile, SettingsFile: the set's folder archive and settings;
		// default: those next to DBFile.
		FolderFile   string `json:"folderFile"`
		SettingsFile string `json:"settingsFile"`
		// SecretsFile: the snapshot's .secrets.env; default: the one next to DBFile.
		SecretsFile string `json:"secretsFile"`
		// KeyFile: the backup key of an encrypted snapshot whose key is not
		// in the credentials file (a path on this machine; for this run only).
		KeyFile string `json:"keyFile"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := newInstanceNameValidate(req.GivenName); err != nil {
		return c.BadRequest(fmt.Sprintf("name is invalid: %s", err.Error()))
	}
	if strings.TrimSpace(req.DBFile) == "" {
		return c.BadRequest("the database backup to restore from is required (dbFile)")
	}
	if strings.TrimSpace(req.DataFile) == "" {
		return c.BadRequest("the data archive to restore from is required (dataFile)")
	}
	// checked before the port goes into it, which needs a valid address
	address := cmp.Or(req.AccessAddress, core.AddressDefault)
	if err := core.AddressValidate(address); err != nil {
		return c.BadRequest(fmt.Sprintf("address is invalid: %s", err.Error()))
	}
	if req.Port = strings.TrimSpace(req.Port); req.Port != "" {
		port, errPort := strconv.Atoi(req.Port)
		if errPort != nil || port < 1 || port > core.MaxPort {
			return c.BadRequest(fmt.Sprintf("port is invalid: it must be a number from 1 to %d", core.MaxPort))
		}
		address = core.AddressWithPort(address, port)
	}
	// A compose file named in the request wins; else the backup's own
	// (engine.InstanceRestore), else the default.
	useExplicit := req.Use != ""
	if req.Use == "" {
		req.Use = core.ComposeEmbedded
	}

	details := &engine.NewInstance{
		GivenName:     req.GivenName,
		Name:          req.GivenName + "-" + core.GetNewUniqueID(),
		AccessAddress: address,
		Use:           req.Use,
		SecretsFile:   req.SecretsFile,
	}
	if useExplicit {
		details.UseExplicit = true
	}

	if req.SettingsFile != "" {
		details.SettingsFile = req.SettingsFile
	}
	folder := req.FolderFile
	if p := backup.SetFileFor(req.DBFile, core.SnapshotFolderSuffix); folder == "" && p != "" && strings.HasSuffix(backup.PlainName(req.DBFile), core.SnapshotDBSuffix) {
		folder = p
	}
	if err := useRequestKeyFile(req.KeyFile); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := instanceRestore(details, req.DBFile, req.DataFile, folder); err != nil {
		return restoreError(c, err)
	}

	return c.OK(marten.M{
		"status":  "success",
		"message": "Restore process initiated successfully.",
	})
}

// handleReplaceInstance restores the instance by replacement
// (engine.InstanceReplace) from a full snapshot (stamp; "" for the newest) or
// an archive (archiveId, made into a snapshot first). The request carries
// every choice of the dashboard's wizard; nothing is guessed.
func handleReplaceInstance(c *marten.Ctx) error {
	defer backup.GivenForRequest()() // the files it is given are for it only
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		engine.ReplaceOptions
		ArchiveID string `json:"archiveId"`
		// Remote: the snapshot (stamp, "" the newest full one) or the
		// archive comes from the remote place of its kind.
		Remote bool `json:"remote"`
		// KeyFile: as for handleRestoreInstance
		KeyFile string `json:"keyFile"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := useRequestKeyFile(req.KeyFile); err != nil {
		return c.BadRequest(err.Error())
	}
	if !req.TakeName && req.NewName == "" {
		return c.BadRequest("either takeName or newName is required")
	}
	if req.NewName != "" {
		if err := newInstanceNameValidate(req.NewName); err != nil {
			return c.BadRequest(fmt.Sprintf("newName is invalid: %s", err.Error()))
		}
	}
	opts := req.ReplaceOptions
	switch {
	case req.Remote && req.ArchiveID != "":
		stamp, err := remoteArchiveToSet(name, req.ArchiveID)
		if err != nil {
			return placeError(c, err)
		}
		opts.Stamp = stamp
	case req.Remote:
		stamp, err := fetchRemoteSnapshot(name, opts.Stamp)
		if err != nil {
			return placeError(c, err)
		}
		opts.Stamp = stamp
	case req.ArchiveID != "":
		stamp, err := backup.ArchiveToSnapshotSet(name, req.ArchiveID)
		if err != nil {
			return placeError(c, err) // kept only at a remote place, that one failed
		}
		opts.Stamp = stamp
	}
	res, err := replaceInstance(name, opts)
	if err != nil {
		return restoreError(c, err)
	}
	return c.OK(marten.M{
		"status":  "success",
		"message": "Restored " + name + " from snapshot " + res.Stamp + ".",
		"result":  res,
		"porting": engine.PortingSummary(res),
	})
}

// replaceInstance is engine.InstanceReplace; fetchRemoteSnapshot and
// remoteArchiveToSet bring a backup from a remote place. Tests replace them.
var (
	replaceInstance     = engine.InstanceReplace
	fetchRemoteSnapshot = backup.FetchRemoteSnapshot
	remoteArchiveToSet  = backup.RemoteArchiveToSnapshotSet
)
