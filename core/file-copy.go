package core

import (
	"github.com/spf13/viper"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// CopyFileMode copies src to a new file dest (which must not exist) with the
// given mode, streaming (archives can be many gigabytes) and syncing it to
// disk before it reports success.
func CopyFileMode(src, dest string, mode os.FileMode) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(dest) // half a copy must not pass for one
		}
	}()
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// O_CREATE applies the umask; the mode must be exact.
	return os.Chmod(dest, mode)
}

// PrivateFileMode is the mode for files that can hold secrets: chem_orc.yml
// (the GUI session token in gui_state, restic passwords), its debug copy and
// local mirrors of it.
const PrivateFileMode os.FileMode = 0600

// PrivateFolderMode is the mode for folders that hold such files.
const PrivateFolderMode os.FileMode = 0700

// RestrictToOwner sets path to PrivateFileMode. os.WriteFile and Viper only
// apply a mode when they create a file, so an existing world-readable
// chem_orc.yml would otherwise stay that way. A missing file is not an error.
func RestrictToOwner(path string) error {
	if err := os.Chmod(path, PrivateFileMode); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// ExistingFile checks if file exists, and is a file
func ExistingFile(filePath string) (exists bool) {
	exists, _ = FileExists(filePath)
	return
}

// CopyFile copies a file from source to destination. Under dry-run it only
// logs the copy: nothing is written.
func CopyFile(source, destination string) (err error) {
	if DryRun() {
		LogInfo("[DRY-RUN] Would copy %s to %s", source, destination)
		return nil
	}
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	// Stream into a sibling file and rename it over the destination, so a
	// failed copy never leaves half a file there.
	tmp, err := os.CreateTemp(filepath.Dir(destination), ".copy-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err = io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	if err = os.Chmod(tmp.Name(), info.Mode().Perm()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), destination)
}

// ReadYAML parses a YAML file
func ReadYAML(filepath string) (yamlFile viper.Viper, err error) {
	yamlFile = *viper.New()
	yamlFile.SetConfigFile(filepath)
	err = yamlFile.ReadInConfig()
	return
}

// ExistingDir reports whether path is a folder (following links).
func ExistingDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// IsRemovedFolder reports whether a folder name under instances/ is the
// kept backups of a removed instance (<internal>.removed-<date>), not an
// instance.
func IsRemovedFolder(name string) bool {
	return strings.Contains(filepath.Base(name), RemovedFolderInfix)
}
