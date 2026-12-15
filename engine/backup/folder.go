package backup

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"gopkg.in/yaml.v3"
)

// folderArchiveExcludes are the tar --exclude patterns of the folder part of
// a snapshot, for members named "./<path>": the backups themselves
// (BackupExcludedFolders), and the contents of the ELN's logs and of the
// release's old dump folder (the folders stay, empty).
func folderArchiveExcludes() []string {
	var excludes []string
	for _, folder := range core.BackupExcludedFolders {
		excludes = append(excludes, "./"+folder)
	}
	for _, kept := range externalKeptFolders {
		excludes = append(excludes, "./shared/"+kept+"/*")
	}
	return excludes
}

// FolderArchiveScript is the busybox script that writes the folder part of a
// snapshot of the instance folder mounted at /src to /out/<file>.
func FolderArchiveScript(file string) string {
	excludes := ""
	for _, e := range folderArchiveExcludes() {
		excludes += " --exclude=" + core.ShellQuoteArg(e)
	}
	return "cd /src && tar" + excludes + " -czf /out/" + core.ShellQuoteArg(file) + " ."
}

// archiveInstanceFolder writes the folder part of a snapshot to dest (a new
// file): the whole instance folder — compose files, .env, shared/pullin,
// services/ — but the backups and the ELN's logs (folderArchiveExcludes),
// through a busybox container, as the folder may hold files the containers
// created as root. It is written under a temporary name in dest's folder,
// verified, and only then renamed to dest.
func archiveInstanceFolder(givenName, dest string) error {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return errors.New("instance name is invalid")
	}
	instancePath, err := filepath.Abs(core.WorkDir.Join(core.InstancesWord, name).String())
	if err != nil {
		return err
	}
	if dest, err = filepath.Abs(dest); err != nil {
		return err
	}
	tmp := partialPath(dest)
	_ = os.Remove(tmp) // a leftover of an interrupted run
	core.LogInfo("Backing up the folder of %s (without its backups and logs)...", givenName)
	argv := []string{"run", "--rm", "-v", instancePath + ":/src:ro", "-v", filepath.Dir(dest) + ":/out", core.ImageBusybox, "sh", "-c", FolderArchiveScript(filepath.Base(tmp))}
	timed := core.TimeStep(givenName, "folder archive")
	err = core.CallVirtualizer(argv)
	timed(err)
	if err != nil {
		_ = os.Remove(tmp)
		return core.ToError("failed to archive the folder of %s: %w", givenName, err)
	}
	if !core.ExistingFile(tmp) {
		return core.ToError("the archive of the folder of %s was not created", givenName)
	}
	defer func() { _ = os.Remove(tmp) }() // gone after a successful move
	claimFiles(filepath.Dir(dest), []string{filepath.Base(tmp)})
	if err := VerifyBackupFile(tmp); err != nil {
		return core.ToError("the archive of the folder of %s is damaged: %w", givenName, err)
	}
	return moveIntoSnapshot(tmp, dest)
}

// FolderRestoreScript puts the folder part of a snapshot into a new
// instance's folder, run as `sh -c <script> sh <instance folder> <archive>`.
// Nothing is touched until the archive has been listed and extracted in full
// into a temp folder. shared/ and services/ are then updated in place (as
// the external folders always were: files the archive lacks go, the contents of
// shared/backup and shared/log stay the instance's own), and every other
// file of the archive is copied over — but the three compose files, which
// chemOrc prepared for the new instance (its port, its ELN, its own admin
// file, names and keys), and the backups, which no archive holds.
func FolderRestoreScript() string {
	skip := strings.Join([]string{core.ComposeFilename, core.OrcComposeFilename, core.AdminComposeFilename}, " ")
	for _, folder := range core.BackupExcludedFolders {
		skip += " " + folder
	}
	prune := ""
	for i, k := range externalKeptFolders {
		if i > 0 {
			prune += " -o"
		}
		prune += " -path shared/" + k
	}
	return `set -e
cd "$1"
tar -tzf "$2" >/dev/null
rm -rf .folder_restore_tmp
mkdir .folder_restore_tmp
tar -xzf "$2" -C .folder_restore_tmp
for f in ` + skip + `; do rm -rf ".folder_restore_tmp/$f"; done
for d in shared services; do
  [ -d ".folder_restore_tmp/$d" ] || continue
  mkdir -p "$d"
  find "$d" \(` + prune + ` \) -prune -o ! -type d -print | while IFS= read -r f; do
    [ -e ".folder_restore_tmp/$f" ] || [ -L ".folder_restore_tmp/$f" ] || rm -f "$f"
  done
done
cp -a .folder_restore_tmp/. ./
rm -rf .folder_restore_tmp
`
}

// RestoreFolderInto restores the folder part of a snapshot (archivePath)
// into the folder of givenName, a new instance (FolderRestoreScript),
// through a busybox container: the archive's files may belong to root.
func RestoreFolderInto(givenName, archivePath string) (err error) {
	name := core.InternalNameOrEmpty(givenName)
	if name == "" {
		return errors.New("instance name is invalid")
	}
	if archivePath, err = filepath.Abs(archivePath); err != nil {
		return err
	}
	if !core.ExistingFile(archivePath) {
		return core.ToError("no folder archive at %s", archivePath)
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would restore the folder of %s from %s", givenName, archivePath)
		return nil
	}
	if IsEncryptedFile(archivePath) {
		// busybox reads a plain archive: a private copy for the restore only
		scratch, errTmp := os.MkdirTemp(core.WorkDir.String(), ".restore-folder-")
		if errTmp != nil {
			return errTmp
		}
		defer os.RemoveAll(scratch)
		plain := filepath.Join(scratch, filepath.Base(PlainName(archivePath)))
		if err := DecryptSetFileTo(archivePath, plain, core.SnapshotFileMode); err != nil {
			return core.ToError("could not decrypt %s: %w", filepath.Base(archivePath), err)
		}
		if archivePath, err = filepath.Abs(plain); err != nil {
			return err
		}
	}
	instancePath, err := filepath.Abs(core.WorkDir.Join(core.InstancesWord, name).String())
	if err != nil {
		return err
	}
	argv := []string{"run", "--rm", "-v", instancePath + ":/mountedFolder", "-v", filepath.Dir(archivePath) + ":/archive:ro", core.ImageBusybox,
		"sh", "-c", FolderRestoreScript(), "sh", "/mountedFolder", "/archive/" + filepath.Base(archivePath)}
	timed := core.TimeStep(givenName, "folder restore")
	err = core.CallVirtualizer(argv)
	timed(err)
	if err != nil {
		return core.ToError("failed to restore the folder of %s from %s: %w", givenName, filepath.Base(archivePath), err)
	}
	core.LogInfo("Restored the folder of %s from %s.", givenName, filepath.Base(archivePath))
	return nil
}

// settingsLeftOut are the keys of an instance's section of chem_orc.yml a
// settings file leaves out: the archive password has its own file.
var settingsLeftOut = []string{strings.ToLower(core.ResticPasswordKey)}

// WriteSettingsFile writes the instance's section of chem_orc.yml to dest
// (a new file, private), without settingsLeftOut.
func WriteSettingsFile(givenName, dest string) error {
	live := core.Conf.GetStringMap(core.JoinKey(core.InstancesWord, givenName))
	if len(live) == 0 {
		return core.ToError("%s has no section in %s", givenName, core.DefaultConfigFilepath)
	}
	// a copy: the map is the configuration's own
	section := make(map[string]any, len(live))
	for key, value := range live {
		if !slices.Contains(settingsLeftOut, strings.ToLower(key)) {
			section[key] = value
		}
	}
	content, err := yaml.Marshal(section)
	if err != nil {
		return err
	}
	return writeNewPrivateFile(dest, content)
}

// ReadSettingsFile reads a settings file (WriteSettingsFile).
func ReadSettingsFile(path string) (map[string]any, error) {
	content, err := ReadSetFile(path)
	if err != nil {
		return nil, err
	}
	settings := map[string]any{}
	if err := yaml.Unmarshal(content, &settings); err != nil {
		return nil, core.ToError("%s is damaged: %w", filepath.Base(path), err)
	}
	return settings, nil
}

// writeNewPrivateFile writes content to path, which must not exist yet,
// readable by its owner only.
func writeNewPrivateFile(path string, content []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, core.PrivateFileMode)
	if err != nil {
		return err
	}
	if _, err := f.Write(content); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return err
	}
	return os.Chmod(path, core.PrivateFileMode)
}

// externalKeptFolders are the folders of shared/ that belong to the running
// instance rather than to its configuration: the release's old dump folder
// and the ELN's logs. The folder part of a snapshot leaves their contents
// out, and a restore keeps the new instance's own.
var externalKeptFolders = []string{"backup", "log"}
