package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"go.yaml.in/yaml/v3"
)

// SnapshotSet is one snapshot of an instance: the absolute paths of its
// files in instances/<internal-name>/backup/, "" for a part it doesn't
// hold. A full snapshot (PortionFull) holds DB, Data, Folder and Settings
// (Full); a database-only one (PortionDB) the dump with its keys.
type SnapshotSet struct {
	Stamp string
	Dir   string
	DB    string
	Data  string
	// Folder is the instance folder (SnapshotFolderSuffix).
	Folder string
	// Settings is the instance's section of chem_orc.yml
	// (SnapshotSettingsSuffix).
	Settings string
	// Secrets holds the keys the dump depends on (SnapshotSecretsSuffix).
	Secrets string
	// Installation is a copy of the installation's key
	// (SnapshotInstallationSuffix).
	Installation string
	// Compose holds the instance's compose files and `docker compose
	// config` (SnapshotComposeSuffix).
	Compose string
	// Logs holds the tails of the containers' logs (SnapshotLogsSuffix),
	// when the instance has containers.
	Logs string
	// Manifest is the plain manifest of an encrypted set
	// (BackupManifestSuffix); "" for a plain set.
	Manifest string
}

// Encrypted reports whether the set's files are encrypted.
func (set SnapshotSet) Encrypted() bool {
	return set.Manifest != "" || IsEncryptedFile(set.DB)
}

// Full reports whether the set holds everything a restore needs: the
// database, the data, the instance folder and its settings.
func (set SnapshotSet) Full() bool {
	return set.DB != "" && set.Data != "" && set.Folder != "" && set.Settings != ""
}

// files are the set's files, "" for a part it doesn't hold.
func (set SnapshotSet) files() []string {
	return []string{set.DB, set.Data, set.Folder, set.Settings, set.Secrets, set.Installation, set.Compose, set.Logs, set.Manifest}
}

// parts are the fields of the set's data files (all but the manifest),
// to be filled in or renamed.
func (set *SnapshotSet) parts() []*string {
	return []*string{&set.DB, &set.Data, &set.Folder, &set.Settings, &set.Secrets, &set.Installation, &set.Compose, &set.Logs}
}

// InstanceSnapshot takes a snapshot of an instance (see TakeSnapshot). A
// full one goes to the remote place of its snapshots too, when they have
// one: the set taken here is sent, never a second one (sendPending).
func InstanceSnapshot(givenName, portion string) (err error) {
	return instanceSnapshot(givenName, portion, false)
}

// The snapshot before eln and worker get another image.
func init() {
	compose.SnapshotBeforeELN = func(givenName string) (string, error) {
		set, err := TakeSnapshot(givenName, core.PortionFull)
		return set.Stamp, err
	}
}

// InstanceSnapshotVerified takes a snapshot (see InstanceSnapshot) and reads
// it through at once (VerifySnapshot), before it is sent anywhere. A set
// found damaged is an error, so that a scheduled run is recorded as failed;
// the damaged set is kept here, not sent, and listed with its result.
func InstanceSnapshotVerified(givenName, portion string) (err error) {
	return instanceSnapshot(givenName, portion, !core.DryRun())
}

// takeSnapshot is TakeSnapshot; a seam for tests.
var takeSnapshot = TakeSnapshot

// instanceSnapshot takes the snapshot of a run: into the backup folder,
// read through first when verify, then, when it is full, sent to the remote
// place of the snapshots with whatever an earlier run could not send. A
// database-only dump, for manual use, stays here.
func instanceSnapshot(givenName, portion string, verify bool) (err error) {
	done := core.ActionStart("snapshot", givenName)
	defer func() { done(err, recover()) }()
	full, err := snapshotPortions(portion)
	if err != nil {
		return err
	}
	// Dry-run safe: TakeSnapshot returns before touching anything under --dry-run.
	set, err := takeSnapshot(givenName, portion)
	if err != nil || core.DryRun() {
		if err == nil && full {
			if p, errPlace := PlaceOf(givenName, core.BackupKindSnapshot); errPlace == nil && p.Location != "" {
				core.LogInfo("[DRY-RUN] would send the snapshot of %s to %s%s", givenName, p.Location, map[bool]string{true: "", false: " and remove it here"}[p.Local])
			}
		}
		return err
	}
	if verify {
		res, err := verifySnapshot(givenName, set.Stamp)
		if err != nil {
			return err
		}
		if !res.OK {
			return core.ToError("snapshot %s of %s was taken but failed its verification: %s", set.Stamp, givenName, res.Reason)
		}
	}
	if !full {
		return nil
	}
	return sendPending(givenName, set.Stamp)
}

// snapshotPortions says whether a snapshot portion is the full one.
func snapshotPortions(portion string) (full bool, err error) {
	switch portion {
	case core.PortionFull, "":
		return true, nil
	case core.PortionDB:
		return false, nil
	}
	return false, core.ToError("unknown snapshot portion %q (want %s or %s)", portion, core.PortionFull, core.PortionDB)
}

// TakeSnapshot snapshots an instance into one set in its backup folder:
// in full (portion PortionFull) its database, its user data, its folder
// (without the backups and the ELN's logs) and its section of chem_orc.yml;
// or (PortionDB) only its database. Every set also holds the keys of the
// dump, a copy of the installation's key and the compose files. chemOrc owns
// the set's names: one stamp, taken here once, for every file, whatever the clocks of
// the containers that produce them say. Each file is verified before it
// counts; a file that can't be moved into the set fails the snapshot and is
// left where it is — the only copy is never deleted. On failure the files of
// the set written so far are removed again, so a failed snapshot leaves no
// partial set behind.
func TakeSnapshot(givenName, portion string) (set SnapshotSet, err error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return set, core.ToError("Instance name is invalid.")
	}
	full, err := snapshotPortions(portion)
	if err != nil {
		return set, err
	}
	wantDB, wantData := true, full
	if err := CheckBackupMount(givenName); err != nil {
		return set, err
	}

	destFolder := core.InstanceBackupDir(name)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would snapshot (%s) instance %s into %s", portion, givenName, destFolder)
		return set, nil
	}
	if err := os.MkdirAll(destFolder, 0700); err != nil {
		return set, core.ToError("Failed to create consolidated snapshot folder on host %s: %w", destFolder, err)
	}

	if err := requireSnapshotSpace(givenName, "a snapshot of "+givenName, destFolder, wantData, true); err != nil {
		return set, err
	}

	stamp, err := newSnapshotStamp(destFolder, name)
	if err != nil {
		return set, err
	}
	prefix := core.ToSprintf("%s-%s-%s", name, core.GetELNVersion(givenName), stamp)
	set = SnapshotSet{Stamp: stamp, Dir: destFolder}
	// Whatever carries this stamp is this run's: a failure or an interrupt
	// removes it, so no partial set is left to be listed like a complete one.
	cleanup := func() { removeSnapshotStamp(destFolder, name, stamp) }
	stopWatch := core.OnInterrupt(core.ToSprintf("snapshot of %s", givenName), cleanup)
	defer func() {
		stopWatch()
		if err != nil {
			cleanup()
			set = SnapshotSet{}
		}
	}()

	if full {
		dest := filepath.Join(destFolder, prefix+core.SnapshotFolderSuffix)
		if err := archiveInstanceFolder(givenName, dest); err != nil {
			return set, core.ToError("could not back up the instance folder: %w", err)
		}
		set.Folder = dest
		dest = filepath.Join(destFolder, prefix+core.SnapshotSettingsSuffix)
		if err := WriteSettingsFile(givenName, dest); err != nil {
			return set, core.ToError("could not write the settings of %s to %s: %w", givenName, dest, err)
		}
		set.Settings = dest
	}

	if err := snapshotDBAndData(givenName, wantDB, wantData, prefix, &set); err != nil {
		return set, err
	}

	// A dump is only usable with the keys it was encrypted with: keep them
	// in the set, private (a restore with new keys wipes every user's 2FA).
	if wantDB {
		secrets, err := InstanceSecrets(givenName)
		if err != nil {
			return set, core.ToError("could not read the keys of %s: %w", givenName, err)
		}
		if len(secrets) == 0 {
			core.LogWarn(nil, "Found no OTP_SECRET_KEY/SECRET_KEY_BASE for %s; this snapshot carries none, and an instance restored from it gets new keys.", givenName)
		} else {
			dest := filepath.Join(destFolder, prefix+core.SnapshotSecretsSuffix)
			if err := WriteSecretsFile(dest, secrets); err != nil {
				return set, core.ToError("could not write the snapshot's keys to %s: %w", dest, err)
			}
			set.Secrets = dest
		}
	}

	// A copy of the installation's key, from which a lost key is recovered.
	if key := core.CurrentInstallationKey(); key.ID() != "" {
		dest := filepath.Join(destFolder, prefix+core.SnapshotInstallationSuffix)
		if err := core.WriteInstallationFile(dest, key, true); err != nil {
			return set, core.ToError("could not write the copy of the installation key to %s: %w", dest, err)
		}
		set.Installation = dest
	}

	// The compose files as they are, and what Compose made of them: a new
	// instance made from this set takes the admin's file and the ELN release
	// from here, an in-place restore compares the admin's file.
	composeDest := filepath.Join(destFolder, prefix+core.SnapshotComposeSuffix)
	if err := WriteComposeArchive(givenName, core.WorkPath(core.InstancesWord, name), composeDest); err != nil {
		return set, core.ToError("could not write the compose files to %s: %w", composeDest, err)
	}
	set.Compose = composeDest

	// The tails of the containers' logs, for diagnosis later; a snapshot
	// doesn't fail for them.
	logsDest := filepath.Join(destFolder, prefix+core.SnapshotLogsSuffix)
	if written, err := WriteLogsArchive(givenName, logsDest); err != nil {
		core.LogWarn(err, "Could not store the containers' logs of %s with the snapshot; the snapshot is complete without them", givenName)
	} else if written {
		set.Logs = logsDest
	}

	// Encrypted at the end, every file of the set: only the recipient (the
	// public key) is needed here.
	if enc := EncryptionOf(givenName); enc.Enabled {
		if err := encryptSet(givenName, &set, filepath.Join(destFolder, prefix), core.GetELNVersion(givenName), enc); err != nil {
			return set, err
		}
	}

	moved := 0
	for _, f := range set.files() {
		if f != "" {
			moved++
		}
	}
	kind := "full"
	if !full {
		kind = "database-only (not restorable on its own)"
	}
	core.LogInfo("Snapshot successful. Saved %s snapshot %s of %s (%d files) in %s", kind, stamp, givenName, moved, destFolder)
	return set, nil
}

// snapshotDBAndData runs the image's own backup (`chemotion backup` in a
// one-off eln container) and moves the dump and/or data archive it writes to the
// instance's /backup mount into the set as <prefix><suffix>. The container
// names its files by its own clock; they are told apart from leftovers of
// earlier runs by listing the folder before and after.
func snapshotDBAndData(givenName string, wantDB, wantData bool, prefix string, set *SnapshotSet) error {
	name := core.GetInternalName(givenName)
	instanceDir := core.WorkPath(core.InstancesWord, name)

	hostBackupDir, err := snapshotDumpDir(givenName, instanceDir)
	if err != nil {
		return err
	}

	// Ensure db service is running, and leave it as it was found: a snapshot
	// of a stopped instance (duplicate, a scheduled snapshot) must not leave
	// its database running.
	running, err := core.RunningComposeServices(instanceDir)
	if err != nil {
		return err
	}
	if !running[core.ServiceDB] {
		defer func() {
			if err := core.CallVirtualizerDir(instanceDir, []string{"compose", "stop", "--timeout", core.StopTimeoutSeconds, core.ServiceDB}); err != nil {
				core.LogWarn(err, "Could not stop the database of %s again after the snapshot", givenName)
			}
		}()
	}
	if err := startDB(instanceDir, running[core.ServiceDB]); err != nil {
		return core.ToError("failed to start the database container: %w", err)
	}

	if err := waitDBReady(instanceDir); err != nil {
		return err
	}

	before, err := ContainerBackupFiles(hostBackupDir)
	if err != nil {
		return err
	}

	if err := runContainerBackup(givenName, instanceDir, wantDB, wantData); err != nil {
		return err
	}
	srcDB, srcData, err := newContainerBackup(hostBackupDir, before, wantDB, wantData)
	if err != nil {
		return err
	}

	// The container wrote them as root, 0644: hand them to the user, private,
	// before they are read and moved (moveIntoSnapshot copies whatever is
	// still not the user's).
	var created []string
	for _, f := range []string{srcDB, srcData} {
		if f != "" {
			created = append(created, f)
		}
	}
	claimFiles(hostBackupDir, created)

	for _, m := range []struct {
		kind, src, suffix string
		into              *string
	}{
		{"Database", srcDB, core.SnapshotDBSuffix, &set.DB},
		{"Data", srcData, core.SnapshotDataSuffix, &set.Data},
	} {
		if m.src == "" {
			continue
		}
		src := filepath.Join(hostBackupDir, m.src)
		if err := VerifyBackupFile(src); err != nil {
			return core.ToError("%s backup integrity check failed (the file is left at %s): %w", m.kind, src, err)
		}
		dest := filepath.Join(set.Dir, prefix+m.suffix)
		if err := moveIntoSnapshot(src, dest); err != nil {
			return core.ToError("%s backup could not be moved into the snapshot folder (the file is left at %s): %w", m.kind, src, err)
		}
		*m.into = dest
	}

	removeDanglingLinks(hostBackupDir)
	return nil
}

// snapshotDumpDir is the host folder the instance mounts at /backup, made if
// need be, once its compose.orc.yml is written again.
func snapshotDumpDir(givenName, instanceDir string) (string, error) {
	// Update/correct compose.orc.yml first, if compose.yml exists: it may
	// move the /backup mount (a folder taken over from chemCLI still has
	// chemCLI's), and the container writes where the files say when it runs.
	if err := compose.RewriteOrcFile(givenName); err != nil {
		core.LogWarn(err, "Failed to write/correct compose.orc.yml for %s", givenName)
	}

	// Detect how /backup is mounted as the instance's compose files now say
	mountSrc := GetBackupMountPath(instanceDir)
	hostBackupDir := mountSrc
	if !filepath.IsAbs(mountSrc) {
		hostBackupDir = filepath.Clean(filepath.Join(instanceDir, mountSrc))
	}
	if err := os.MkdirAll(hostBackupDir, 0755); err != nil {
		return "", core.ToError("Failed to create backup directory on host: %s. %w", hostBackupDir, err)
	}
	core.ClaimFolder(hostBackupDir)
	return hostBackupDir, nil
}

// runContainerBackup runs the image's backup of the database, the data, or
// both in a one-off eln container.
func runContainerBackup(givenName, instanceDir string, wantDB, wantData bool) error {
	// Run container backup using the command "chemotion backup" in a one-off eln container;
	// BACKUP_WHAT selects the portion (the script's default is both).
	var flags []string
	switch {
	case wantDB && !wantData:
		flags = append(flags, "-e", "BACKUP_WHAT=db")
	case wantData && !wantDB:
		flags = append(flags, "-e", "BACKUP_WHAT=data")
	}
	argv := compose.ElnOneOffArgv(flags, "chemotion", "backup")
	core.LogInfo("Starting container-native snapshot for instance %s...", givenName)
	step := "database dump and data archive"
	switch {
	case wantDB && !wantData:
		step = "database dump"
	case wantData && !wantDB:
		step = "data archive"
	}
	timed := core.TimeStep(givenName, step)
	errBackup := core.CallVirtualizerDir(instanceDir, argv)
	timed(errBackup)
	if errBackup != nil {
		return core.ToError("container snapshot failed: %w", errBackup)
	}
	return nil
}

// newContainerBackup finds the dump and the data archive a container backup
// wrote to dir, as they were wanted: the files that are not in before.
func newContainerBackup(dir string, before map[string]bool, wantDB, wantData bool) (srcDB, srcData string, err error) {
	after, err := ContainerBackupFiles(dir)
	if err != nil {
		return "", "", err
	}
	var newDB, newData []string
	for f := range after {
		if before[f] {
			continue
		}
		switch {
		case strings.HasSuffix(f, core.SnapshotDBSuffix):
			newDB = append(newDB, f)
		case strings.HasSuffix(f, core.SnapshotDataSuffix):
			newData = append(newData, f)
		}
	}
	slices.Sort(newDB)
	slices.Sort(newData)

	pick := func(kind string, want bool, found []string) (string, error) {
		switch {
		case !want:
			return "", nil
		case len(found) == 1:
			return found[0], nil
		case len(found) == 0:
			return "", core.ToError("the container backup wrote no new %s file to %s", kind, dir)
		}
		return "", core.ToError("the container backup wrote %d new %s files to %s (%s); expected one", len(found), kind, dir, strings.Join(found, ", "))
	}
	if srcDB, err = pick("database dump", wantDB, newDB); err != nil {
		return "", "", err
	}
	if srcData, err = pick("data archive", wantData, newData); err != nil {
		return "", "", err
	}
	return srcDB, srcData, nil
}

// removeDanglingLinks removes the links backup.sql.gz and backup.data.tar.gz
// the image's script makes in dir to its newest files, which are moved away
// by now. Only symlinks are removed.
func removeDanglingLinks(dir string) {
	for _, link := range []string{"backup" + core.SnapshotDBSuffix, "backup" + core.SnapshotDataSuffix} {
		p := filepath.Join(dir, link)
		if info, err := os.Lstat(p); err == nil && info.Mode()&os.ModeSymlink != 0 {
			if err := os.Remove(p); err != nil {
				core.LogWarn(err, "Could not remove the dangling link %s", p)
			}
		}
	}
}

// containerBackupRegexp matches the files the image's backup script writes:
// backup-<its own stamp>.sql.gz / .data.tar.gz.
var containerBackupRegexp = regexp.MustCompile(`^backup-[0-9]{6}-[0-9]{6}\.(sql\.gz|data\.tar\.gz)$`)

// ContainerBackupFiles lists the backup script's regular files (not its
// symlinks) in the instance's /backup folder.
func ContainerBackupFiles(dir string) (map[string]bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, core.ToError("Failed to list files in backup directory %s: %w", dir, err)
	}
	files := make(map[string]bool)
	for _, e := range entries {
		if e.Type().IsRegular() && containerBackupRegexp.MatchString(e.Name()) {
			files[e.Name()] = true
		}
	}
	return files, nil
}

// newSnapshotStamp is the one stamp of a new snapshot set: now, on the host
// clock. Should a set with this stamp already exist (two snapshots within a
// second), it waits for the next second rather than mixing two sets. The
// wait is bounded by time, not by a count of tries: a host clock that runs
// slow or steps back can hand out a taken second more than once.
func newSnapshotStamp(destFolder, name string) (string, error) {
	re := SnapshotFileRegexp(name)
	deadline := time.Now().Add(snapshotStampWait)
	for {
		now := time.Now()
		stamp := now.Format(core.FileStampLayout)
		entries, err := os.ReadDir(destFolder)
		if err != nil {
			return "", core.ToError("Failed to list snapshot folder %s: %w", destFolder, err)
		}
		taken := false
		for _, e := range entries {
			if m := re.FindStringSubmatch(e.Name()); m != nil && m[2] == stamp {
				taken = true
				break
			}
		}
		if !taken {
			return stamp, nil
		}
		if now.After(deadline) {
			return "", core.ToError("could not find a free snapshot stamp in %s", destFolder)
		}
		core.ZLog.Debug().Str("stamp", stamp).Msg("Snapshot stamp taken; waiting for the next second.")
		time.Sleep(max(time.Until(now.Truncate(time.Second).Add(time.Second)), snapshotStampPoll))
	}
}

// snapshotStampWait bounds how long newSnapshotStamp waits for a free
// second; snapshotStampPoll is its shortest pause between looks.
const (
	snapshotStampWait = 5 * time.Second
	snapshotStampPoll = 50 * time.Millisecond
)

// moveIntoSnapshot moves src to dest, which must not exist yet, leaving it
// mode SnapshotFileMode and owned by the current user. A file the user owns
// is renamed; otherwise (still root's, see claimFiles), or where a rename
// isn't possible (another file system, a folder the user may not change),
// it is copied to a temporary name, the copy renamed into place, and only
// then the source removed — a failure at any step leaves the source where
// it was. A source that then can't be removed is only a leftover copy,
// reported but not an error.
func moveIntoSnapshot(src, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return core.ToError("%s already exists", dest)
	}
	// a link (or anything but a file) is not followed: what it names is
	// not a backup
	if info, err := os.Lstat(src); err != nil {
		return err
	} else if !info.Mode().IsRegular() {
		return core.ToError("%s is not a regular file", src)
	}
	if owned, err := core.OwnedByCurrentUser(src); err == nil && owned {
		if err := os.Rename(src, dest); err == nil {
			return os.Chmod(dest, core.SnapshotFileMode)
		}
	}
	tmp := filepath.Join(filepath.Dir(dest), core.CopyingFilePrefix+filepath.Base(dest))
	if err := core.CopyFileMode(src, tmp, core.SnapshotFileMode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dest); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Remove(src); err != nil {
		core.LogWarn(err, "Moved %s into the snapshot as %s, but could not remove the original; it is safe to delete.", src, dest)
	}
	return nil
}

// claimFiles makes files a container wrote into dir (names, not paths)
// private to the user running chemOrc: mode SnapshotFileMode and, where they
// belong to someone else (root, with a rootful Docker), owned by the user —
// which only root can arrange, so through a busybox container. Files already
// the user's (rootless Docker, Docker Desktop) are only chmod-ed. Best
// effort: a failure is logged, and moveIntoSnapshot then copies the file
// into a new one of the user's instead.
func claimFiles(dir string, names []string) {
	var foreign []string
	for _, n := range names {
		// one that can't even be looked at is someone else's too
		if owned, err := core.OwnedByCurrentUser(filepath.Join(dir, n)); (err == nil && !owned) || (err != nil && !os.IsNotExist(err)) {
			foreign = append(foreign, n)
		}
	}
	if len(foreign) > 0 && os.Getuid() >= 0 {
		absDir, err := filepath.Abs(dir)
		if err != nil {
			absDir = dir
		}
		quoted := make([]string, len(foreign))
		for i, n := range foreign {
			quoted[i] = core.ShellQuoteArg(n)
		}
		files := strings.Join(quoted, " ")
		// only files: chown and chmod would follow a link
		script := core.ToSprintf("cd /claim && for f in %s; do if [ -f \"$f\" ] && [ ! -L \"$f\" ]; then chown -h %d:%d -- \"$f\" && chmod %o -- \"$f\" || exit 1; fi; done", files, os.Getuid(), os.Getgid(), core.SnapshotFileMode)
		if err := core.CallVirtualizer(core.HelperRun("-v", absDir+":/claim", core.ImageBusybox, "sh", "-c", script)); err != nil {
			core.LogWarn(err, "Could not hand %s in %s over to the current user; copying them instead.", strings.Join(foreign, ", "), dir)
		}
	}
	for _, n := range names {
		p := filepath.Join(dir, n)
		if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
			continue // os.Chmod follows a link
		}
		if owned, err := core.OwnedByCurrentUser(p); err == nil && owned {
			if err := os.Chmod(p, core.SnapshotFileMode); err != nil {
				core.LogWarn(err, "Could not make %s private to the current user", p)
			}
		}
	}
}

// removeSnapshotStamp removes every file of the set with stamp in dir —
// finished files, and the hidden temporary names (partialPath,
// moveIntoSnapshot's copies) a file has while it is written — and nothing
// else: newSnapshotStamp hands each run a stamp no file carries yet, so they
// are all this run's. Best effort.
func removeSnapshotStamp(dir, name, stamp string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	re := SnapshotFileRegexp(name)
	for _, e := range entries {
		base := strings.TrimPrefix(strings.TrimPrefix(e.Name(), core.PartialFilePrefix), core.CopyingFilePrefix)
		if e.IsDir() {
			continue
		}
		if m := re.FindStringSubmatch(base); m != nil && m[2] == stamp {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				core.LogWarn(err, "Could not remove %s of the unfinished snapshot %s", e.Name(), stamp)
			}
		}
	}
}

// partialPath is where a file is written before it is complete: a hidden
// name in the same folder, keeping the suffix (VerifyBackupFile goes by it)
// and matching no snapshot or backup-script pattern.
func partialPath(dest string) string {
	return filepath.Join(filepath.Dir(dest), core.PartialFilePrefix+filepath.Base(dest))
}

var BypassBackupVerificationInTests = true

// openSetFile is OpenSetFile; a variable so that a test can count the opens.
var openSetFile = OpenSetFile

// VerifyBackupFile verifies that a backup file is complete: a readable gzip
// stream throughout, and then by kind. A database dump (".sql.gz") must be
// a complete plain pg_dump (VerifyPgDump: header, trailer): the image's backup
// script pipes pg_dump into gzip without pipefail, so a failed pg_dump leaves
// a valid gzip of an empty or cut-off dump. A ".tar.gz" must be a valid tar
// holding at least one entry.
func VerifyBackupFile(filePath string) error {
	if BypassBackupVerificationInTests && testing.Testing() {
		return nil
	}
	f, err := openSetFile(filePath)
	if err != nil {
		return err
	}
	defer f.Close()
	kind := PlainName(filePath) // an encrypted file is checked by what it holds

	gr, err := gzip.NewReader(f)
	if err != nil {
		return core.ToError("invalid gzip format: %w", err)
	}
	defer gr.Close()

	switch {
	case strings.HasSuffix(kind, core.SnapshotDBSuffix):
		return verifyPgDumpStream(gr) // the same check RestoreDBFromFile makes before it changes anything
	case strings.HasSuffix(kind, ".tar.gz"):
		tr := tar.NewReader(gr)
		entries := 0
		for {
			_, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				return core.ToError("invalid tar archive structure: %w", err)
			}
			entries++
		}
		if entries == 0 {
			return core.ToError("the archive %s holds no files", filepath.Base(filePath))
		}
		// to the gzip trailer, whose checksum covers the whole stream
		if _, err := io.Copy(io.Discard, gr); err != nil {
			return core.ToError("gzip checksum/decompression failure: %w", err)
		}
	default:
		if _, err = io.Copy(io.Discard, gr); err != nil {
			return core.ToError("gzip checksum/decompression failure: %w", err)
		}
	}
	return nil
}

// GetBackupMountPath is the host folder the eln service mounts at /backup
// (elnMount): the instance's snapshot folder, which compose.orc.yml mounts
// there (core.BackupMountSourceOf), also when no compose file says so yet.
func GetBackupMountPath(instanceDir string) string {
	if source, err := elnMount(instanceDir, core.BackupMountTarget); err == nil && source != "" {
		return source
	}
	return core.BackupMountSourceOf(filepath.Base(instanceDir))
}

// CheckBackupMount refuses an instance whose compose.override.yml (the
// admin's file) mounts something at /backup of the eln service itself:
// chemOrc mounts the snapshot folder there, and with the admin's mount
// winning the dumps would go where chemOrc doesn't look. The folder is
// chosen with chemOrc's setting instead.
func CheckBackupMount(givenName string) error {
	name, err := core.InternalName(givenName)
	if err != nil {
		return err
	}
	path := core.WorkPath(core.InstancesWord, name, core.AdminComposeFilename)
	if !core.ExistingFile(path) {
		return nil
	}
	doc, err := core.ReadYamlNode(path)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return core.ToError("failed to read %s: %w", path, err)
	}
	if len(doc.Content) == 0 {
		return nil
	}
	volumes := core.FindMapValue(core.FindMapValue(core.FindMapValue(doc.Content[0], "services"), core.PrimaryService), "volumes")
	if volumes == nil || volumes.Kind != yaml.SequenceNode {
		return nil
	}
	for _, item := range volumes.Content {
		if src, dst := volumeEntry(item); dst != "" && strings.TrimSuffix(dst, "/") == core.BackupMountTarget {
			entry := item.Value
			if item.Kind != yaml.ScalarNode {
				entry = src + ":" + dst
			}
			folder := src
			if !filepath.IsAbs(folder) {
				if abs, errAbs := filepath.Abs(filepath.Join(core.WorkPath(core.InstancesWord, name), folder)); errAbs == nil {
					folder = abs
				}
			}
			core.LogDecision(givenName, "backup mount").Str("choice", "refuse").Str("file", path).Str("entry", entry).
				Msg("The admin's compose file mounts /backup itself; chemOrc mounts the snapshot folder there.")
			return core.ToError("%s of %s mounts %s itself (services.%s.volumes: %s), where %s mounts the snapshot folder. Remove that line from %s; to keep the snapshots in %s, choose it with `instance settings backups snapshots folder --path %s`",
				core.AdminComposeFilename, givenName, core.BackupMountTarget, core.PrimaryService, entry, core.NameCLI, path, folder, core.ShellQuoteArg(folder))
		}
	}
	return nil
}

// eachComposeFile calls read with the top node of every compose file of the
// instance, in merge order (core.InstanceComposeFiles): a missing or
// empty one is skipped (compose.override.yml may be absent).
func eachComposeFile(instanceDir string, read func(root *yaml.Node)) error {
	for _, file := range core.InstanceComposeFiles {
		path := filepath.Join(instanceDir, file)
		if !core.ExistingFile(path) {
			continue
		}
		doc, err := core.ReadYamlNode(path)
		if errors.Is(err, io.EOF) {
			continue
		}
		if err != nil {
			return core.ToError("failed to read %s: %w", path, err)
		}
		if len(doc.Content) > 0 {
			read(doc.Content[0])
		}
	}
	return nil
}

// elnMount is the source the eln service mounts at target, as Compose
// merges the instance's compose files: a later file's entry for target
// wins, an !override list drops the earlier ones. "" when none mounts it.
func elnMount(instanceDir, target string) (source string, err error) {
	return serviceMount(instanceDir, core.PrimaryService, target)
}

// serviceMount is elnMount for any service.
func serviceMount(instanceDir, service, target string) (source string, err error) {
	err = eachComposeFile(instanceDir, func(root *yaml.Node) {
		volumes := core.FindMapValue(core.FindMapValue(core.FindMapValue(root, "services"), service), "volumes")
		if volumes == nil || volumes.Kind != yaml.SequenceNode {
			return
		}
		if volumes.Tag == "!override" {
			source = ""
		}
		for _, item := range volumes.Content {
			if src, dst := volumeEntry(item); dst != "" && strings.TrimSuffix(dst, "/") == target {
				source = src
			}
		}
	})
	return source, err
}

// VolumeEntry is the source and target of a service's volume entry, in its
// short ("src:dst[:mode]") or long form (source:, target:).
func VolumeEntry(item *yaml.Node) (source, target string) { return volumeEntry(item) }

// volumeEntry is VolumeEntry.
func volumeEntry(item *yaml.Node) (source, target string) {
	switch item.Kind {
	case yaml.ScalarNode:
		parts := strings.Split(item.Value, ":")
		// a Windows path starts with a drive letter: C:\eln\backups:/backup
		if len(parts) >= 3 && len(parts[0]) == 1 && strings.HasPrefix(parts[1], `\`) {
			parts = append([]string{parts[0] + ":" + parts[1]}, parts[2:]...)
		}
		if len(parts) >= 2 {
			return parts[0], parts[1]
		}
	case yaml.MappingNode:
		if src, dst := core.FindMapValue(item, "source"), core.FindMapValue(item, "target"); dst != nil {
			if src == nil {
				return "", dst.Value
			}
			return src.Value, dst.Value
		}
	}
	return "", ""
}

// composeVolumeName is the name the instance's compose files give the
// top-level volume key, a later file's winning; "" if none does.
func composeVolumeName(instanceDir, key string) (name string, err error) {
	err = eachComposeFile(instanceDir, func(root *yaml.Node) {
		if n := core.FindMapValue(core.FindMapValue(core.FindMapValue(root, "volumes"), key), "name"); n != nil && n.Value != "" {
			name = n.Value
		}
	})
	return name, err
}

// startDB starts the database of an instance, unless it is running. Never
// `up` with a running one: that starts the services db depends on again too,
// so dbupgrade, which works on the database's files, beside the server that
// uses them, and waits until it ends.
func startDB(instanceDir string, running bool) error {
	if running {
		return nil
	}
	return core.CallVirtualizerDir(instanceDir, []string{"compose", "up", "-d", core.ServiceDB})
}

// dbReadyPause is the time between two questions of waitDBReady; a variable
// so that tests need not wait.
var dbReadyPause = 2 * time.Second

// waitDBReady waits up to 30 seconds for the instance's db container to
// answer pg_isready. The one-off eln containers run with --no-deps, so the
// caller starts db and waits for it first.
func waitDBReady(instanceDir string) error {
	for range 15 {
		if _, err := core.ExecCommandDir(instanceDir, nil, core.Virtualizer, "compose", "exec", "-T", core.ServiceDB, "pg_isready", "-U", "postgres"); err == nil {
			return nil
		}
		time.Sleep(dbReadyPause)
	}
	return core.ToError("Database was not ready in time.")
}
