package backup

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// ResticSnapshotInfo represents the JSON structure returned by restic snapshots --json
type ResticSnapshotInfo struct {
	ID       string    `json:"id"`
	Time     time.Time `json:"time"`
	Paths    []string  `json:"paths"`
	Hostname string    `json:"hostname"`
	Username string    `json:"username"`
	Tags     []string  `json:"tags,omitempty"`
	// Keep and Reason: whether the instance's retention keeps the archive,
	// and why (markArchives); set by ResticSnapshots.
	Keep   bool   `json:"keep"`
	Reason string `json:"reason"`
	// Where the archive is (core.BackupWhere*), as the listing that
	// returned it knows; "" when it can't tell.
	Where string `json:"where"`
	// Key is the same for an archive and its copy at another place, which
	// has an ID of its own (archiveKey).
	Key string `json:"key"`
}

// markArchives marks, in archives (newest first), which ones the retention r
// keeps at now, by the rules that mark the snapshots (markRetention); the
// newest archive is always kept, whatever r says.
func markArchives(archives []ResticSnapshotInfo, now time.Time, r Retention) {
	asSets := make([]SnapshotInfo, len(archives))
	for i, a := range archives {
		asSets[i] = SnapshotInfo{TimestampStr: a.ID, Time: a.Time, Full: true}
	}
	markRetention(asSets, now, r)
	for i := range archives {
		archives[i].Keep, archives[i].Reason = asSets[i].Keep, asSets[i].Reason
	}
	if len(archives) > 0 && strings.HasPrefix(archives[0].Reason, "Newest restorable snapshot") {
		archives[0].Reason = "Newest archive (always kept)" + strings.TrimPrefix(archives[0].Reason, "Newest restorable snapshot (always kept)")
	}
}

// resticRepoDir is the host folder of an instance's restic repository.
func resticRepoDir(name string) string {
	return core.InstanceArchiveDir(name)
}

// resticRepoExists reports whether the instance already has the restic
// repository its archives are made in: `restic init` writes the
// repository's "config" file. One elsewhere, when the archives are kept
// only there, was made, or found, when its location was saved.
func resticRepoExists(name string) bool {
	if l, elsewhere := readPlace(name, core.BackupKindArchive); elsewhere && (l == nil || !l.Local) {
		return true
	}
	return core.ExistingFile(filepath.Join(resticRepoDir(name), "config"))
}

// archivePrimaryPlace is the place the archives of the instance folder
// name are made at: nil for its archive folder, also when they are copied to
// a remote place from there.
func archivePrimaryPlace(name string) (*RemotePlace, error) {
	l, err := placeIn(name, core.BackupKindArchive)
	if l != nil && l.Local {
		return nil, nil
	}
	return l, err
}

// resticCopyPrivate streams src to a new owner-only (0600) file dst: a database
// dump holds every user's data, and can be too large to read into memory.
func resticCopyPrivate(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err = out.Close(); err != nil {
		_ = os.Remove(dst)
	}
	return err
}

// resticIsDir reports whether path is a directory.
func resticIsDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// ArchivePassword is the instance's archive password, from the credentials
// file (core.CredentialsFilename); "" when it has none.
func ArchivePassword(givenName string) string {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return ""
	}
	return archivePasswordOf(name)
}

// archivePasswordOf is the archive password of the instance folder name.
func archivePasswordOf(name string) string {
	c, err := core.ReadCredentials()
	if err != nil {
		core.LogDebugErr(err, "No archive password of %s", name)
		return ""
	}
	return c.Of(name).ArchivePassword
}

// SetArchivePasswordOf makes pass the archive password of the instance
// folder name in the credentials file.
func SetArchivePasswordOf(name, pass string) error {
	return core.UpdateInstanceCredentials(name, "archive password", func(c *core.InstanceCredentials) error {
		c.ArchivePassword = pass
		return nil
	})
}

// GetResticPassword returns the instance's restic repository password, from
// the credentials file. A missing password is generated (and saved there
// before it is used) only when create is set AND no repository exists yet:
// a new password can never open an existing repository, so regenerating it
// would orphan every archive in it.
func GetResticPassword(givenName string, create bool) (string, error) {
	name := core.GetInternalName(givenName)
	if pass := archivePasswordOf(name); pass != "" {
		return pass, nil
	}
	if _, err := core.ReadCredentials(); err != nil {
		return "", core.ToError("the archive password of %s can't be read: %w", givenName, err)
	}
	if core.DryRun() {
		// nothing is run with it, and nothing is saved
		return "dry-run-password", nil
	}
	if resticRepoExists(name) {
		return "", core.ToError("the restic archive repository %s exists, but %s holds no password of %s. A new password cannot open the existing archives: put your copy of %s back. To start a new repository instead, move %s away first", resticRepoDir(name), core.CredentialsPath(), name, core.CredentialsFilename, resticRepoDir(name))
	}
	if !create {
		return "", core.ToError("instance %s has no restic archive repository yet", givenName)
	}
	pass := core.GetNewPassword()
	// never initialise a repository whose password is not saved
	if err := SetArchivePasswordOf(name, pass); err != nil {
		return "", core.ToError("could not save the new restic repository password: %w", err)
	}
	core.LogInfo("%s", ArchivePasswordNotice(givenName, true))
	// the password is the key of the archive: the same rule as encrypted sets
	core.LogWarn(nil, "%s", core.CredentialsLossWarning)
	return pass, nil
}

// ArchivePasswordNotice says where the archive password of givenName is and
// what it is for (made: it was just made).
func ArchivePasswordNotice(givenName string, made bool) string {
	when := "The archive password of " + givenName + " is"
	if made {
		when = "Made the password of the new archive of " + givenName + "; it is"
	}
	return core.ToSprintf("%s kept in %s, and nowhere else. It is needed to open the archive: keep a copy of that file apart from the backups.",
		when, core.CredentialsPath())
}

// resticPasswordFile writes the password to a fresh owner-only (0600) file in
// dir and returns its path and a function that removes it. The password
// reaches restic through this file (--password-file), never through the
// docker argv: argv is visible to every local user (`ps`) and is written to
// chem_orc.log in debug mode. In dry-run mode no file is written.
func resticPasswordFile(dir, password string) (path string, remove func(), err error) {
	if core.DryRun() {
		return filepath.Join(dir, core.ResticPasswordScratchPrefix+"dry-run"), func() {}, nil
	}
	removeSecretLeftovers()
	f, err := os.CreateTemp(dir, core.ResticPasswordScratchPrefix+"*") // created 0600
	if err != nil {
		return "", nil, core.ToError("failed to create the restic password file: %w", err)
	}
	path = f.Name()
	remove = func() { _ = os.Remove(path) }
	if _, err = f.WriteString(password); err == nil {
		err = f.Close()
	} else {
		_ = f.Close()
	}
	if err != nil {
		remove()
		return "", nil, core.ToError("failed to write the restic password file: %w", err)
	}
	return path, remove, nil
}

// RunResticCommand runs restic against the instance's existing repository in
// a throwaway container: `docker run --rm -v <repo>:/repo -v <password
// file>:<ResticPasswordMount>:ro <mounts> restic/restic -r /repo
// --password-file <ResticPasswordMount> <resticArgs>`.
// Dry-run: runRestic skips the repository folder and the password file, and
// the docker command goes through the ExecCommand seam, which only logs it.
func RunResticCommand(givenName string, resticArgs []string, customMounts []string) (string, error) {
	return runRestic(givenName, false, resticArgs, customMounts)
}

// runRestic is runResticCommand; createRepo lets it generate the repository
// password (only `restic init` passes true).
func runRestic(givenName string, createRepo bool, resticArgs []string, customMounts []string) (string, error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", core.ToError("invalid instance name")
	}
	repoDir := resticRepoDir(name)
	if !core.DryRun() {
		if err := os.MkdirAll(repoDir, 0700); err != nil {
			return "", core.ToError("failed to create restic repo dir: %w", err)
		}
	}
	password, err := GetResticPassword(givenName, createRepo)
	if err != nil {
		return "", err
	}
	location, err := archivePrimaryPlace(name)
	if err != nil {
		return "", err
	}
	return ResticRepo{Label: givenName, Dir: repoDir, Password: password, Location: location}.Run(resticArgs, customMounts)
}

// ensureResticRepoInitialized runs `restic init` when the instance has no
// repository yet. Only archiving calls it: listing and pruning never create a
// repository.
func ensureResticRepoInitialized(givenName string) error {
	if resticRepoExists(core.GetInternalName(givenName)) {
		return nil
	}
	core.LogInfo("Initializing restic repository for %s...", givenName)
	_, err := runRestic(givenName, true, []string{"init"}, nil)
	return err
}

// resticDumpDir is the host folder the instance mounts at /backup, where the
// a one-off eln container's `chemotion backup` writes its dumps.
func resticDumpDir(instanceDir string) string {
	mountSrc := GetBackupMountPath(instanceDir)
	if filepath.IsAbs(mountSrc) {
		return mountSrc
	}
	return filepath.Clean(filepath.Join(instanceDir, mountSrc))
}

// resticListDumps returns the database dumps (backup-*.sql.gz, regular files
// only: backup.sql.gz is a link to the newest) in dir, by name.
func resticListDumps(dir string) map[string]os.FileInfo {
	dumps := map[string]os.FileInfo{}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), "backup-") || !strings.HasSuffix(e.Name(), ".sql.gz") {
			continue
		}
		if info, err := e.Info(); err == nil {
			dumps[e.Name()] = info
		}
	}
	return dumps
}

// resticNewDump returns the newest dump in after that is not in before: the one
// the dump just written, never a leftover of an earlier run.
func resticNewDump(before, after map[string]os.FileInfo) string {
	newest := ""
	var newestTime time.Time
	for n, info := range after {
		if _, old := before[n]; old {
			continue
		}
		if newest == "" || info.ModTime().After(newestTime) {
			newest, newestTime = n, info.ModTime()
		}
	}
	return newest
}

// removeArchiveLeftovers removes what an archive that is cut short leaves: the
// dump that is not in before, the database in plain, and the folder with the
// compose files and keys. The host removes both: the folders are its own.
func removeArchiveLeftovers(name, dumpDir string, before map[string]os.FileInfo) {
	if dump := resticNewDump(before, resticListDumps(dumpDir)); dump != "" {
		if err := os.Remove(filepath.Join(dumpDir, dump)); err != nil {
			core.LogWarn(err, "Could not remove the database dump %s, which is not encrypted; remove it yourself", filepath.Join(dumpDir, dump))
		}
		_ = os.Remove(filepath.Join(dumpDir, "backup.sql.gz")) // the link to it
	}
	scratch, _ := filepath.Glob(filepath.Join(core.InstanceBackupDir(name), core.ArchiveComposeScratchPrefix+"*"))
	for _, dir := range scratch {
		_ = os.RemoveAll(dir)
	}
}

// resticDataSource returns what the eln service mounts at ElnDataDir — the
// ELN's user data (attachments, images) — as a `docker run -v` source: the
// Docker volume's real name (compose.orc.yml gives every volume an
// instance-specific name), or the absolute host path of a bind mount. It also
// says whether the source is a named volume.
func resticDataSource(instanceDir, name string) (source string, isVolume bool, err error) {
	return resticElnMount(instanceDir, name, core.ElnDataDir)
}

// resticElnMount is resticDataSource for any eln mount target.
func resticElnMount(instanceDir, name, target string) (source string, isVolume bool, err error) {
	key, err := elnMount(instanceDir, target)
	if err != nil {
		return "", false, err
	}
	if key == "" {
		return "", false, core.ToError("found no volume mounted at %s by the %s service in the compose file of %s", target, core.PrimaryService, instanceDir)
	}
	return resticVolumeSource(instanceDir, name, key)
}

// resticVolumeSource turns a mount's source key into a `docker run -v`
// source: an absolute or relative host path, or a named volume's real name.
func resticVolumeSource(instanceDir, name, key string) (source string, isVolume bool, err error) {
	if strings.HasPrefix(key, "/") || strings.HasPrefix(key, ".") || strings.HasPrefix(key, "~") {
		if filepath.IsAbs(key) {
			return key, false, nil
		}
		return filepath.Clean(filepath.Join(instanceDir, key)), false, nil
	}
	// a named volume: the name the compose files give it, else compose's
	// default <project>_<key>
	if n, errName := composeVolumeName(instanceDir, key); errName != nil {
		return "", false, errName
	} else if n != "" {
		return n, true, nil
	}
	return name + "_" + key, true, nil
}

// ResticBackup archives an instance into its restic repository (incremental,
// deduplicated). Each snapshot holds ResticArchiveRoot with:
//   - ResticArchiveInstance: the instance folder (compose files, .env, shared/,
//     services/), without its backups (BackupExcludedFolders) and shared/log;
//   - ResticArchiveDBDump: a database dump taken by a one-off eln container just before;
//   - ResticArchiveData: the ELN data volume (attachments, images);
//   - ResticArchiveInstallation: a copy of the installation's key;
//   - ResticArchiveCompose: the compose files and `docker compose config`
//     (WriteComposeArchive), as a snapshot set holds them;
//   - ResticArchiveLogs: the tails of the containers' logs;
//   - ResticArchiveSettings, ResticArchiveSecrets: the instance's section of
//     chem_orc.yml and the keys of the dump: an archive holds what a full
//     snapshot holds.
//
// Not archived: the database volume (the dump is its consistent copy; files
// of a running postgres are not), the app volume (rebuilt from the eln image),
// and the spectra volume (scratch space shared by spectra and msconvert).
func ResticBackup(givenName string) (err error) {
	done := core.ActionStart("archive", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return core.ToError("invalid instance name")
	}
	if err := CheckBackupMount(givenName); err != nil {
		return err
	}
	instanceDir := core.WorkPath(core.InstancesWord, name)

	dataSource, err := archivedDataSource(givenName, instanceDir, name)
	if err != nil {
		return err
	}
	if err := prepareArchiveRepo(givenName, name); err != nil {
		return err
	}

	// 1. A database dump, written by a one-off eln container into the /backup mount
	core.LogInfo("Creating database dump before archiving...")
	backupDir := resticDumpDir(instanceDir)
	if !core.DryRun() {
		if err := ensurePrivateFolder(backupDir); err != nil {
			return core.ToError("failed to create backup directory on host: %w", err)
		}
	}
	// The dump needs db: start it, and leave it as it was found, also when the archive fails: an archive of a stopped
	// instance (a scheduled one) must not leave its database running. Deferred
	// first, so it runs last, after the dump cleanup's `compose run`.
	running, err := core.RunningComposeServices(instanceDir)
	if err != nil {
		return err
	}
	stopDB := func() {
		if running[core.ServiceDB] {
			return
		}
		if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds, core.ServiceDB}); err != nil {
			core.LogWarn(err, "Could not stop the database of %s again after the archive", givenName)
		}
	}
	defer stopDB()
	before := resticListDumps(backupDir)
	if !core.DryRun() {
		removeOldScratchFolders(core.InstanceBackupDir(name), core.ArchiveComposeScratchPrefix)
		// a signal ends the process without the deferred clean-ups
		defer core.OnInterrupt("archive of "+givenName, func() {
			removeArchiveLeftovers(name, backupDir, before)
			stopDB()
		})()
	}
	dump, err := dumpForArchive(instanceDir, backupDir, before, running[core.ServiceDB])
	if err != nil {
		return err
	}
	// The dump is only needed inside the archive: remove it (and the
	// backup.sql.gz link to it) whatever happens next. The one-off eln container removes
	// it, because the dump belongs to its user, not necessarily to ours.
	defer func() {
		core.LogInfo("Cleaning up temporary database dump files...")
		_ = core.CallVirtualizerDir(instanceDir, compose.ElnOneOffArgv(nil, "sh", "-c", `rm -f "/backup/$1" /backup/backup.sql.gz`, "sh", dump))
	}()
	dumpPath := filepath.Join(backupDir, dump)
	if !core.DryRun() {
		if err := VerifyPgDump(dumpPath); err != nil {
			return core.ToError("the database dump %s is damaged, nothing archived: %w", dumpPath, err)
		}
	}

	// 2. restic backup of ResticArchiveRoot, each part mounted read-only
	core.LogInfo("Running incremental restic archive for %s...", givenName)
	mounts := []string{
		"-v", core.ToSprintf("%s:%s:ro", resticAbs(instanceDir), core.ResticArchiveInstance),
		"-v", core.ToSprintf("%s:%s:ro", resticAbs(dumpPath), core.ResticArchiveDBDump),
		"-v", core.ToSprintf("%s:%s:ro", dataSource, core.ResticArchiveData),
	}
	// and a copy of the installation's key, so that a lost key can be
	// recovered from any archive
	if installation := core.InstallationFilePath(); core.ExistingFile(installation) {
		mounts = append(mounts, "-v", core.ToSprintf("%s:%s:ro", resticAbs(installation), core.ResticArchiveInstallation))
	}
	// and the compose files with `docker compose config`, as in a snapshot
	// set, from a private file that goes again afterwards
	if !core.DryRun() {
		scratch, errScratch := os.MkdirTemp(core.InstanceBackupDir(name), core.ArchiveComposeScratchPrefix)
		if errScratch != nil {
			return core.ToError("could not prepare the compose files for the archive: %w", errScratch)
		}
		defer os.RemoveAll(scratch)
		private, err := archivePrivateFiles(givenName, instanceDir, scratch)
		if err != nil {
			return err
		}
		mounts = append(mounts, private...)
	}

	if _, err := RunResticCommand(givenName, archiveArgs(name, instanceDir, backupDir), mounts); err != nil {
		return core.ToError("restic backup failed: %w", err)
	}

	// Verify the repository right after archiving — fail loudly at creation
	// time rather than discovering a corrupt archive during a restore.
	core.LogInfo("Verifying archive integrity (restic check)...")
	if _, errCheck := RunResticCommand(givenName, []string{"check"}, nil); errCheck != nil {
		return core.ToError("archive was created but its integrity check FAILED — do not rely on this backup: %w", errCheck)
	}
	// its time, for the freshness check, which can't open the repository
	if err := WriteArchiveStamp(name, time.Now()); err != nil {
		core.LogWarn(err, "The archive of %s is done, but its time could not be recorded in %s; its age will show as unknown", givenName, core.ArchiveStampFilename)
	}

	core.LogDone("Restic backup completed successfully for %s.", "complete the restic backup of %s", givenName)
	return nil
}

// archivedDataSource is the source of the user data for a mount
// (resticDataSource): a volume that exists, or an absolute path.
func archivedDataSource(givenName, instanceDir, name string) (string, error) {
	dataSource, isVolume, err := resticDataSource(instanceDir, name)
	if err != nil {
		return "", core.ToError("cannot archive the user data: %w", err)
	}
	if !isVolume {
		return resticAbs(dataSource), nil
	}
	if _, errInspect := core.ExecCommand(nil, core.Virtualizer, "volume", "inspect", "--format", "{{.Name}}", dataSource); errInspect != nil {
		return "", core.ToError("the data volume %s of %s does not exist; start the instance once before archiving it: %w", dataSource, givenName, errInspect)
	}
	return dataSource, nil
}

// prepareArchiveRepo makes sure that there is room for an archive, and a
// repository that answers.
func prepareArchiveRepo(givenName, name string) error {
	// an archive kept elsewhere takes only the dump here
	primary, _ := archivePrimaryPlace(name)
	elsewhere := primary != nil
	if err := requireSnapshotSpace(givenName, "an archive of "+givenName, resticRepoDir(name), !elsewhere, false); err != nil {
		return err
	}

	if err := ensureResticRepoInitialized(givenName); err != nil {
		return core.ToError("failed to initialize restic repository: %w", err)
	}
	if elsewhere && !core.DryRun() {
		// before the dump, not after it
		repo, err := InstanceResticRepo(givenName)
		if err == nil {
			err = repo.answers()
		}
		if err != nil {
			return core.ToError("no archive of %s was made: %w", givenName, err)
		}
	}
	return nil
}

// dumpForArchive writes a database dump into backupDir, which held before,
// with a one-off eln container; dbRunning says that the database needs no
// start. It returns the name of the file.
func dumpForArchive(instanceDir, backupDir string, before map[string]os.FileInfo, dbRunning bool) (string, error) {
	if err := startDB(instanceDir, dbRunning); err != nil {
		return "", core.ToError("failed to start the database container: %w", err)
	}
	if err := waitDBReady(instanceDir); err != nil {
		return "", err
	}
	if err := core.CallVirtualizerDir(instanceDir, compose.ElnOneOffArgv([]string{"-e", "BACKUP_WHAT=db"}, "chemotion", "backup")); err != nil {
		return "", core.ToError("failed to create database dump for archive: %w", err)
	}
	dump := resticNewDump(before, resticListDumps(backupDir))
	if core.DryRun() {
		dump = "backup-<timestamp>.sql.gz"
	} else if dump == "" {
		return "", core.ToError("the database dump for the archive was not written to %s", backupDir)
	}
	return dump, nil
}

// archivePrivateFiles writes into scratch what an archive holds besides the
// files that are there: the compose files, the containers' logs, the
// settings and the keys, as in a full snapshot. It returns their mounts.
func archivePrivateFiles(givenName, instanceDir, scratch string) ([]string, error) {
	var mounts []string
	composeArchive := filepath.Join(scratch, "compose"+core.SnapshotComposeSuffix)
	if err := WriteComposeArchive(givenName, instanceDir, composeArchive); err != nil {
		return nil, core.ToError("could not prepare the compose files for the archive: %w", err)
	}
	mounts = append(mounts, "-v", core.ToSprintf("%s:%s:ro", resticAbs(composeArchive), core.ResticArchiveCompose))
	// and the tails of the containers' logs (an archive doesn't fail for them)
	logsArchive := filepath.Join(scratch, "logs"+core.SnapshotLogsSuffix)
	if written, err := WriteLogsArchive(givenName, logsArchive); err != nil {
		core.LogWarn(err, "Could not store the containers' logs of %s with the archive; it is complete without them", givenName)
	} else if written {
		mounts = append(mounts, "-v", core.ToSprintf("%s:%s:ro", resticAbs(logsArchive), core.ResticArchiveLogs))
	}
	// and, as in a full snapshot, the instance's settings and the keys
	// of the dump
	settings := filepath.Join(scratch, "settings"+core.SnapshotSettingsSuffix)
	if err := WriteSettingsFile(givenName, settings); err != nil {
		return nil, core.ToError("could not prepare the settings for the archive: %w", err)
	}
	mounts = append(mounts, "-v", core.ToSprintf("%s:%s:ro", resticAbs(settings), core.ResticArchiveSettings))
	if secrets, errSecrets := InstanceSecrets(givenName); errSecrets != nil {
		return nil, core.ToError("could not read the keys of %s for the archive: %w", givenName, errSecrets)
	} else if len(secrets) > 0 {
		secretsFile := filepath.Join(scratch, "keys"+core.SnapshotSecretsSuffix)
		if err := WriteSecretsFile(secretsFile, secrets); err != nil {
			return nil, core.ToError("could not prepare the keys for the archive: %w", err)
		}
		mounts = append(mounts, "-v", core.ToSprintf("%s:%s:ro", resticAbs(secretsFile), core.ResticArchiveSecrets))
	}
	return mounts, nil
}

// archiveArgs are the arguments of restic for an archive of the instance
// whose folder name is name; backupDir is where its dumps are written.
func archiveArgs(name, instanceDir, backupDir string) []string {
	// a fixed --host lets restic find the previous snapshot as its parent
	// never the backups themselves (BackupExcludedFolders), nor the logs
	resticArgs := []string{"backup", "--host", core.ArchiveHostPrefix + name, "--exclude", core.ResticArchiveInstance + "/shared/log"}
	for _, folder := range core.BackupExcludedFolders {
		resticArgs = append(resticArgs, "--exclude", core.ResticArchiveInstance+"/"+folder)
	}
	if rel, errRel := filepath.Rel(instanceDir, backupDir); errRel == nil && rel != "." && rel != core.InstanceBackupFolder && !strings.HasPrefix(rel, "..") {
		resticArgs = append(resticArgs, "--exclude", core.ResticArchiveInstance+"/"+filepath.ToSlash(rel))
	}
	return append(resticArgs, core.ResticArchiveRoot)
}

// resticAbs makes a bind-mount source absolute (WorkDir is relative): docker
// reads a relative -v source as a volume name on older releases.
func resticAbs(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// resticSnapshotIDPattern accepts a restic snapshot ID or its short form; it
// also keeps an ID from being read as an option by restic.
var resticSnapshotIDPattern = regexp.MustCompile(`^[0-9a-f]{8,64}$`)

// resticElnImage returns the eln image of the compose file in dir ("" when
// it can't be read).
func resticElnImage(dir string) string {
	v, err := core.ReadYAML(filepath.Join(dir, core.ComposeFilename))
	if err != nil {
		return ""
	}
	return v.GetString(core.JoinKey("services", core.PrimaryService, "image"))
}

// archiveSetScript writes, in a busybox container with the staged archive
// at /stage (read-only) and the backup folder at /out, the data and folder
// parts of a snapshot set from an archive: as root, as the files may be
// root's. Arguments: the data file and the folder file (names in /out).
const archiveSetScript = `set -e
cd /stage/archive/data && tar -czf "/out/$1" .
cd /stage/archive/instance && tar -czf "/out/$2" .
`

// archiveStageReadByHost are the entries of a restored archive that chemOrc
// reads on the host, relative to the staging folder: the folders on the way
// and the files copied into a snapshot set. The instance folder itself is
// (its own entry only, so its files can be looked at); its content and the
// data are packed as root, in a container, and keep the owners they were
// archived with.
var archiveStageReadByHost = []string{
	".",
	strings.TrimPrefix(core.ResticArchiveRoot, "/"),
	strings.TrimPrefix(core.ResticArchiveInstance, "/"),
	strings.TrimPrefix(path.Dir(core.ResticArchiveDBDump), "/"),
	strings.TrimPrefix(core.ResticArchiveDBDump, "/"),
	strings.TrimPrefix(core.ResticArchiveSettings, "/"),
	strings.TrimPrefix(core.ResticArchiveSecrets, "/"),
	strings.TrimPrefix(core.ResticArchiveCompose, "/"),
	strings.TrimPrefix(core.ResticArchiveInstallation, "/"),
	strings.TrimPrefix(core.ResticArchiveLogs, "/"),
}

// claimStageScript hands the entries named as arguments, in the staging
// folder at /stage, to the user $1:$2, one by one and without following
// links; entries the archive doesn't hold are passed over.
const claimStageScript = `set -e
owner="$1:$2"; shift 2
cd /stage
for f in "$@"; do
  if [ -e "$f" ] || [ -L "$f" ]; then chown -h "$owner" "$f"; fi
done
`

// ensurePrivateFolder makes dir if it isn't there, and private to the current
// user when it is theirs: a folder that was there already, with a wider mode,
// would show the database dump put into it. One of another user can't be
// changed here and is left as it is.
func ensurePrivateFolder(dir string) error {
	if err := os.MkdirAll(dir, core.PrivateFolderMode); err != nil {
		return err
	}
	if err := os.Chmod(dir, core.PrivateFolderMode); err != nil && !errors.Is(err, fs.ErrPermission) {
		return err
	}
	return nil
}

// claimArchiveStage hands the entries of archiveStageReadByHost that are
// another user's to the current user, in one short container. Under
// rootless Docker restic's files already are the user's, and nothing runs.
// A failure is returned: the set can't be made from files the user can't
// read.
func claimArchiveStage(stageDir string) error {
	if core.DryRun() || os.Getuid() < 0 {
		return nil
	}
	var foreign []string
	for _, rel := range archiveStageReadByHost {
		owned, err := core.OwnedByCurrentUser(filepath.Join(stageDir, filepath.FromSlash(rel)))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil || !owned {
			foreign = append(foreign, rel)
		}
	}
	if len(foreign) == 0 {
		return nil
	}
	args := core.HelperRun("-v", stageDir+":/stage", core.ImageBusybox, "sh", "-c", claimStageScript, "sh",
		strconv.Itoa(os.Getuid()), strconv.Itoa(os.Getgid()))
	if err := core.CallVirtualizer(append(args, foreign...)); err != nil {
		return core.ToError("could not hand %s to the current user: %w", strings.Join(foreign, ", "), err)
	}
	core.LogDecision("", "folder owner").Str("folder", stageDir).Str("choice", "current user").
		Msgf("Handed %d entries of the restored archive to the current user.", len(foreign))
	return nil
}

// findResticSnapshot is the archive in repo whose ID starts with id.
func findResticSnapshot(repo ResticRepo, id string) (ResticSnapshotInfo, error) {
	if !resticSnapshotIDPattern.MatchString(id) {
		return ResticSnapshotInfo{}, core.ToError("%q is not a restic snapshot ID", id)
	}
	snaps, err := repo.Snapshots()
	if err != nil {
		return ResticSnapshotInfo{}, err
	}
	var found *ResticSnapshotInfo
	for i := range snaps {
		if strings.HasPrefix(snaps[i].ID, id) {
			if found != nil {
				return ResticSnapshotInfo{}, core.ToError("restic snapshot ID %s is ambiguous; give more of it", id)
			}
			found = &snaps[i]
		}
	}
	if found == nil {
		return ResticSnapshotInfo{}, core.ToError("%s has no restic archive %s", repo.Label, id)
	}
	return *found, nil
}

// ResticRepo is a restic repository and how to open it: an instance's own
// (InstanceResticRepo), or one a recovery found in a copied folder. Label
// names it in messages and the log.
type ResticRepo struct {
	Label    string
	Dir      string
	Password string
	// Location is where it is when that is not Dir; Dir then is the folder
	// where its SSH host keys are kept, unless ReadOnly.
	Location *RemotePlace
	// ReadOnly: the repository is mounted read-only and restic runs with
	// --no-lock: it isn't chemOrc's to change (not even by restic's lock),
	// and may sit on read-only media.
	ReadOnly bool
}

// resticWritingCommands are the restic commands chemOrc uses that leave new
// files in a repository.
var resticWritingCommands = []string{"init", "backup", "forget"}

// resticReadingCommands are those that change nothing in a repository.
var resticReadingCommands = []string{"snapshots", "ls", "dump", "restore", "check", "stats", "cat"}

// sshHostKeyChanged is what ssh prints when a server's host key is not the
// one in known_hosts.
const sshHostKeyChanged = "REMOTE HOST IDENTIFICATION HAS CHANGED"

// RemotePlaceError is a failure of restic at a remote place: the place did
// not answer or refused (login, host key, address, bucket). It is no fault of
// chemOrc; its message is the sentence for the admin.
type RemotePlaceError struct{ Err error }

func (e *RemotePlaceError) Error() string { return e.Err.Error() }
func (e *RemotePlaceError) Unwrap() error { return e.Err }

// InstanceResticRepo is the repository of givenName, with its password
// (GetResticPassword: it is never made here).
func InstanceResticRepo(givenName string) (ResticRepo, error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return ResticRepo{}, core.ToError("invalid instance name")
	}
	password, err := GetResticPassword(givenName, false)
	if err != nil {
		return ResticRepo{}, err
	}
	location, err := archivePrimaryPlace(name)
	if err != nil {
		return ResticRepo{}, err
	}
	return ResticRepo{Label: givenName, Dir: resticRepoDir(name), Password: password, Location: location}, nil
}

// Run runs restic against the repository (see RunResticCommand).
// What restic, as root, wrote into the folder of a repository kept here is
// handed to the current user, also after a failure.
func (r ResticRepo) Run(resticArgs []string, customMounts []string) (string, error) {
	if r.Location == nil && !r.ReadOnly && len(resticArgs) > 0 && slices.Contains(resticWritingCommands, resticArgs[0]) {
		defer core.ClaimFolderContents(r.Dir)
	}
	return r.run(0, resticArgs, customMounts)
}

// run is Run; with seconds above 0 restic is ended after so long (its own
// tries of an address that doesn't answer go on for many minutes).
//
// A command that fails because the repository is locked gets one `unlock`
// (it removes only stale locks: those of a process that is gone, or old
// ones; never --remove-all) and is repeated. That happens only while this
// process holds the operation lock, so no other chemOrc operation can be the
// one that holds the repository.
func (r ResticRepo) run(seconds int, resticArgs []string, customMounts []string) (string, error) {
	return r.runContext(context.Background(), seconds, resticArgs, customMounts)
}

// runContext is run, ended once ctx is done: the docker run is killed (the
// container stays bounded by seconds) and its files removed before it
// returns.
func (r ResticRepo) runContext(ctx context.Context, seconds int, resticArgs []string, customMounts []string) (string, error) {
	out, err := r.runOnce(ctx, seconds, resticArgs, customMounts)
	if err == nil || r.ReadOnly || len(resticArgs) == 0 || resticArgs[0] == "unlock" || !resticLocked(out) {
		return out, err
	}
	if !core.OpsLockHeld() {
		return out, core.ToError("%w; the repository is locked: a stopped restic may have left its lock, or another restic is working on it", err)
	}
	core.LogDecision(r.Label, "restic lock").Str("choice", "unlock").Str("reason", "the repository is locked").
		Msgf("The archive of %s is locked; removing stale locks (restic unlock) and trying again.", r.Label)
	if _, errUnlock := r.runOnce(ctx, seconds, []string{"unlock"}, nil); errUnlock != nil {
		return out, core.ToError("%w; removing stale locks failed too: %w", err, errUnlock)
	}
	out, err = r.runOnce(ctx, seconds, resticArgs, customMounts)
	if err != nil && resticLocked(out) {
		return out, core.ToError("%w; the repository is still locked after removing stale locks: another restic may be working on it", err)
	}
	return out, err
}

// resticLocked reports whether restic's output says the repository is locked.
func resticLocked(output string) bool {
	output = strings.ToLower(output)
	return strings.Contains(output, "repository is already locked") || strings.Contains(output, "unable to create lock")
}

// runOnce runs restic once (see run).
func (r ResticRepo) runOnce(ctx context.Context, seconds int, resticArgs []string, customMounts []string) (string, error) {
	if r.Location != nil && core.Airgapped() {
		return "", core.ToError("this installation is air-gapped, and the archives of %s are elsewhere (%s)", r.Label, r.Location.Location)
	}
	if r.Location != nil && len(resticArgs) > 0 && !slices.Contains(resticReadingCommands, resticArgs[0]) {
		defer ForgetSharedListings() // what the place holds may have changed
	}
	// the password file sits in the work folder, which Docker Desktop shares
	// anyway; not in the instance folder, which an archive reads
	passFile, removePassFile, err := resticPasswordFile(core.WorkDir, r.Password)
	if err != nil {
		return "", err
	}
	defer removePassFile()

	cmdArgs := core.HelperRun()
	where := "/repo"
	var options, locationDocker []string
	if r.Location == nil {
		mount := core.ToSprintf("%s:/repo", resticAbs(r.Dir))
		if r.ReadOnly {
			mount += ":ro"
		}
		cmdArgs = append(cmdArgs, "-v", mount)
	} else {
		dockerArgs, resticOptions, remove, err := r.Location.prepare(map[bool]string{false: r.Dir}[r.ReadOnly])
		if err != nil {
			return "", err
		}
		defer remove()
		cmdArgs, where, options = append(cmdArgs, dockerArgs...), r.Location.Location, resticOptions
		locationDocker = dockerArgs
	}
	cmdArgs = append(cmdArgs, "-v", core.ToSprintf("%s:%s:ro", resticAbs(passFile), core.ResticPasswordMount))
	cmdArgs = append(cmdArgs, customMounts...)
	if seconds > 0 {
		cmdArgs = append(cmdArgs, "--entrypoint", "timeout", core.ImageRestic, strconv.Itoa(seconds), "restic")
	} else {
		cmdArgs = append(cmdArgs, core.ImageRestic)
	}
	cmdArgs = append(append(cmdArgs, "-r", where, "--password-file", core.ResticPasswordMount), options...)
	if r.ReadOnly && !slices.Contains(resticArgs, "--no-lock") {
		cmdArgs = append(cmdArgs, "--no-lock")
	}
	cmdArgs = append(cmdArgs, resticArgs...)

	// argv execution: paths with spaces are passed as literal arguments,
	// never parsed by a shell
	res, err := core.ExecCommandContext(ctx, nil, core.Virtualizer, cmdArgs...)
	if err != nil && ctx.Err() != nil {
		// ended on purpose: the caller gave up on the answer
		core.LogDebugErr(err, "restic was ended for %s: %s", r.Label, strings.Join(resticArgs, " "))
		return "", core.ToError("restic was ended: %w", ctx.Err())
	}
	if err != nil {
		res = []byte(r.Location.hide(string(res)))
		output := core.RedactSecrets(strings.TrimSpace(string(res)))
		core.LogWarn(err, "restic command failed for %s: %s (output: %s)", r.Label, strings.Join(resticArgs, " "), output)
		if r.Location != nil && (strings.Contains(output, sshHostKeyChanged) || (!placeAway(output, err) && r.probeHostKeyChanged(locationDocker, options))) {
			return string(res), &RemotePlaceError{core.ToError("the server of %s shows another host key than the one learned when the place was set, so chemOrc does not connect to it. If the server was replaced on purpose, set the place again: it learns the new key. Otherwise ask the server's administrator", r.Location.Location)}
		}
		failed := core.ToError("restic command failed: %w (output: %s)", err, output)
		if r.Location != nil {
			return string(res), &RemotePlaceError{failed}
		}
		return string(res), failed
	}
	return string(res), nil
}

// probeHostKeyChanged asks, after a failure at an SFTP place that did not
// show ssh's own warning (restic sometimes loses it: "file already closed"),
// a plain ssh call with the same key and known hosts whether the server's
// host key changed. Nothing else is tried: ssh stops at the host key.
func (r ResticRepo) probeHostKeyChanged(dockerArgs, resticOptions []string) bool {
	// a read-only place is opened without known hosts: nothing to tell
	if r.Location == nil || r.ReadOnly || !strings.HasPrefix(r.Location.Location, "sftp:") {
		return false
	}
	var sshArgs []string
	for _, o := range resticOptions {
		if args, ok := strings.CutPrefix(o, "sftp.args="); ok {
			sshArgs = strings.Fields(args)
		}
	}
	authority, port := sftpTarget(r.Location.Location)
	if authority == "" || len(sshArgs) == 0 {
		return false
	}
	args := core.HelperRun(dockerArgs...)
	args = append(args, "--entrypoint", "ssh", core.ImageRestic)
	args = append(args, sshArgs...)
	args = append(args, "-o", "BatchMode=yes", "-o", "ConnectTimeout=10")
	if port != "" {
		args = append(args, "-p", port)
	}
	args = append(args, "--", authority, "true")
	out, _ := core.ExecCommand(nil, core.Virtualizer, args...)
	changed := strings.Contains(string(out), sshHostKeyChanged)
	core.LogDebug("host key probe for %s: changed=%t", r.Label, changed)
	return changed
}

// sftpTarget is the user@host and the port ("" for ssh's own) of an SFTP
// location, in either of restic's forms (sftp://user@host:port//path and
// sftp:user@host:/path); an IPv6 address loses its brackets, as ssh wants.
func sftpTarget(location string) (authority, port string) {
	rest := strings.TrimPrefix(location, "sftp:")
	rest, urlForm := strings.CutPrefix(rest, "//")
	user, host := "", rest
	// a user is named before the host: before its path, or (scp form)
	// before the colon that starts the path
	seps := "/["
	if !urlForm {
		seps += ":"
	}
	if at, sep := strings.Index(rest, "@"), strings.IndexAny(rest, seps); at >= 0 && (sep < 0 || at < sep) {
		user, host = rest[:at+1], rest[at+1:]
	}
	if strings.HasPrefix(host, "[") {
		end := strings.Index(host, "]")
		if end <= 1 { // none, or no address in it
			return "", ""
		}
		addr, after := host[1:end], host[end+1:]
		if urlForm {
			if p, ok := strings.CutPrefix(after, ":"); ok {
				port, _, _ = strings.Cut(p, "/")
			}
		}
		return user + addr, port
	}
	if urlForm {
		host, _, _ = strings.Cut(host, "/")
		if h, p, err := net.SplitHostPort(host); err == nil {
			host, port = h, p
		}
	} else {
		host, _, _ = strings.Cut(host, ":")
	}
	if host == "" {
		return "", ""
	}
	return user + host, port
}

// Snapshots lists the archives in the repository, newest first.
// It takes no lock (a read-only repository runs with --no-lock anyway): a
// listing only reads, and works while another host prunes a shared one.
func (r ResticRepo) Snapshots() ([]ResticSnapshotInfo, error) {
	if err := r.answers(); err != nil {
		return nil, err
	}
	args := []string{"snapshots", "--json"}
	if !r.ReadOnly {
		args = append(args, "--no-lock")
	}
	res, err := r.Run(args, nil)
	if err != nil {
		return nil, core.ToError("failed to run restic snapshots: %w", err)
	}
	list, err := parseResticSnapshots(res)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(list, func(a, b ResticSnapshotInfo) int { return b.Time.Compare(a.Time) })
	return list, nil
}

// ArchiveToSnapshotSet turns one of the instance's restic archives into a
// full snapshot set in its backup folder, which a restore by replacement
// then restores like any other (ArchiveToSet). An archive from before the
// archives carried the settings gets the instance's current ones. It
// returns the set's stamp.
func ArchiveToSnapshotSet(givenName, snapshotID string) (stamp string, err error) {
	done := core.ActionStart("archive to snapshot", givenName)
	defer func() { done(err, recover()) }()
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return "", core.ToError("invalid instance name")
	}
	if !resticRepoExists(name) {
		return "", core.ToError("instance %s has no restic archives", givenName)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would restore restic archive %s of %s and make a snapshot set of it", snapshotID, givenName)
		return "", nil
	}
	repo, err := InstanceResticRepo(givenName)
	if err != nil {
		return "", err
	}
	stamp, err = ArchiveToSet(repo, snapshotID, ArchiveSetTarget{
		Dir:      core.InstanceBackupDir(name),
		Internal: name,
		Version:  core.GetELNVersion(givenName),
	})
	if err != nil {
		return stamp, err
	}
	// in the backup folder, a set is encrypted like every other when the
	// instance's backups are
	if enc := EncryptionOf(givenName); enc.Enabled {
		if err := encryptStoredSet(givenName, stamp, enc); err != nil {
			return "", err
		}
	}
	return stamp, nil
}

// ArchiveSetTarget is where ArchiveToSet writes the set: the folder, the
// internal name that starts its files, the ELN version for a set whose
// archive doesn't tell its own.
type ArchiveSetTarget struct {
	Dir      string
	Internal string
	Version  string
}

// ArchiveToSet turns the archive snapshotID of repo into a full snapshot
// set in target.Dir: the archive is restored into a staging folder beside
// the instance folders, checked (compose file, data, a valid dump), and its
// parts written as the set's files under a new stamp. The staging folder goes afterwards; a failure
// leaves no partial set. It returns the set's stamp.
func ArchiveToSet(repo ResticRepo, snapshotID string, target ArchiveSetTarget) (stamp string, err error) {
	instances, err := filepath.Abs(core.WorkPath(core.InstancesWord))
	if err != nil {
		return "", err
	}
	name := target.Internal
	stageName := "." + name + ".restic-stage"
	stageDir := filepath.Join(instances, stageName)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would restore restic archive %s of %s into %s and make a snapshot set of it", snapshotID, repo.Label, stageDir)
		return "", nil
	}
	snap, err := findResticSnapshot(repo, snapshotID)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(instances, 0755); err != nil {
		return "", err
	}
	clean := func() {
		if err := core.CallVirtualizer(core.HelperRun("-v", instances+":/w", core.ImageBusybox, "rm", "-rf", "/w/"+stageName)); err != nil {
			core.LogWarn(err, "Could not remove the staging folder %s; remove it by hand (it may need root)", stageDir)
		}
	}
	if resticIsDir(stageDir) {
		clean()
	}
	if err := os.MkdirAll(stageDir, 0700); err != nil {
		return "", core.ToError("failed to create the staging folder %s: %w", stageDir, err)
	}
	defer clean()
	core.LogInfo("Restoring restic archive %s of %s into %s...", snap.ID, repo.Label, stageDir)
	timed := core.TimeStep(repo.Label, "archive restore")
	_, err = repo.Run([]string{"restore", snap.ID, "--target", "/restore", "--verify"}, []string{"-v", stageDir + ":/restore"})
	timed(err)
	if err != nil {
		return "", core.ToError("restic restore failed: %w", err)
	}
	// restic ran as root and kept the owners of the machine that made the
	// archive: this user may be another one
	if err = claimArchiveStage(stageDir); err != nil {
		return "", core.ToError("could not read the restored archive %s: %w", shortResticID(snap.ID), err)
	}
	staged := filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveRoot))
	stagedDump := filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveDBDump))
	for _, path := range []string{filepath.Join(staged, "instance", core.ComposeFilename), filepath.Join(staged, "data"), stagedDump} {
		if err = refuseStagedLinks(stageDir, path); err != nil {
			return "", core.ToError("restic archive %s cannot be restored: %w", snap.ID, err)
		}
	}
	switch {
	case !core.ExistingFile(filepath.Join(staged, "instance", core.ComposeFilename)):
		err = core.ToError("the archive has no %s in its instance folder", core.ComposeFilename)
	case !resticIsDir(filepath.Join(staged, "data")):
		err = core.ToError("the archive has no user data")
	case !core.ExistingFile(stagedDump):
		err = core.ToError("the archive has no database dump")
	default:
		if errVerify := VerifyPgDump(stagedDump); errVerify != nil {
			err = core.ToError("the archived database dump is damaged: %w", errVerify)
		}
	}
	if err != nil {
		return "", core.ToError("restic archive %s cannot be restored: %w", snap.ID, err)
	}

	destFolder := target.Dir
	if err := os.MkdirAll(destFolder, 0700); err != nil {
		return "", err
	}
	if stamp, err = newSnapshotStamp(destFolder, name); err != nil {
		return "", err
	}
	version := core.ElnVersionFromImage(resticElnImage(filepath.Join(staged, "instance")))
	if version == "" {
		version = target.Version
	}
	prefix := filepath.Join(destFolder, core.ToSprintf("%s-%s-%s", name, version, stamp))
	var written []string
	defer func() {
		if err != nil {
			for _, f := range written {
				_ = os.Remove(f)
			}
		}
	}()
	copyIn := func(src, suffix string) error {
		if err := refuseStagedLinks(stageDir, src); err != nil {
			return err
		}
		if !core.ExistingFile(src) {
			return nil
		}
		if err := resticCopyPrivate(src, prefix+suffix); err != nil {
			return err
		}
		written = append(written, prefix+suffix)
		return nil
	}
	for src, suffix := range map[string]string{
		stagedDump: core.SnapshotDBSuffix,
		filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveSettings)):     core.SnapshotSettingsSuffix,
		filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveSecrets)):      core.SnapshotSecretsSuffix,
		filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveCompose)):      core.SnapshotComposeSuffix,
		filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveInstallation)): core.SnapshotInstallationSuffix,
		filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveLogs)):         core.SnapshotLogsSuffix,
	} {
		if err = copyIn(src, suffix); err != nil {
			return "", core.ToError("could not copy %s into the set: %w", filepath.Base(src), err)
		}
	}
	if !core.ExistingFile(prefix + core.SnapshotSettingsSuffix) {
		return "", core.ToError("restic archive %s carries no settings and cannot be restored", shortResticID(snap.ID))
	}
	dataFile, folderFile := filepath.Base(prefix+core.SnapshotDataSuffix), filepath.Base(prefix+core.SnapshotFolderSuffix)
	backupAbs, _ := filepath.Abs(destFolder)
	written = append(written, prefix+core.SnapshotDataSuffix, prefix+core.SnapshotFolderSuffix)
	if err = core.CallVirtualizer(core.HelperRun("-v", stageDir+":/stage:ro", "-v", backupAbs+":/out", core.ImageBusybox,
		"sh", "-c", archiveSetScript, "sh", dataFile, folderFile)); err != nil {
		return "", core.ToError("could not pack the archived data and folder: %w", err)
	}
	claimFiles(destFolder, []string{dataFile, folderFile})
	for _, f := range []string{prefix + core.SnapshotDataSuffix, prefix + core.SnapshotFolderSuffix} {
		if err = VerifyBackupFile(f); err != nil {
			return "", core.ToError("%s is damaged: %w", filepath.Base(f), err)
		}
	}
	core.LogDecision(repo.Label, "archive to snapshot").Str("choice", stamp).Str("archive", shortResticID(snap.ID)).
		Msgf("Made snapshot %s of %s from archive %s.", stamp, repo.Label, shortResticID(snap.ID))
	return stamp, nil
}

// refuseStagedLinks: an archive holds real files and folders where chemOrc
// put them; a link there could name any file of this computer.
func refuseStagedLinks(stageDir, path string) error {
	rel, err := filepath.Rel(stageDir, path)
	if err != nil {
		return err
	}
	return core.RefuseLinks(stageDir, rel)
}

// ResticSnapshots lists the snapshots in the instance's restic repository,
// newest first. An instance without a repository has no archives: listing
// never creates one.
func ResticSnapshots(givenName string) ([]ResticSnapshotInfo, error) {
	if !resticRepoExists(core.GetInternalName(givenName)) {
		return []ResticSnapshotInfo{}, nil
	}
	if core.DryRun() {
		// the dry-run seam answers every command with placeholder output
		core.LogInfo("[DRY-RUN] would list the restic archives of %s", givenName)
		return []ResticSnapshotInfo{}, nil
	}

	repo, err := InstanceResticRepo(givenName)
	if err != nil {
		return nil, err
	}
	archives, err := repo.Snapshots()
	if err != nil {
		return nil, err
	}
	_, r := archiveRetention(givenName)
	markArchives(archives, time.Now(), r)
	where := core.BackupWhereHere
	if !KeptLocally(givenName, core.BackupKindArchive) {
		where = core.BackupWhereThere // made there
	}
	for i := range archives {
		archives[i].Where = where
	}
	return archives, nil
}

// keyed sets the Key of each listed archive.
func keyed(list []ResticSnapshotInfo) []ResticSnapshotInfo {
	for i := range list {
		list[i].Key = archiveKey(list[i])
	}
	return list
}

// parseResticSnapshots reads `restic snapshots --json` output. Docker writes
// its own messages (an image pull) into the same combined output, so the JSON
// array is also looked for line by line. Output without a valid array is an
// error that shows the output: it is restic's (or docker's) message.
func parseResticSnapshots(out string) ([]ResticSnapshotInfo, error) {
	list := []ResticSnapshotInfo{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &list); err == nil {
		return keyed(newestFirst(list)), nil
	}
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		list = []ResticSnapshotInfo{}
		if err := json.Unmarshal([]byte(line), &list); err == nil {
			return keyed(newestFirst(list)), nil
		}
	}
	return nil, core.ToError("could not read the restic snapshot list: %s", strings.TrimSpace(out))
}

// newestFirst sorts archives, which restic lists oldest first.
func newestFirst(list []ResticSnapshotInfo) []ResticSnapshotInfo {
	slices.SortStableFunc(list, func(a, b ResticSnapshotInfo) int { return b.Time.Compare(a.Time) })
	return list
}

// ResticInstallationKeys reads the installation key copies
// (ResticArchiveInstallation) of the instance's restic archives, newest
// first, until accept takes one's id; each read runs a restic container.
// Archives without a copy, and every failure, are skipped.
func ResticInstallationKeys(givenName string, accept func(id string) bool) (keys []core.InstallationKey) {
	snaps, err := ResticSnapshots(givenName)
	if err != nil {
		core.LogDebugErr(err, "Could not list the restic archives of %s", givenName)
		return nil
	}
	for _, snap := range snaps {
		out, err := RunResticCommand(givenName, []string{"dump", snap.ID, core.ResticArchiveInstallation}, nil)
		if err != nil {
			continue
		}
		// docker may have written its own lines (an image pull) first
		var lines []string
		for line := range strings.SplitSeq(out, "\n") {
			if core.InstallationFileLine(line) {
				lines = append(lines, line)
			}
		}
		key, id, err := core.ParseInstallationFile([]byte(strings.Join(lines, "\n")))
		if err != nil {
			continue
		}
		keys = append(keys, key)
		if accept(id) {
			break
		}
	}
	return keys
}

// ResticPrune removes the archives on this computer past the retention of
// their place, by the rules that prune the snapshots (the newest archive is always kept): the
// archives are listed and marked, and those marked PRUNE are forgotten
// (`restic forget <ids> --prune`). Without a repository there is nothing to
// prune, and none is created; with nothing marked, restic is not asked to
// forget anything. With a remote place too, an archive not copied there yet
// is kept (keepUncopiedArchives); unsent are their short ids.
func ResticPrune(givenName string) (unsent []string, err error) {
	if !KeptLocally(givenName, core.BackupKindArchive) {
		core.LogDecision(givenName, "archive prune").Str("choice", "nothing").Str("reason", "kept only at the remote place").
			Msgf("The archives of %s are kept only at their remote place: there are none on this computer to prune (the prune of the remote place prunes them).", givenName)
		return nil, nil
	}
	return pruneArchiveRepo(givenName, true)
}

// pruneArchiveRepo prunes the repository the archives of givenName are made
// in (see ResticPrune): the archive folder, or the remote place when they
// are kept only there. keepUncopied: the archives are copied to a remote
// place too, and those not there yet are kept.
func pruneArchiveRepo(givenName string, keepUncopied bool) (unsent []string, err error) {
	done := core.ActionStart("archive prune", givenName)
	defer func() { done(err, recover()) }()
	if !resticRepoExists(core.GetInternalName(givenName)) {
		core.LogInfo("Instance %s has no restic archives; nothing to prune.", givenName)
		return nil, nil
	}
	archives, err := ResticSnapshots(givenName)
	if err != nil {
		return nil, err
	}
	if _, elsewhere := readPlace(core.GetInternalName(givenName), core.BackupKindArchive); keepUncopied && elsewhere &&
		slices.ContainsFunc(archives, func(a ResticSnapshotInfo) bool { return !a.Keep }) {
		unsent = keepUncopiedArchives(givenName, archives)
	}
	var forget []string
	for _, a := range archives {
		if !a.Keep {
			forget = append(forget, a.ID)
		}
	}
	place, r := archiveRetention(givenName)
	if len(forget) == 0 {
		core.LogDecision(givenName, "archive prune").Str("choice", "nothing").Str("place", place).Int("archives", len(archives)).
			Msgf("All %d restic archive(s) of %s are within the retention (%d days, %d weekly, %d monthly); nothing to forget.", len(archives), givenName, r.KeepDays, r.KeepWeekly, r.KeepMonthly)
		return unsent, nil
	}
	core.LogDecision(givenName, "archive prune").Str("choice", "forget").Str("place", place).Strs("ids", forget).Int("kept", len(archives)-len(forget)).
		Msgf("Pruning restic archives of %s: forgetting %d of %d, by the retention (%d days, %d weekly, %d monthly).", givenName, len(forget), len(archives), r.KeepDays, r.KeepWeekly, r.KeepMonthly)
	_, err = RunResticCommand(givenName, append(append([]string{"forget"}, forget...), "--prune"), nil)
	return unsent, err
}

// keepUncopiedArchives keeps, among archives (here, marked by the retention
// here), those past it that are not at the remote place of givenName's
// archives yet and that the place's retention would take: the copy there
// (copyPendingArchives) has not reached them, so the one here is the only
// one. The place is read within whereTimeout; when it can't be read, every
// archive the place would take stays. It returns their short ids.
func keepUncopiedArchives(givenName string, archives []ResticSnapshotInfo) (kept []string) {
	repo, err := RemotePlaceRepo(givenName, core.BackupKindArchive)
	var there []ResticSnapshotInfo
	if err == nil {
		there, err = repo.snapshotsWithin(whereTimeout)
	}
	if err != nil {
		whereNotChecked(givenName, core.BackupKindArchive, err)
		there = nil
	}
	pending := map[string]bool{}
	for _, id := range pendingArchives(archives, there, time.Now(), PlaceRetention(givenName, core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote))) {
		pending[id] = true
	}
	for i := range archives {
		if a := &archives[i]; !a.Keep && pending[a.ID] {
			a.Keep, a.Reason = true, unsentArchiveReason+a.Reason
			kept = append(kept, shortResticID(a.ID))
		}
	}
	if len(kept) > 0 {
		core.LogDecision(givenName, "archive prune").Str("choice", "kept").Strs("not_yet_copied", kept).Bool("place_read", err == nil).Str("reason", "not yet at the remote place, the only copy").
			Msgf("Kept %d archive(s) of %s past the retention: they are not yet at the remote place, the only copy.", len(kept), givenName)
	}
	return kept
}

// unsentArchiveReason starts the reason of an archive kept past the
// retention because it is not yet at the remote place.
const unsentArchiveReason = "Kept until copied: not yet at the remote place, this is the only copy; "

// UncopiedArchivesWarning says that archives of givenName (short ids) are
// kept past the retention because they did not reach the remote place.
func UncopiedArchivesWarning(givenName string, ids []string) string {
	return core.ToSprintf("%d archive(s) of %s are older than the retention and kept here because they are not yet at the remote place, the only copy (%s): copying them there has been failing. Check the remote place and the log of the archive runs.",
		len(ids), givenName, strings.Join(ids, ", "))
}

// shortResticID is the first 8 characters of a restic snapshot id, as
// restic itself shows them.
func shortResticID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
