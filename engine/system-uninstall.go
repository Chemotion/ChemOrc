package engine

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// AdvancedUninstall handles uninstallation procedures by removing all
// instances, settings and logs. The backups of the instances stay: each
// instance's removal moves them aside (instances/<name>.removed-<YYYYMMDD-HHMMSS>/),
// and those folders are all that is left in instances/.
func AdvancedUninstall(removeLogfile bool) (err error) {
	done := core.ActionStart("uninstall", "")
	defer func() { done(err, recover()) }()
	existingInstances := core.AllInstances()
	if len(existingInstances) > 0 {
		idx := core.ElementInSlice(core.CurrentInstance, &existingInstances)
		if idx >= 0 {
			existingInstances[idx] = existingInstances[len(existingInstances)-1]
			existingInstances[len(existingInstances)-1] = core.CurrentInstance
		}
		for _, inst := range existingInstances {
			core.LogInfo("Removing instance called %s.", inst)
			if errRemove := InstanceRemove(inst, true); errRemove != nil {
				return core.ToError("uninstall stopped while removing the instance %s (nothing else was deleted): %w", inst, errRemove)
			}
		}
	}
	if core.DryRun() {
		suffix := ""
		if removeLogfile {
			suffix = ", and the log file"
		}
		core.LogInfo("[DRY-RUN] would delete the `%s` folder but the kept backups, the configuration file %s%s", core.InstancesWord, core.Conf.ConfigFileUsed(), suffix)
		for _, c := range core.Companions {
			if exists, _ := core.PathExists(c.Dir()); exists {
				core.LogInfo("[DRY-RUN] would take down chemOrc's %s service and delete its folder %s", c.Name, c.Dir())
			}
		}
		if settings, ok := proxy.ReadProxySettings(); ok && settings.SSL == core.SSLCustom {
			core.LogInfo("[DRY-RUN] would copy your own certificate of the proxy to a new `%s*` folder before deleting the proxy's folder", core.ProxyCertificatesFolderPrefix)
		}
		return nil
	}
	removeWorkFolderServices(append([]string{core.InstallationID()}, core.InstallationPreviousIDs()...))
	removeInstancesFolderButBackups()
	if err := os.Remove(core.Conf.ConfigFileUsed()); err != nil {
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
	// and the patch feed's cache and state
	for _, name := range []string{core.PatchFeedCacheFilename, core.PatchFeedStateFilename} {
		if err := os.Remove(core.WorkPath(name)); err != nil && !os.IsNotExist(err) {
			core.LogWarn(err, "Failed to delete %s.", name)
		}
	}
	parcel.RemoveLeftoverDownloads()
	// and the memory of failed scheduled jobs
	if err := os.Remove(core.CronFailuresPath()); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "Failed to delete %s.", core.CronFailuresPath())
	}
	// and the record of the saved copy of the credentials file
	if err := os.Remove(core.CredentialsSavedPath()); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "Failed to delete %s.", core.CredentialsSavedPath())
	}
	if err := SetInstallationSchedule(false); err != nil {
		core.LogWarn(err, "Could not remove the daily check of the installation key from the scheduled jobs.")
	}
	if err := SetTelemetrySchedule(false); err != nil {
		core.LogWarn(err, "Could not remove the daily telemetry job from the scheduled jobs.")
	}
	// whatever else still runs in this folder (a job of an older chemOrc, or
	// one a failed removal left): a clean uninstall leaves no cron job behind
	if dir, err := filepath.Abs(core.WorkDir); err == nil {
		if _, err := core.RemoveCronJobsInFolder(dir); err != nil {
			core.LogWarn(err, "Could not check the scheduled jobs for other jobs of %s; on Linux and macOS look for CHEMORC blocks with `crontab -l`, on Windows for tasks in the chemOrc folder of the Task Scheduler.", dir)
		}
	}
	keepCredentialsFile()
	history.RemoveAtUninstall()
	core.LogInfo("%s was successfully uninstalled.", core.NameCLI)
	if removeLogfile {
		for _, name := range core.LogFileNames() {
			// every rotated file, compressed or not, and the warn file go with it
			if err := os.Remove(core.LogPath(name)); err != nil && name == core.LogFilename {
				core.LogWarn(err, "Failed to delete the log file: %s.", core.LogDisplayName)
			}
		}
		_ = os.Remove(core.LogPath(core.LogLockFilename))
		// the folder goes if nothing else is in it
		_ = os.Remove(core.WorkPath(core.LogFolder))
	}
	// the lock files go last: this process holds them until here
	for _, lock := range uninstallLockFiles() {
		if err := os.Remove(lock); err != nil && !os.IsNotExist(err) {
			core.LogDebugErr(err, "Could not delete the lock file %s", lock)
		}
	}
	return nil
}

// keepCredentialsFile keeps the credentials file, like the backups it
// opens, and says so, without the secrets of the alerts; one that no backup
// needs goes.
func keepCredentialsFile() {
	path := core.CredentialsPath()
	if !core.ExistingFile(path) {
		return
	}
	c, err := core.ReadCredentials()
	if err == nil && c.Alerts != (core.AlertCredentials{}) {
		// no job is left to tell about
		if err := core.UpdateCredentials("removed the secrets of the alerts", func(c *core.Credentials) error {
			c.Alerts = core.AlertCredentials{}
			return nil
		}); err != nil {
			core.LogWarn(err, "Could not remove the e-mail password and the webhook of the alerts from %s", path)
		}
	}
	if err == nil && len(c.Instances) == 0 {
		if err := os.Remove(path); err != nil {
			core.LogWarn(err, "Failed to delete %s, which no backup needs.", path)
		} else {
			core.LogDecision("", "credentials file").Str("choice", "deleted").Str("file", path).Str("reason", "no backup needs it").
				Msgf("Deleted %s: it held nothing a backup needs.", path)
		}
		_ = os.Remove(core.SidecarLockPath(path))
		return
	}
	core.LogDecision("", "credentials file").Str("choice", "kept").Str("file", path).Str("reason", "the kept backups need it").
		Msgf("%s is kept: the kept backups, their remote places, archives and encrypted snapshots can't be opened without it. %s", path, core.CredentialsLossWarning)
}

// removeInstancesFolderButBackups deletes what is left in instances/ after
// every instance was removed, but the backups kept aside
// (core.IsRemovedFolder); the folder itself goes only when nothing is
// kept in it.
func removeInstancesFolderButBackups() {
	dir := core.WorkPath(core.InstancesWord)
	entries, err := os.ReadDir(dir)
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
		if err := removeFolderTree(core.JoinPath(dir, e.Name())); err != nil {
			core.LogWarn(err, "Failed to delete %s in the `%s` folder.", e.Name(), core.InstancesWord)
		}
	}
	if len(kept) == 0 {
		if err := os.Remove(dir); err != nil {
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
// networks, labelled with its id). Helper containers an interrupted run left
// behind go first: they may hold a volume. Failures are logged; the uninstall goes
// on.
func removeWorkFolderServices(installationIDs []string) {
	core.RemoveLeftoverHelpers("", installationIDs...)
	for _, c := range core.Companions {
		dir := c.Dir()
		if core.ExistingFile(c.ComposePath()) {
			if err := core.CallVirtualizerDir(dir, []string{"compose", "down", "--volumes", "--remove-orphans", "--timeout", core.StopTimeoutSeconds}); err != nil {
				core.LogWarn(err, "Could not take down chemOrc's %s service; remove it with `docker compose down` in %s.", c.Name, dir)
			}
		}
		if exists, _ := core.PathExists(dir); exists {
			if c == core.ProxyCompanion && !keepCustomCertificate() {
				core.LogWarn(core.ToError("your certificate could not be copied"), "The folder %s stays; copy ssl/cert.pem and ssl/key.pem out of it yourself, then delete it.", dir)
				removeCompanionLeftovers(c, installationIDs)
				continue
			}
			if err := removeFolderTree(dir); err != nil {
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
		for id := range strings.FieldsSeq(string(out)) {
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
				for ref := range strings.FieldsSeq(string(out)) {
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
	// the names without a leading dot go too
	return []string{
		core.SidecarLockPath(cfg), core.SidecarLockPath(core.ImageRecordPath()), filepath.Join(dir, core.ConfigLockFilename), filepath.Join(dir, core.OpsLockFilename),
		cfg + core.LockFileSuffix, filepath.Join(dir, "chem_orc"+core.LockFileSuffix), filepath.Join(dir, "chem_orc.ops"+core.LockFileSuffix),
	}
}

// removeFolderTree deletes dir with everything in it. When that fails for
// lack of permission (containers wrote root-owned files into it), it hands the
// folder to the current user through a short container, as chemOrc does
// elsewhere for such files (core.ClaimFolderTree), and deletes it again.
func removeFolderTree(dir string) error {
	err := os.RemoveAll(dir)
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}
	core.LogDecision("", "uninstall").Str("folder", dir).Str("choice", "claim, then delete").
		Msg("Files in the folder belong to another user; handing them to the current user to delete them.")
	if errClaim := core.ClaimFolderTree(dir); errClaim != nil {
		return core.ToError("%w; and the files could not be made yours: %w", err, errClaim)
	}
	return os.RemoveAll(dir)
}

// keepCustomCertificate copies the user's own certificate and key of the
// proxy (SSL type custom) into a new folder of the work folder, owned by the
// current user, before the proxy's folder is deleted, and says so. Let's
// Encrypt and self-signed certificates are not kept. It returns false when
// the files could not be copied: the proxy's folder must then stay.
func keepCustomCertificate() bool {
	// a folder of the same second (two uninstalls in a row) is never reused
	dest := core.WorkPath(core.ProxyCertificatesFolderPrefix + time.Now().Format(core.FileStampLayout))
	for n := 2; core.ExistingDir(dest); n++ {
		dest = core.WorkPath(core.ProxyCertificatesFolderPrefix + time.Now().Format(core.FileStampLayout) + core.ToSprintf("-%d", n))
	}
	saved, err := proxy.SaveCustomCertificate(dest)
	if err != nil {
		core.LogWarn(err, "Could not copy your own certificate of the proxy out of its folder.")
		return false
	}
	if len(saved) > 0 {
		core.LogInfo("The proxy served a certificate of your own: its files %s were copied to %s (readable by you only). Let's Encrypt certificates are not kept.", strings.Join(saved, " and "), dest)
	}
	return true
}
