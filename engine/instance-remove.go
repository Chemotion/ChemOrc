package engine

import (
	"os"
	"path/filepath"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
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
// they go too. The containers are stopped first, then the backups are moved
// aside, and only then anything is deleted: when keeping the backups fails,
// the instance is off and whole.
func RemoveInstance(givenName string, force, withBackups bool) (keptIn string, err error) {
	done := core.ActionStart("instance remove", givenName)
	defer func() { done(err, recover()) }()
	defer core.HoldInterrupt("removal of " + givenName)(&err)
	name := core.GetInternalName(givenName)
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()
	halt := []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds}
	if force {
		halt = []string{"compose", "kill"}
	}
	if errHalt := core.CallVirtualizerDir(instanceDir, halt); errHalt != nil {
		return "", core.ToError("failed to stop the containers of instance %s, nothing was removed: %w", givenName, errHalt)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would keep the backups of %s (unless asked to delete them), remove its containers, volumes, networks and folder `%s` and delete its config entry", givenName, instanceDir)
		return "", nil
	}
	if withBackups {
		core.LogDecision(givenName, "backups on removal").Str("choice", "delete").Str("reason", "asked to (--with-backups)").
			Msgf("The backups of %s go with it, as asked.", givenName)
	} else if keptIn, err = moveBackupsAside(givenName, name); err != nil {
		return "", core.ToError("could not keep the backups of %s, so nothing was removed: it is off, and its data and backups are all still there; turn it on again to use it, or fix the problem and repeat the removal: %w", givenName, err)
	}
	// containers and volumes in one call: the volumes without a name are
	// found only through their containers
	if errDown := core.CallVirtualizerDir(instanceDir, []string{"compose", "down", "--remove-orphans", "--volumes"}); errDown == nil {
		core.LogDebug("Successfully removed the containers and volumes of instance called %s.", givenName)
	} else if keptIn != "" {
		return keptIn, core.ToError("failed to remove the containers and volumes of instance %s; its backups are kept in %s: %w", givenName, keptIn, errDown)
	} else {
		return "", core.ToError("failed to remove the containers and volumes of instance %s: %w", givenName, errDown)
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
		if deleteFolder := core.WorkDir.Join(core.InstancesWord, name).RemoveAll(); deleteFolder == nil {
			core.LogDebug("Successfully removed named instance folder associated with %s.", givenName)
		} else {
			return keptIn, core.ToError("failed to delete associated folder `%s` in `%s`", name, core.InstancesWord)
		}
	} else {
		return keptIn, core.ToError("failed to remove the `shared` associated with instance %s; you may require admin privileges to remove it: %w", givenName, errShared)
	}
	// Delete just this instance's key from the raw map. Unmarshalling into
	// map[string]Instance and setting that back would write the struct's Go
	// field names (shibbolethappid, accessaddress - shibbolethappid fails the
	// schema, so every later command dies) and drop every key the struct
	// doesn't declare, such as resticPassword (orphaning the restic repo).
	// (Replace, not a smaller map Set: Viper's write would take the
	// section back from the file it read.)
	if err = core.Conf.Replace(core.JoinKey(core.InstancesWord, givenName), nil); err != nil {
		return keptIn, core.ToError("could not forget %s: %w", givenName, err)
	}
	if err = core.WriteConfig(false); err != nil {
		return keptIn, core.ToError("fail to rewrite configuration file: %w", err)
	}
	// nor what the patch feed check found for it
	patch.ForgetFeedState(givenName)
	// a removed instance leaves no scheduled job behind
	if errCron := core.RemoveInstanceCronJobs(name); errCron != nil {
		core.LogWarn(errCron, "Could not remove the scheduled jobs of %s; remove its CHEMORC blocks with `crontab -e` (Windows: its tasks in the chemOrc folder of the Task Scheduler).", givenName)
	}
	return keptIn, nil
}

// moveBackupsAside moves the backup/ and archive/ folders of an instance
// (internal name) to instances/<internal>.removed-<YYYYMMDD-HHMMSS>/ — a new folder,
// numbered when one of that day exists — and returns it; "" when the
// instance has no backups (no folders, or only empty ones: nothing is
// kept). A folder moved before a later one fails is moved back.
func moveBackupsAside(givenName, internal string) (string, error) {
	var keep []string
	for _, folder := range core.BackupExcludedFolders {
		dir := core.WorkDir.Join(core.InstancesWord, internal, folder).String()
		entries, err := os.ReadDir(dir)
		switch {
		case err == nil && len(entries) > 0:
			keep = append(keep, folder)
		case err != nil && !os.IsNotExist(err):
			return "", err
		}
	}
	if len(keep) == 0 {
		core.LogDecision(givenName, "backups on removal").Str("choice", "none").Str("reason", "the instance has no backups").
			Msgf("%s has no backups to keep.", givenName)
		return "", nil
	}
	base := core.WorkDir.Join(core.InstancesWord, internal+core.RemovedFolderInfix+removeNow().Format(core.FileStampLayout)).String()
	aside := base
	for n := 2; ; n++ {
		_, err := os.Lstat(aside)
		if os.IsNotExist(err) {
			break
		}
		if err != nil { // not readable: every other name fails the same way
			return "", err
		}
		aside = core.ToSprintf("%s-%d", base, n)
	}
	if err := os.Mkdir(aside, 0700); err != nil {
		return "", err
	}
	// The archive can't be opened without its password, which goes from
	// chem_orc.yml with the instance: it stays with the archive.
	archive := core.InstanceArchiveDir(internal)
	if core.ExistingDir(archive) {
		if err := backup.SaveArchivePassword(givenName, archive); err != nil {
			_ = os.Remove(aside)
			return "", core.ToError("could not put the password of the archive into %s: %w", archive, err)
		}
	}
	var moved []string
	for _, folder := range keep {
		from := core.WorkDir.Join(core.InstancesWord, internal, folder).String()
		if err := os.Rename(from, filepath.Join(aside, folder)); err != nil {
			for _, back := range moved {
				_ = os.Rename(filepath.Join(aside, back), core.WorkDir.Join(core.InstancesWord, internal, back).String())
			}
			_ = os.Remove(aside)
			return "", err
		}
		moved = append(moved, folder)
	}
	core.LogDecision(givenName, "backups on removal").Str("choice", "keep").Str("reason", "backups are deleted only when asked to").
		Str("folder", aside).Msgf("Kept the backups of %s in %s.", givenName, aside)
	return aside, nil
}
