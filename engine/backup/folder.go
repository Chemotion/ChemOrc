package backup

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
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
	var excludes strings.Builder
	for _, e := range folderArchiveExcludes() {
		excludes.WriteString(" --exclude=" + core.ShellQuoteArg(e))
	}
	return "cd /src && tar" + excludes.String() + " -czf /out/" + core.ShellQuoteArg(file) + " ."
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
	instancePath, err := filepath.Abs(core.WorkPath(core.InstancesWord, name))
	if err != nil {
		return err
	}
	if dest, err = filepath.Abs(dest); err != nil {
		return err
	}
	tmp := partialPath(dest)
	_ = os.Remove(tmp) // a leftover of an interrupted run
	core.LogInfo("Backing up the folder of %s (without its backups and logs)...", givenName)
	argv := core.HelperRun("-v", instancePath+":/src:ro", "-v", filepath.Dir(dest)+":/out", core.ImageBusybox, "sh", "-c", FolderArchiveScript(filepath.Base(tmp)))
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
// into a temp folder, and no file or folder of the instance stands where the
// archive has the other kind. Every file of the archive is then copied over —
// but the three compose files, which chemOrc prepared for the new instance
// (its port, its ELN, its own admin file, names and keys), and the backups,
// which no archive holds. After that shared/ and services/ lose the files the
// archive lacks. The contents of shared/backup and shared/log stay the
// instance's own. The temp folder goes on every exit, and a failure after
// the copy began is reported as a partial restore.
func FolderRestoreScript() string {
	var skip strings.Builder
	skip.WriteString(strings.Join([]string{core.ComposeFilename, core.OrcComposeFilename, core.AdminComposeFilename, folderRestoreTemp}, " "))
	for _, folder := range core.BackupExcludedFolders {
		skip.WriteString(" " + folder)
	}
	var prune strings.Builder
	for i, k := range externalKeptFolders {
		if i > 0 {
			prune.WriteString(" -o")
		}
		prune.WriteString(" -path shared/" + k)
	}
	return `set -e
cd "$1"
tar -tzf "$2" >/dev/null
tmp=` + folderRestoreTemp + `
changing=
trap 'rc=$?; rm -rf "$tmp"; [ "$rc" = 0 ] || [ -z "$changing" ] || echo "the folder was only partly restored" >&2' EXIT
trap 'exit 1' HUP INT TERM
rm -rf "$tmp"
mkdir "$tmp"
tar -xzf "$2" -C "$tmp"
for f in ` + skip.String() + `; do rm -rf "$tmp/$f"; done
if [ ! -L "$tmp/shared" ]; then
  for k in ` + strings.Join(externalKeptFolders, " ") + `; do
    if [ -d "$tmp/shared/$k" ] && [ ! -L "$tmp/shared/$k" ]; then
      find "$tmp/shared/$k" -mindepth 1 -maxdepth 1 -exec rm -rf {} +
    else
      rm -rf "$tmp/shared/$k"
    fi
  done
fi
(cd "$tmp" && find . -mindepth 1) | while IFS= read -r f; do
  if [ -d "$tmp/$f" ] && [ ! -L "$tmp/$f" ]; then
    [ ! -e "$f" ] || [ -d "$f" ] || { echo "$f is a file here and a folder in the archive; nothing was changed" >&2; exit 1; }
  elif [ -d "$f" ] && [ ! -L "$f" ]; then
    echo "$f is a folder here and not one in the archive; nothing was changed" >&2
    exit 1
  fi
done
changing=1
cp -a "$tmp/." ./
for d in shared services; do
  [ -d "$tmp/$d" ] || continue
  find "$d" \(` + prune.String() + ` \) -prune -o ! -type d -print | while IFS= read -r f; do
    [ -e "$tmp/$f" ] || [ -L "$tmp/$f" ] || rm -f "$f"
  done
done
`
}

// folderRestoreTemp is the folder, in the instance's folder, that
// FolderRestoreScript extracts into.
const folderRestoreTemp = ".folder_restore_tmp"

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
	if err := CheckFolderArchive(givenName, archivePath); err != nil {
		return err
	}
	if IsEncryptedFile(archivePath) {
		// busybox reads a plain archive: a private copy for the restore only
		removeOldScratchFolders(core.WorkDir, core.RestoreFolderScratchPrefix)
		scratch, errTmp := os.MkdirTemp(core.WorkDir, core.RestoreFolderScratchPrefix)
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
	instancePath, err := filepath.Abs(core.WorkPath(core.InstancesWord, name))
	if err != nil {
		return err
	}
	argv := core.HelperRun("-v", instancePath+":/mountedFolder", "-v", filepath.Dir(archivePath)+":/archive:ro", core.ImageBusybox,
		"sh", "-c", FolderRestoreScript(), "sh", "/mountedFolder", "/archive/"+filepath.Base(archivePath))
	timed := core.TimeStep(givenName, "folder restore")
	err = core.CallVirtualizer(argv)
	timed(err)
	if err != nil {
		return core.ToError("failed to restore the folder of %s from %s: %w", givenName, filepath.Base(archivePath), err)
	}
	core.LogInfo("Restored the folder of %s from %s.", givenName, filepath.Base(archivePath))
	return nil
}

// WriteSettingsFile writes the instance's section of chem_orc.yml to dest
// (a new file, private). It holds no secret that opens backups: those are
// only in the credentials file (core.CredentialsFilename).
func WriteSettingsFile(givenName, dest string) error {
	live := core.Conf.GetStringMap(core.JoinKey(core.InstancesWord, givenName))
	if len(live) == 0 {
		return core.ToError("%s has no section in %s", givenName, core.DefaultConfigFilepath)
	}
	// a copy: the map is the configuration's own
	section := make(map[string]any, len(live))
	maps.Copy(section, live)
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
