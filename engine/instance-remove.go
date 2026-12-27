package engine

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/patch"
)

// InstanceRemove removes an instance and keeps its backups (see
// RemoveInstance).
func InstanceRemove(givenName string, force bool) error {
	_, err := RemoveInstance(givenName, force, false)
	return err
}

// removeNow is the clock of the date a removed instance's backups are kept
// under; tests set it.
var removeNow = time.Now

// RemoveInstance stops and deletes the containers of an instance, deletes
// its folder and removes its entry from chem_orc.yml. Its backups (the
// backup/ and archive/ folders) are kept, moved aside to
// instances/<internal>.removed-<YYYYMMDD-HHMMSS>/ (keptIn), unless withBackups: then
// they go too. Folders chosen for its backups (core.ChosenBackupFolders)
// are never touched, nor the credentials their backups need. The containers are stopped first, then the backups are moved
// aside, and only then anything is deleted: when keeping the backups fails,
// the instance is off and whole.
func RemoveInstance(givenName string, force, withBackups bool) (keptIn string, err error) {
	keptIn, _, err = RemoveInstanceKeeping(givenName, force, withBackups)
	return keptIn, err
}

// RemoveInstanceKeeping is RemoveInstance that also says which key of the
// credentials file the instance's remote places were kept under when its
// backups were deleted: they stay, since chemOrc never deletes what is at a
// remote place and nobody could reach it without the logins ("" when none
// were kept).
func RemoveInstanceKeeping(givenName string, force, withBackups bool) (keptIn, loginsKey string, err error) {
	done := core.ActionStart("instance remove", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("removal of " + givenName)(&err)
	name := core.GetInternalName(givenName)
	instanceDir := core.WorkPath(core.InstancesWord, name)
	halt := []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds}
	if force {
		halt = []string{"compose", "kill"}
	}
	if errHalt := core.CallVirtualizerDir(instanceDir, halt); errHalt != nil {
		return "", "", core.ToError("failed to stop the containers of instance %s, nothing was removed: %w", givenName, errHalt)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would keep the backups of %s (unless asked to delete them), remove its containers, volumes, networks and folder `%s` and delete its config entry", givenName, instanceDir)
		return "", "", nil
	}
	// folders chosen for the backups are outside the instance's folder:
	// never touched, whatever is asked
	chosen := core.ChosenBackupFolders(name)
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		if folder := chosen[kind]; folder != "" {
			core.LogDecision(givenName, "backups on removal").Str("choice", "keep").Str("kind", kind).Str("folder", folder).
				Str("reason", "a folder chosen for the backups is never deleted").
				Msgf("The %ss of %s stay in %s, chosen for them.", kind, givenName, folder)
		}
	}
	if withBackups {
		core.LogDecision(givenName, "backups on removal").Str("choice", "delete").Str("reason", "asked to (--with-backups)").
			Msgf("The backups of %s in its folder go with it, as asked.", givenName)
	} else if keptIn, loginsKey, err = moveBackupsAside(givenName, name); err != nil {
		return "", "", core.ToError("could not keep the backups of %s, so nothing was removed: it is off, and its data and backups are all still there; turn it on again to use it, or fix the problem and repeat the removal: %w", givenName, err)
	}
	core.RemoveLeftoverHelpers(name, core.InstallationID())
	// containers and volumes in one call: the volumes without a name are
	// found only through their containers
	if errDown := core.CallVirtualizerDir(instanceDir, []string{"compose", "down", "--remove-orphans", "--volumes"}); errDown == nil {
		core.LogDebug("Successfully removed the containers and volumes of instance called %s.", givenName)
	} else if keptIn != "" || loginsKey != "" {
		// the instance is still there: its backups go back to it
		if errBack := moveBackupsBack(keptIn, loginsKey, name); errBack != nil {
			return keptIn, loginsKey, core.ToError("failed to remove the containers and volumes of instance %s; its backups are kept in %s: %w", givenName, keptIn+loginsKey, errDown)
		}
		return "", "", core.ToError("failed to remove the containers and volumes of instance %s; its backups are back in place: %w", givenName, errDown)
	} else {
		return "", "", core.ToError("failed to remove the containers and volumes of instance %s: %w", givenName, errDown)
	}
	// compose down removes only the networks of the current files: the
	// link networks of the other networks mode would be left behind
	compose.RemoveProjectNetworks(name)
	if errShared := core.ModifyContainer(givenName, "rm -rf", "shared", ""); errShared == nil {
		core.LogDebug("Successfully removed `shared` folder associated with %s.", givenName)
		if errServices := core.ModifyContainer(givenName, "rm -rf", "services", ""); errServices == nil {
			core.LogDebug("Successfully removed `services` folder associated with %s.", givenName)
		} else {
			core.LogWarn(errServices, "Failed to remove the `services` folder associated with %s inside the container (host-side folder will still be deleted); check container image for a working `rm` binary on PATH.", givenName)
		}
		if deleteFolder := os.RemoveAll(core.WorkPath(core.InstancesWord, name)); deleteFolder == nil {
			core.LogDebug("Successfully removed named instance folder associated with %s.", givenName)
		} else {
			return keptIn, "", core.ToError("failed to delete associated folder `%s` in `%s`", name, core.InstancesWord)
		}
	} else {
		return keptIn, "", core.ToError("failed to remove the `shared` associated with instance %s; you may require admin privileges to remove it: %w", givenName, errShared)
	}
	// Delete just this instance's key from the raw map. Unmarshalling into
	// map[string]Instance and setting that back would write the struct's Go
	// field names (shibbolethappid, accessaddress - shibbolethappid fails the
	// schema, so every later command dies) and drop every key the struct
	// doesn't declare, such as backup_schedule.
	// (Replace, not a smaller map Set: Viper's write would take the
	// section back from the file it read.)
	if err = core.Conf.Replace(core.JoinKey(core.InstancesWord, givenName), nil); err != nil {
		return keptIn, "", core.ToError("could not forget %s: %w", givenName, err)
	}
	if err = core.WriteConfig(false); err != nil {
		return keptIn, "", core.ToError("fail to rewrite configuration file: %w", err)
	}
	// nor what the patch feed check found for it
	patch.ForgetFeedState(givenName)
	if withBackups {
		// the credentials of the deleted backups go too (those of backups
		// kept aside went with them), but what the backups that stay need
		// is kept: the remote places, a chosen folder's archives or
		// encrypted snapshots
		var errCreds error
		if loginsKey, errCreds = keepNeededCredentials(givenName, name, chosen); errCreds != nil {
			core.LogWarn(errCreds, "Could not sort the credentials of %s in %s", givenName, core.CredentialsFilename)
		}
	}
	// a removed instance leaves no scheduled job behind
	if errCron := core.RemoveInstanceCronJobs(name); errCron != nil {
		core.LogWarn(errCron, "Could not remove the scheduled jobs of %s; remove its CHEMORC blocks with `crontab -e` (Windows: its tasks in the chemOrc folder of the Task Scheduler).", givenName)
	}
	return keptIn, loginsKey, nil
}

// keepNeededCredentials keeps what the credentials file holds of an
// instance whose backups in its folder were deleted, when backups that stay
// need it, under the key <internal>.removed-<stamp> (the name a kept-aside
// folder would have, made unique): the password of their restic
// repositories, the places with their logins and the backup keys. Backups
// stay at its remote places (chemOrc deletes nothing there), in an archive
// folder chosen for it, and as encrypted sets in a snapshot folder chosen
// for it (chosen, by kind). Otherwise nothing outlives the backups: its
// entry goes. It returns the key ("" for none).
func keepNeededCredentials(givenName, internal string, chosen map[string]string) (key string, err error) {
	var reasons []string
	err = core.UpdateCredentials("kept the credentials of the backups of "+internal+" that stay", func(c *core.Credentials) error {
		entry := c.Instances[internal]
		delete(c.Instances, internal)
		reasons = neededBy(entry, chosen)
		if len(reasons) == 0 {
			return nil
		}
		key = c.KeepAside(internal, entry, removeNow())
		return nil
	})
	if err == nil && key != "" {
		core.LogDecision(givenName, "credentials on removal").Str("choice", "keep").Str("key", key).Strs("needed by", reasons).
			Str("reason", "backups that stay can't be opened or reached without them").
			Msgf("The credentials of the backups of %s that stay are kept in %s under %s.", givenName, core.CredentialsFilename, key)
	}
	return key, err
}

// neededBy are the backups that stay after a removal that deleted those in
// the instance's folder and that need its credentials entry: its remote
// places, an archive folder chosen for it (the archive password), encrypted
// sets in a snapshot folder chosen for it (the backup keys).
func neededBy(entry core.InstanceCredentials, chosen map[string]string) []string {
	var reasons []string
	if len(entry.Places) > 0 {
		reasons = append(reasons, "remote places")
	}
	if chosen[core.BackupKindArchive] != "" && entry.ArchivePassword != "" {
		reasons = append(reasons, "archive folder "+chosen[core.BackupKindArchive])
	}
	if folder := chosen[core.BackupKindSnapshot]; folder != "" && len(entry.BackupKeys) > 0 {
		encrypted, err := holdsManifest(folder)
		switch {
		case err != nil && !os.IsNotExist(err):
			// it may hold encrypted sets: the keys stay
			reasons = append(reasons, "snapshot folder "+folder+" (can't be read: "+err.Error()+")")
		case encrypted:
			reasons = append(reasons, "encrypted snapshots in "+folder)
		}
	}
	return reasons
}

// holdsManifest reports whether folder holds the manifest of an encrypted
// set or an encrypted file (read by name, not by pattern: the folder's own name may hold glob
// characters).
func holdsManifest(folder string) (bool, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		// an encrypted file whose manifest is missing (a crash while the
		// set was encrypted) needs the keys too
		return strings.HasSuffix(e.Name(), core.BackupManifestSuffix) || strings.HasSuffix(e.Name(), core.BackupEncryptedSuffix)
	}), nil
}

// moveBackupsBack undoes moveBackupsAside for an instance that stays: the
// folder aside, or only the credentials kept under key.
func moveBackupsBack(aside, key, internal string) error {
	if aside == "" {
		return core.MoveCredentials(key, internal)
	}
	if err := core.MoveCredentials(filepath.Base(aside), internal); err != nil {
		return err
	}
	for _, folder := range core.BackupExcludedFolders {
		from := filepath.Join(aside, folder)
		if _, err := os.Lstat(from); err != nil {
			continue
		}
		if err := core.MovePath(from, core.WorkPath(core.InstancesWord, internal, folder)); err != nil {
			return err
		}
	}
	return os.Remove(aside)
}

// moveBackupsAside moves the backup/ and archive/ folders of an instance
// (internal name) to instances/<internal>.removed-<YYYYMMDD-HHMMSS>/ — a new folder,
// numbered when one of that second exists — and returns it; "" when the
// instance has no backups (no folders, or only empty ones, and nothing in
// the credentials file: nothing is kept). Its entry in the credentials file
// goes with them, under the name of that folder: the archive password, the
// remote places (whose backups may be all there is) and the backup keys.
// With no backup here but such an entry, no folder is made: the entry is
// kept under a key of that form, which is returned as key.
// A folder moved before a later one fails is moved back.
func moveBackupsAside(givenName, internal string) (aside, key string, err error) {
	var keep []string
	for _, folder := range core.BackupExcludedFolders {
		dir := core.WorkPath(core.InstancesWord, internal, folder)
		entries, err := os.ReadDir(dir)
		switch {
		case err == nil && len(entries) > 0:
			keep = append(keep, folder)
		case err != nil && !os.IsNotExist(err):
			return "", "", err
		}
	}
	creds, err := core.ReadCredentials()
	if err != nil {
		return "", "", err
	}
	hasCredentials := !creds.Of(internal).Empty()
	if len(keep) == 0 && !hasCredentials {
		core.LogDecision(givenName, "backups on removal").Str("choice", "none").Str("reason", "the instance has no backups").
			Msgf("%s has no backups to keep.", givenName)
		return "", "", nil
	}
	if len(keep) == 0 {
		err = core.UpdateCredentials("kept the credentials of "+internal+" on removal", func(c *core.Credentials) error {
			entry := c.Instances[internal]
			delete(c.Instances, internal)
			key = c.KeepAside(internal, entry, removeNow())
			return nil
		})
		if err != nil {
			return "", "", err
		}
		core.LogDecision(givenName, "backups on removal").Str("choice", "keep credentials").Str("key", key).
			Str("reason", "no backup is here, but its backups elsewhere need its credentials").
			Msgf("%s has no backups here; its credentials are kept in %s under %s, with no folder.", givenName, core.CredentialsFilename, key)
		return "", key, nil
	}
	base := core.WorkPath(core.InstancesWord, internal+core.RemovedFolderInfix+removeNow().Format(core.FileStampLayout))
	aside = base
	for n := 2; ; n++ {
		_, err := os.Lstat(aside)
		if os.IsNotExist(err) && creds.Of(filepath.Base(aside)).Empty() {
			break
		}
		if err != nil && !os.IsNotExist(err) { // not readable: every other name fails the same way
			return "", "", err
		}
		aside = core.ToSprintf("%s-%d", base, n)
	}
	if err := os.Mkdir(aside, 0700); err != nil {
		return "", "", err
	}
	var moved []string
	for _, folder := range keep {
		from := core.WorkPath(core.InstancesWord, internal, folder)
		if err := core.MovePath(from, filepath.Join(aside, folder)); err != nil {
			for _, back := range moved {
				_ = core.MovePath(filepath.Join(aside, back), core.WorkPath(core.InstancesWord, internal, back))
			}
			_ = os.Remove(aside)
			return "", "", err
		}
		moved = append(moved, folder)
	}
	if err := core.MoveCredentials(internal, filepath.Base(aside)); err != nil {
		for _, back := range moved {
			_ = core.MovePath(filepath.Join(aside, back), core.WorkPath(core.InstancesWord, internal, back))
		}
		_ = os.Remove(aside)
		return "", "", err
	}
	core.LogDecision(givenName, "backups on removal").Str("choice", "keep").Str("reason", "backups are deleted only when asked to").
		Str("folder", aside).Msgf("Kept the backups of %s in %s.", givenName, aside)
	return aside, "", nil
}

// RemoteLoginsKeptNotice says what of a removed instance's credentials
// stays in the credentials file under key (see keepNeededCredentials):
// the logins of its remote places, the password of its archives, the keys
// of its encrypted snapshots, and how to drop them.
func RemoteLoginsKeptNotice(givenName, key string) string {
	var parts []string
	if c, err := core.ReadCredentials(); err == nil {
		entry := c.Of(key)
		if len(entry.Places) > 0 {
			parts = append(parts, "the logins of the remote places")
		}
		if entry.ArchivePassword != "" {
			parts = append(parts, "the archive password")
		}
		if len(entry.BackupKeys) > 0 {
			parts = append(parts, "the keys of the encrypted snapshots")
		}
	}
	what := "their credentials"
	switch n := len(parts); {
	case n == 1:
		what = parts[0]
	case n > 1:
		what = strings.Join(parts[:n-1], ", ") + " and " + parts[n-1]
	}
	return core.ToSprintf("For the backups of %s that stay, %s were kept in %s under the key %s: %s deletes nothing at a remote place or in a folder chosen for backups, and those backups can't be reached or opened without them. To drop them once those backups are gone, run `%s system maintain credentials forget %s` (or use the dashboard's list of kept logins); keep a copy of the file first.",
		givenName, what, core.CredentialsPath(), key, core.NameCLI, core.CommandForCLI, key)
}
