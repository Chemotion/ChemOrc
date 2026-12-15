package backup

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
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
	// Keep and Reason: whether the instance's retention keeps the archive,
	// and why (markArchives); set by ResticSnapshots.
	Keep   bool   `json:"keep"`
	Reason string `json:"reason"`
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
	return core.WorkDir.Join(core.InstancesWord, name, core.InstanceArchiveFolder).String()
}

// resticRepoExists reports whether the instance already has a restic
// repository: `restic init` writes the repository's "config" file. One
// elsewhere was made, or found, when its location was saved.
func resticRepoExists(name string) bool {
	if _, elsewhere := readArchiveLocation(resticRepoDir(name)); elsewhere {
		return true
	}
	return core.ExistingFile(filepath.Join(resticRepoDir(name), "config"))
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

// ArchivePasswordPath is the private copy of an instance's archive password
// in its archive folder (ResticPasswordFilename).
func ArchivePasswordPath(givenName string) string {
	return filepath.Join(resticRepoDir(core.GetInternalName(givenName)), core.ResticPasswordFilename)
}

// readPasswordFile reads a password file: its first line.
func readPasswordFile(path string) (string, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	pass, _, _ := strings.Cut(string(content), "\n")
	return strings.TrimSpace(pass), nil
}

// ArchivePassword is the instance's archive password, from chem_orc.yml or
// else from the copy in its archive folder (backups moved in from another
// instance bring it there); "" when it has none.
func ArchivePassword(givenName string) string {
	if pass := core.Conf.GetString(core.JoinKey(core.InstancesWord, givenName, core.ResticPasswordKey)); pass != "" {
		return pass
	}
	pass, _ := readPasswordFile(ArchivePasswordPath(givenName))
	return pass
}

// GetResticPassword returns the instance's restic repository password:
// chem_orc.yml's, else the copy in the archive folder, which then goes into
// chem_orc.yml. A missing password is generated (and saved before it is
// used, in chem_orc.yml and in the archive folder) only when create is set
// AND no repository exists yet: a new password can never open an existing
// repository, so regenerating it would orphan every archive in it. The
// archive folder's copy is kept in step with chem_orc.yml.
func GetResticPassword(givenName string, create bool) (string, error) {
	key := core.JoinKey(core.InstancesWord, givenName, core.ResticPasswordKey)
	name := core.GetInternalName(givenName)
	if pass := ArchivePassword(givenName); pass != "" {
		if core.Conf.GetString(key) == "" && !core.DryRun() {
			core.Conf.Set(key, pass)
			if err := core.WriteConfig(false); err != nil {
				return "", core.ToError("could not save the archive password of %s (from %s) to %s: %w", givenName, ArchivePasswordPath(givenName), core.Conf.ConfigFileUsed(), err)
			}
			core.LogDecision(givenName, "archive password").Str("choice", "archive folder").Str("reason", "chem_orc.yml had none").
				Msgf("Took the archive password of %s from %s.", givenName, ArchivePasswordPath(givenName))
		}
		if err := keepArchivePasswordCopy(givenName, pass); err != nil {
			core.LogWarn(err, "Could not keep the copy of the archive password of %s in %s", givenName, ArchivePasswordPath(givenName))
		}
		return pass, nil
	}
	if resticRepoExists(name) {
		return "", core.ToError("the restic archive repository %s exists, but neither %s (key %s) nor %s holds its password. A new password cannot open the existing archives: put the original one back (every snapshot set holds a copy, *%s). To start a new repository instead, move %s away first", resticRepoDir(name), core.Conf.ConfigFileUsed(), key, ArchivePasswordPath(givenName), core.SnapshotResticPasswordSuffix, resticRepoDir(name))
	}
	if !create {
		return "", core.ToError("instance %s has no restic archive repository yet", givenName)
	}
	pass := core.GetNewPassword()
	core.Conf.Set(key, pass)
	if err := core.WriteConfig(false); err != nil {
		// never initialise a repository whose password is not saved
		core.Conf.Set(key, "")
		return "", core.ToError("could not save the new restic repository password to %s: %w", core.Conf.ConfigFileUsed(), err)
	}
	if err := keepArchivePasswordCopy(givenName, pass); err != nil {
		return "", core.ToError("could not keep the new archive password in %s: %w", ArchivePasswordPath(givenName), err)
	}
	core.LogInfo("%s", ArchivePasswordNotice(givenName, true))
	// the password is the key of the archive: the same rule as encrypted sets
	core.LogWarn(nil, "%s", core.BackupKeyLossWarning)
	return pass, nil
}

// ArchivePasswordNotice says where the archive password of givenName is and
// what it is for (made: it was just made).
func ArchivePasswordNotice(givenName string, made bool) string {
	when := "The archive password of " + givenName + " is"
	if made {
		when = "Made the password of the new archive of " + givenName + "; it is"
	}
	return core.ToSprintf("%s kept in %s and, as a private file, in %s; every snapshot set holds a copy (*%s). "+
		"It is needed to open the archive: keep it with every copy of the archive you make.",
		when, core.DefaultConfigFilepath, ArchivePasswordPath(givenName), core.SnapshotResticPasswordSuffix)
}

// keepArchivePasswordCopy makes the archive folder's copy of the password
// hold pass (owner-only); nothing when it does, or under --dry-run.
func keepArchivePasswordCopy(givenName, pass string) error {
	if core.DryRun() {
		return nil
	}
	path := ArchivePasswordPath(givenName)
	if current, err := readPasswordFile(path); err == nil && current == pass {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writePrivateFile(path, []byte(pass+"\n"))
}

// SaveArchivePassword writes the archive password of givenName
// (ArchivePassword) into dir as ResticPasswordFilename, readable by the owner
// only, replacing an older copy. Nothing when the instance has none.
func SaveArchivePassword(givenName, dir string) error {
	pass := ArchivePassword(givenName)
	if pass == "" {
		return nil
	}
	return writePrivateFile(filepath.Join(dir, core.ResticPasswordFilename), []byte(pass+"\n"))
}

// WriteArchivePasswordFile writes pass as the password file
// (ResticPasswordFilename) of the archive folder dir, owner-only: a
// recovered archive that came without its own copy gets one.
func WriteArchivePasswordFile(dir, pass string) error {
	return writePrivateFile(filepath.Join(dir, core.ResticPasswordFilename), []byte(pass+"\n"))
}

// ReadArchivePasswordFile reads a password file (ResticPasswordFilename,
// or a set's copy, which may be encrypted): its first line.
func ReadArchivePasswordFile(path string) (string, error) {
	content, err := ReadSetFile(path)
	if err != nil {
		return "", err
	}
	pass, _, _ := strings.Cut(string(content), "\n")
	return strings.TrimSpace(pass), nil
}

// writePrivateFile writes content to path, owner-only, through a temporary
// file renamed into place: an existing file is replaced whole or not at all.
func writePrivateFile(path string, content []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".partial-*") // created 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(content)
	if errClose := tmp.Close(); err == nil {
		err = errClose
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Chmod(path, core.PrivateFileMode)
}

// resticPasswordFile writes the password to a fresh owner-only (0600) file in
// dir and returns its path and a function that removes it. The password
// reaches restic through this file (--password-file), never through the
// docker argv: argv is visible to every local user (`ps`) and is written to
// chem_orc.log in debug mode. In dry-run mode no file is written.
func resticPasswordFile(dir, password string) (path string, remove func(), err error) {
	if core.DryRun() {
		return filepath.Join(dir, ".restic-password-dry-run"), func() {}, nil
	}
	f, err := os.CreateTemp(dir, ".restic-password-*") // created 0600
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
	location, err := archiveLocationIn(repoDir)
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
	instanceDir := core.WorkDir.Join(core.InstancesWord, name).String()

	dataSource, isVolume, err := resticDataSource(instanceDir, name)
	if err != nil {
		return core.ToError("cannot archive the user data: %w", err)
	}
	if isVolume {
		if _, errInspect := core.ExecCommand(nil, core.Virtualizer, "volume", "inspect", "--format", "{{.Name}}", dataSource); errInspect != nil {
			return core.ToError("the data volume %s of %s does not exist; start the instance once before archiving it: %w", dataSource, givenName, errInspect)
		}
	}

	// an archive kept elsewhere takes only the dump here
	_, elsewhere := readArchiveLocation(resticRepoDir(name))
	if err := requireSnapshotSpace(givenName, "an archive of "+givenName, resticRepoDir(name), !elsewhere); err != nil {
		return err
	}

	if err := ensureResticRepoInitialized(givenName); err != nil {
		return core.ToError("failed to initialize restic repository: %w", err)
	}

	// 1. A database dump, written by a one-off eln container into the /backup mount
	core.LogInfo("Creating database dump before archiving...")
	backupDir := resticDumpDir(instanceDir)
	if !core.DryRun() {
		if err := os.MkdirAll(backupDir, 0755); err != nil {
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
	if !running[core.ServiceDB] {
		defer func() {
			if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds, core.ServiceDB}); err != nil {
				core.LogWarn(err, "Could not stop the database of %s again after the archive", givenName)
			}
		}()
	}
	if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "up", "-d", core.ServiceDB}); err != nil {
		return core.ToError("failed to start the database container: %w", err)
	}
	if err := waitDBReady(instanceDir); err != nil {
		return err
	}
	before := resticListDumps(backupDir)
	if err := core.CallVirtualizerDir(instanceDir, compose.ElnOneOffArgv([]string{"-e", "BACKUP_WHAT=db"}, "chemotion", "backup")); err != nil {
		return core.ToError("failed to create database dump for archive: %w", err)
	}
	dump := resticNewDump(before, resticListDumps(backupDir))
	if core.DryRun() {
		dump = "backup-<timestamp>.sql.gz"
	} else if dump == "" {
		return core.ToError("the database dump for the archive was not written to %s", backupDir)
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
	if !isVolume {
		dataSource = resticAbs(dataSource)
	}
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
		scratch, errScratch := os.MkdirTemp(core.InstanceBackupDir(name), ".archive-compose-")
		if errScratch != nil {
			return core.ToError("could not prepare the compose files for the archive: %w", errScratch)
		}
		defer os.RemoveAll(scratch)
		composeArchive := filepath.Join(scratch, "compose"+core.SnapshotComposeSuffix)
		if err := WriteComposeArchive(givenName, instanceDir, composeArchive); err != nil {
			return core.ToError("could not prepare the compose files for the archive: %w", err)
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
			return core.ToError("could not prepare the settings for the archive: %w", err)
		}
		mounts = append(mounts, "-v", core.ToSprintf("%s:%s:ro", resticAbs(settings), core.ResticArchiveSettings))
		if secrets, errSecrets := InstanceSecrets(givenName); errSecrets != nil {
			return core.ToError("could not read the keys of %s for the archive: %w", givenName, errSecrets)
		} else if len(secrets) > 0 {
			secretsFile := filepath.Join(scratch, "keys"+core.SnapshotSecretsSuffix)
			if err := WriteSecretsFile(secretsFile, secrets); err != nil {
				return core.ToError("could not prepare the keys for the archive: %w", err)
			}
			mounts = append(mounts, "-v", core.ToSprintf("%s:%s:ro", resticAbs(secretsFile), core.ResticArchiveSecrets))
		}
	}
	// a fixed --host lets restic find the previous snapshot as its parent
	// never the backups themselves (BackupExcludedFolders), nor the logs
	resticArgs := []string{"backup", "--host", core.ArchiveHostPrefix + name, "--exclude", core.ResticArchiveInstance + "/shared/log"}
	for _, folder := range core.BackupExcludedFolders {
		resticArgs = append(resticArgs, "--exclude", core.ResticArchiveInstance+"/"+folder)
	}
	if rel, errRel := filepath.Rel(instanceDir, backupDir); errRel == nil && rel != "." && rel != core.InstanceBackupFolder && !strings.HasPrefix(rel, "..") {
		resticArgs = append(resticArgs, "--exclude", core.ResticArchiveInstance+"/"+filepath.ToSlash(rel))
	}
	resticArgs = append(resticArgs, core.ResticArchiveRoot)

	if _, err := RunResticCommand(givenName, resticArgs, mounts); err != nil {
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
	Location *ArchiveLocation
	// ReadOnly: the repository is mounted read-only and restic runs with
	// --no-lock: it isn't chemOrc's to change (not even by restic's lock),
	// and may sit on read-only media.
	ReadOnly bool
}

// resticWritingCommands are the restic commands chemOrc uses that leave new
// files in a repository.
var resticWritingCommands = []string{"init", "backup", "forget"}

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
	location, err := archiveLocationIn(resticRepoDir(name))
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
	out, err := r.runOnce(seconds, resticArgs, customMounts)
	if err == nil || r.ReadOnly || len(resticArgs) == 0 || resticArgs[0] == "unlock" || !resticLocked(out) {
		return out, err
	}
	if !core.OpsLockHeld() {
		return out, core.ToError("%w; the repository is locked: a stopped restic may have left its lock, or another restic is working on it", err)
	}
	core.LogDecision(r.Label, "restic lock").Str("choice", "unlock").Str("reason", "the repository is locked").
		Msgf("The archive of %s is locked; removing stale locks (restic unlock) and trying again.", r.Label)
	if _, errUnlock := r.runOnce(seconds, []string{"unlock"}, nil); errUnlock != nil {
		return out, core.ToError("%w; removing stale locks failed too: %w", err, errUnlock)
	}
	out, err = r.runOnce(seconds, resticArgs, customMounts)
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
func (r ResticRepo) runOnce(seconds int, resticArgs []string, customMounts []string) (string, error) {
	if r.Location != nil && core.Airgapped() {
		return "", core.ToError("this installation is air-gapped, and the archives of %s are elsewhere (%s)", r.Label, r.Location.Location)
	}
	// the password file sits in the work folder, which Docker Desktop shares
	// anyway; not in the instance folder, which an archive reads
	passFile, removePassFile, err := resticPasswordFile(core.WorkDir.String(), r.Password)
	if err != nil {
		return "", err
	}
	defer removePassFile()

	cmdArgs := []string{"run", "--rm"}
	where := "/repo"
	var options []string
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
	}
	cmdArgs = append(cmdArgs, "-v", core.ToSprintf("%s:%s:ro", resticAbs(passFile), core.ResticPasswordMount))
	cmdArgs = append(cmdArgs, customMounts...)
	if seconds > 0 {
		cmdArgs = append(cmdArgs, "--entrypoint", "timeout", core.ImageRestic, strconv.Itoa(seconds), "restic")
	} else {
		cmdArgs = append(cmdArgs, core.ImageRestic)
	}
	cmdArgs = append(append(cmdArgs, "-r", where, "--password-file", core.ResticPasswordMount), options...)
	if r.ReadOnly {
		cmdArgs = append(cmdArgs, "--no-lock")
	}
	cmdArgs = append(cmdArgs, resticArgs...)

	// argv execution: paths with spaces are passed as literal arguments,
	// never parsed by a shell
	res, err := core.ExecCommand(nil, core.Virtualizer, cmdArgs...)
	if err != nil {
		res = []byte(r.Location.hide(string(res)))
		output := core.RedactSecrets(strings.TrimSpace(string(res)))
		core.LogWarn(err, "restic command failed for %s: %s (output: %s)", r.Label, strings.Join(resticArgs, " "), output)
		return string(res), core.ToError("restic command failed: %w (output: %s)", err, output)
	}
	return string(res), nil
}

// Snapshots lists the archives in the repository, newest first.
func (r ResticRepo) Snapshots() ([]ResticSnapshotInfo, error) {
	res, err := r.Run([]string{"snapshots", "--json"}, nil)
	if err != nil {
		return nil, core.ToError("failed to run restic snapshots: %w", err)
	}
	list, err := parseResticSnapshots(res)
	if err != nil {
		return nil, err
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Time.After(list[j].Time) })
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
// parts written as the set's files under a new stamp, with a copy of the
// repository's password. The staging folder goes afterwards; a failure
// leaves no partial set. It returns the set's stamp.
func ArchiveToSet(repo ResticRepo, snapshotID string, target ArchiveSetTarget) (stamp string, err error) {
	instances, err := filepath.Abs(core.WorkDir.Join(core.InstancesWord).String())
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
		if err := core.CallVirtualizer([]string{"run", "--rm", "-v", instances + ":/w", core.ImageBusybox, "rm", "-rf", "/w/" + stageName}); err != nil {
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
	core.ClaimFolderContents(stageDir)
	staged := filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveRoot))
	stagedDump := filepath.Join(stageDir, filepath.FromSlash(core.ResticArchiveDBDump))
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
	if pass := repo.Password; pass != "" {
		if err = writeNewPrivateFile(prefix+core.SnapshotResticPasswordSuffix, []byte(pass+"\n")); err != nil {
			return "", err
		}
		written = append(written, prefix+core.SnapshotResticPasswordSuffix)
	}
	dataFile, folderFile := filepath.Base(prefix+core.SnapshotDataSuffix), filepath.Base(prefix+core.SnapshotFolderSuffix)
	backupAbs, _ := filepath.Abs(destFolder)
	written = append(written, prefix+core.SnapshotDataSuffix, prefix+core.SnapshotFolderSuffix)
	if err = core.CallVirtualizer([]string{"run", "--rm", "-v", stageDir + ":/stage:ro", "-v", backupAbs + ":/out", core.ImageBusybox,
		"sh", "-c", archiveSetScript, "sh", dataFile, folderFile}); err != nil {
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
	markArchives(archives, time.Now(), RetentionOf(givenName))
	return archives, nil
}

// parseResticSnapshots reads `restic snapshots --json` output. Docker writes
// its own messages (an image pull) into the same combined output, so the JSON
// array is also looked for line by line. Output without a valid array is an
// error that shows the output: it is restic's (or docker's) message.
func parseResticSnapshots(out string) ([]ResticSnapshotInfo, error) {
	list := []ResticSnapshotInfo{}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &list); err == nil {
		return list, nil
	}
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "[") {
			continue
		}
		list = []ResticSnapshotInfo{}
		if err := json.Unmarshal([]byte(line), &list); err == nil {
			return list, nil
		}
	}
	return nil, core.ToError("could not read the restic snapshot list: %s", strings.TrimSpace(out))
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
		for _, line := range strings.Split(out, "\n") {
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

// ResticPrune removes the archives past the instance's retention, by the
// rules that prune its snapshots (the newest archive is always kept): the
// archives are listed and marked, and those marked PRUNE are forgotten
// (`restic forget <ids> --prune`). Without a repository there is nothing to
// prune, and none is created; with nothing marked, restic is not asked to
// forget anything.
func ResticPrune(givenName string) (err error) {
	done := core.ActionStart("archive prune", givenName)
	defer func() { done(err, recover()) }()
	if !resticRepoExists(core.GetInternalName(givenName)) {
		core.LogInfo("Instance %s has no restic archives; nothing to prune.", givenName)
		return nil
	}
	archives, err := ResticSnapshots(givenName)
	if err != nil {
		return err
	}
	var forget []string
	for _, a := range archives {
		if !a.Keep {
			forget = append(forget, a.ID)
		}
	}
	r := RetentionOf(givenName)
	if len(forget) == 0 {
		core.LogDecision(givenName, "archive prune").Str("choice", "nothing").Int("archives", len(archives)).
			Msgf("All %d restic archive(s) of %s are within the retention (%d days, %d weekly, %d monthly); nothing to forget.", len(archives), givenName, r.KeepDays, r.KeepWeekly, r.KeepMonthly)
		return nil
	}
	core.LogDecision(givenName, "archive prune").Str("choice", "forget").Strs("ids", forget).Int("kept", len(archives)-len(forget)).
		Msgf("Pruning restic archives of %s: forgetting %d of %d, by the retention (%d days, %d weekly, %d monthly).", givenName, len(forget), len(archives), r.KeepDays, r.KeepWeekly, r.KeepMonthly)
	_, err = RunResticCommand(givenName, append(append([]string{"forget"}, forget...), "--prune"), nil)
	return err
}

// shortResticID is the first 8 characters of a restic snapshot id, as
// restic itself shows them.
func shortResticID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
