package engine

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// InstanceDuplicate makes a copy of an instance (always on localhost) using
// backup and restore engine logic. If includeExternal is true, the external
// configuration folders (shared/services) are snapshotted and restored too;
// if that fails, the whole duplicate fails (same fatal treatment as a DB/data
// failure) rather than leaving a partially-configured duplicate behind.
func InstanceDuplicate(sourceGivenName, duplicateGivenName string, includeExternal bool) (err error) {
	done := core.ActionStart("instance duplicate", sourceGivenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("duplication of " + sourceGivenName)(&err)
	if err := core.RefuseReservedName(duplicateGivenName, "instance duplicate"); err != nil {
		return err
	}
	sourceInternalName := core.InternalNameOrEmpty(sourceGivenName)
	if sourceInternalName == "" {
		return core.ToError("invalid source instance name")
	}

	// 1. Snapshot the source and restore exactly that set (not "the newest
	// set", which another snapshot could have replaced in the meantime). The
	// snapshot is a full one either way; includeExternal decides whether its
	// external archive is restored.
	core.LogInfo("Creating a snapshot of the source instance %s...", sourceGivenName)
	set, err := backup.TakeSnapshot(sourceGivenName, core.PortionFull)
	if err != nil {
		return core.ToError("failed to create snapshot of source instance: %w", err)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would restore the snapshot of %s into a new instance %s", sourceGivenName, duplicateGivenName)
		return nil
	}
	if err := core.Interrupted(); err != nil {
		return err
	}
	folder := set.Folder
	if !includeExternal {
		folder = ""
	} else if folder == "" {
		return core.ToError("the snapshot of %s holds no instance folder", sourceGivenName)
	}

	// 2. Build details map for creating/restoring the duplicate instance
	details := make(map[string]string)
	details["givenName"] = duplicateGivenName
	details["name"] = core.ToSprintf("%s-%s", duplicateGivenName, core.GetNewUniqueID())
	details["accessAddress"] = core.AddressDefault // always on localhost
	// The source's compose files, as the snapshot stored them: its
	// compose.yml (else the source's current one) and its admin file.
	details["use"] = core.WorkDir.Join(core.InstancesWord, sourceInternalName, core.ComposeFilename).String()
	details[DetailComposeArchive] = set.Compose
	details[DetailCopiedFrom] = sourceGivenName
	details[DetailComposeOrigin] = originSource
	// the source's settings (its configuration keys) go with its folder only
	if !includeExternal {
		details[DetailSettings] = SettingsNone
	}
	// The copy keeps the source's OTP_SECRET_KEY (and converter key) from the
	// set — with a new one the ELN wipes every user's 2FA — but gets its own
	// SECRET_KEY_BASE: browsers send localhost cookies to every port, so a
	// shared key would let a session of one instance into the other.
	details["secrets"] = set.Secrets
	details[backup.SecretDetails[backup.SecretKeyBase]] = core.GetNewPassword()

	// 3. Restore the snapshot into the new duplicate instance
	core.LogInfo("Restoring snapshot %s into duplicate instance %s...", set.Stamp, duplicateGivenName)
	if err := InstanceRestore(details, set.DB, set.Data, folder); err != nil {
		return core.ToError("failed to restore into duplicate instance: %w", err)
	}

	return nil
}
