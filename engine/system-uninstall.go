package engine

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

// AdvancedUninstall handles uninstallation procedures by removing all
// instances, settings and logs. The backups of the instances stay: each
// instance's removal moves them aside (instances/<name>.removed-<YYYYMMDD-HHMMSS>/),
// and those folders are all that is left in instances/.
func AdvancedUninstall(removeLogfile bool) {
	done := core.ActionStart("uninstall", "")
	defer func() { done(nil, recover()) }()
	existingInstances := core.AllInstances()
	if len(existingInstances) > 0 {
		idx := core.ElementInSlice(core.CurrentInstance, &existingInstances)
		if idx >= 0 {
			existingInstances[idx] = existingInstances[len(existingInstances)-1]
			existingInstances[len(existingInstances)-1] = core.CurrentInstance
		}
		for _, inst := range existingInstances {
			core.LogInfo("Removing instance called %s.", inst)
			if err := InstanceRemove(inst, true); err != nil {
				core.LogFatal(err, "Uninstall failed while removing the instance %s", inst)
			}
		}
	}
	if core.DryRun() {
		suffix := ""
		if removeLogfile {
			suffix = ", and the log file"
		}
		core.LogInfo("[DRY-RUN] would delete the `%s` folder but the kept backups, the configuration file %s%s", core.InstancesWord, core.Conf.ConfigFileUsed(), suffix)
		return
	}
	removeWorkFolderServices(append([]string{core.InstallationID()}, core.InstallationPreviousIDs()...))
	removeInstancesFolderButBackups()
	if err := pathlib.NewPath(core.Conf.ConfigFileUsed()).Remove(); err != nil {
		core.LogWarn(err, "Failed to delete the configuration file: %s.", core.Conf.ConfigFileUsed())
	}
	// the installation's identity and this folder's daily jobs go with it
	if err := os.Remove(core.InstallationFilePath()); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "Failed to delete %s.", core.InstallationFilePath())
	}
	// the record of the images this installation referenced (the CLI read
	// it before, to offer the images)
	if err := os.Remove(core.ImageRecordPath()); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "Failed to delete %s.", core.ImageRecordPath())
	}
	// and the memory of failed scheduled jobs
	for _, name := range []string{core.PatchFeedCacheFilename, core.PatchFeedStateFilename} {
		if err := os.Remove(core.WorkDir.Join(name).String()); err != nil && !os.IsNotExist(err) {
			core.LogWarn(err, "Failed to delete %s.", name)
		}
	}
	if err := os.Remove(core.CronFailuresPath()); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "Failed to delete %s.", core.CronFailuresPath())
	}
	if err := SetInstallationSchedule(false); err != nil {
		core.LogWarn(err, "Could not remove the daily check of the installation key from the scheduled jobs.")
	}
	if err := SetTelemetrySchedule(false); err != nil {
		core.LogWarn(err, "Could not remove the daily telemetry job from the scheduled jobs.")
	}
	// whatever else still runs in this folder (a job of an older chemOrc, or
	// one a failed removal left): a clean uninstall leaves no cron job behind
	if dir, err := filepath.Abs(core.WorkDir.String()); err == nil {
		if _, err := core.RemoveCronJobsInFolder(dir); err != nil {
			core.LogWarn(err, "Could not check the scheduled jobs for other jobs of %s; on Linux and macOS look for CHEMORC blocks with `crontab -l`, on Windows for tasks in the chemOrc folder of the Task Scheduler.", dir)
		}
	}
	// the backup keys stay, like the backups they open
	if keys := core.WorkDir.Join(core.BackupKeysFolder).String(); core.ExistingDir(keys) {
		core.LogDecision("", "backup keys").Str("choice", "kept").Str("folder", keys).
			Msgf("The backup keys in %s are kept: the encrypted backups can't be restored without them.", keys)
	}
	core.LogInfo("%s was successfully uninstalled.", core.NameCLI)
	if removeLogfile {
		for _, name := range core.LogFileNames() {
			// every rotated file, compressed or not, and the warn file go with it
			if err := core.WorkDir.Join(name).Remove(); err != nil && name == core.LogFilename {
				core.LogWarn(err, "Failed to delete the log file: %s.", core.LogFilename)
			}
		}
		_ = core.WorkDir.Join(core.LogLockFilename).Remove()
	}
	// the lock files go last: this process holds them until here
	for _, lock := range uninstallLockFiles() {
		if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
			core.LogDebugErr(err, "Could not delete the lock file %s", lock)
		}
	}
}

// removeInstancesFolderButBackups deletes what is left in instances/ after
// every instance was removed, but the backups kept aside
// (core.IsRemovedFolder); the folder itself goes only when nothing is
// kept in it.
func removeInstancesFolderButBackups() {
	dir := core.WorkDir.Join(core.InstancesWord)
	entries, err := os.ReadDir(dir.String())
	if err != nil {
		if !os.IsNotExist(err) {
			core.LogWarn(err, "Failed to read the `%s` folder.", core.InstancesWord)
		}
		return
	}
	var kept []string
	for _, e := range entries {
		if e.IsDir() && core.IsRemovedFolder(e.Name()) {
			kept = append(kept, e.Name())
			continue
		}
		if err := dir.Join(e.Name()).RemoveAll(); err != nil {
			core.LogWarn(err, "Failed to delete %s in the `%s` folder.", e.Name(), core.InstancesWord)
		}
	}
	if len(kept) == 0 {
		if err := dir.Remove(); err != nil {
			core.LogWarn(err, "Failed to delete the `%s` folder.", core.InstancesWord)
		}
		return
	}
	core.LogInfo("The backups of the removed instances are kept in %s: %s. Delete them when they are no longer needed.", dir, strings.Join(kept, ", "))
}

// removeWorkFolderServices takes every companion (core.Companions)
// down with its volumes and deletes its folder, removes what of it is left
// by label (removeCompanionLeftovers), and removes the networks chemOrc
// made outside compose for this installation (the per-instance proxy
// networks, labelled with its id). Failures are logged; the uninstall goes
// on.
func removeWorkFolderServices(installationIDs []string) {
	for _, c := range core.Companions {
		dir := c.Dir()
		if core.ExistingFile(c.ComposePath()) {
			if err := core.CallVirtualizerDir(dir.String(), []string{"compose", "down", "--volumes", "--remove-orphans", "--timeout", core.StopTimeoutSeconds}); err != nil {
				core.LogWarn(err, "Could not take down chemOrc's %s service; remove it with `docker compose down` in %s.", c.Name, dir)
			}
		}
		if exists, _ := dir.Exists(); exists {
			if err := dir.RemoveAll(); err != nil {
				core.LogWarn(err, "Failed to delete the folder %s.", dir)
			} else {
				core.LogInfo("Removed chemOrc's %s service and its folder.", c.Name)
			}
		}
		removeCompanionLeftovers(c, installationIDs)
	}
	for _, installationID := range installationIDs {
		if installationID == "" {
			continue
		}
		out, err := core.ExecCommand(nil, core.Virtualizer, "network", "ls", "-q", "--filter", "label="+core.InstallationLabel+"="+installationID)
		if err != nil {
			core.LogWarn(err, "Could not list the networks of this installation; look for networks labelled %s=%s.", core.InstallationLabel, installationID)
			continue
		}
		for _, id := range strings.Fields(string(out)) {
			if err := core.CallVirtualizer([]string{"network", "rm", id}); err != nil {
				core.LogWarn(err, "Could not remove the network %s of this installation.", id)
			} else {
				core.LogInfo("Removed the network %s of this installation.", id)
			}
		}
	}
}

// companionLeftoverKinds are what removeCompanionLeftovers looks for: the
// list command and the remove command of each kind, containers first (a
// volume or network still in use can't go).
var companionLeftoverKinds = []struct {
	what         string
	list, remove []string
}{
	{"container", []string{"ps", "-a", "-q"}, []string{"rm", "-f"}},
	{"volume", []string{"volume", "ls", "-q"}, []string{"volume", "rm"}},
	{"network", []string{"network", "ls", "-q"}, []string{"network", "rm"}},
}

// removeCompanionLeftovers removes the containers, volumes and networks of
// c that its compose file no longer names (an old proxy type's, a renamed
// project's, a companion whose folder was deleted by hand): those labelled
// with one of its components (ComponentLabel) and one of this
// installation's ids, never another installation's.
func removeCompanionLeftovers(c *core.Companion, installationIDs []string) {
	for _, kind := range companionLeftoverKinds {
		for _, id := range installationIDs {
			if id == "" {
				continue
			}
			for _, component := range c.Components() {
				args := append(append([]string{}, kind.list...), "--filter", "label="+core.ComponentLabel+"="+component, "--filter", "label="+core.InstallationLabel+"="+id)
				out, err := core.ExecCommand(nil, core.Virtualizer, args...)
				if err != nil {
					core.LogWarn(err, "Could not list the %ss of chemOrc's %s service; look for %ss labelled %s=%s.", kind.what, c.Name, kind.what, core.ComponentLabel, component)
					continue
				}
				for _, ref := range strings.Fields(string(out)) {
					if err := core.CallVirtualizer(append(append([]string{}, kind.remove...), ref)); err != nil {
						core.LogWarn(err, "Could not remove the %s %s of chemOrc's %s service.", kind.what, ref, c.Name)
					} else {
						core.LogInfo("Removed the %s %s of chemOrc's %s service.", kind.what, ref, c.Name)
					}
				}
			}
		}
	}
}

// uninstallLockFiles are the lock files chemOrc keeps next to chem_orc.yml.
func uninstallLockFiles() []string {
	cfg := core.Conf.ConfigFileUsed()
	dir := filepath.Dir(cfg)
	// the pre-hidden names go too, in case an older run left them
	return []string{
		core.SidecarLockPath(cfg), filepath.Join(dir, core.ConfigLockFilename), filepath.Join(dir, core.OpsLockFilename),
		cfg + core.LockFileSuffix, filepath.Join(dir, "chem_orc"+core.LockFileSuffix), filepath.Join(dir, "chem_orc.ops"+core.LockFileSuffix),
	}
}
