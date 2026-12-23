package core

import (
	"errors"
	"os"
	"path/filepath"
)

// RenamePath is os.Rename, a seam: tests make it fail as a rename onto
// another disk does (coretest.OnAnotherDisk).
var RenamePath = os.Rename

// MovePath moves the file, folder or link src to dest, which must not exist.
// A rename where it can be one; onto another disk (a backup folder that is a
// mount point or a link to one) a copy — synced, in a hidden folder of its
// own beside dest, renamed into place — after which src is removed. A failed
// copy leaves src as it was and nothing at dest.
func MovePath(src, dest string) error {
	if _, err := os.Lstat(dest); err == nil {
		return ToError("%s already exists", dest)
	}
	err := RenamePath(src, dest)
	if err == nil || !crossDevice(err) {
		return err
	}
	scratch, err := os.MkdirTemp(filepath.Dir(dest), MovingPathPrefix+filepath.Base(dest)+"-")
	if err != nil {
		return ToError("could not copy %s to %s: %w", src, dest, err)
	}
	defer removeCopy(scratch)
	tmp := filepath.Join(scratch, filepath.Base(dest))
	if err := copyPath(src, tmp); err != nil {
		return ToError("could not copy %s to %s: %w", src, dest, err)
	}
	if err := os.Rename(tmp, dest); err != nil {
		return err
	}
	if err := os.RemoveAll(src); err != nil {
		// a mount point itself stays; what was in it is gone
		if entries, errRead := os.ReadDir(src); errRead != nil || len(entries) > 0 {
			LogWarn(err, "Copied %s to %s, but could not remove all of the original; it is safe to delete.", src, dest)
		}
	}
	LogInfo("Moved %s to %s, on another disk, by a copy.", src, dest)
	return nil
}

// removeCopy removes what is left of a copy in scratch: its folders are
// made the owner's to change first, since a copied one may be read-only
// (0500), as a container left it.
func removeCopy(scratch string) {
	_ = filepath.WalkDir(scratch, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			_ = os.Chmod(path, 0700)
		}
		return nil
	})
	if err := os.RemoveAll(scratch); err != nil {
		LogWarn(err, "Could not remove %s, what is left of a copy; it is safe to delete", scratch)
	}
}

// copyPath copies src (file, folder with its tree, or link) to the new path
// dest, keeping modes; files are synced to disk.
func copyPath(src, dest string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	switch mode := info.Mode(); {
	case mode&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return err
		}
		return os.Symlink(target, dest)
	case mode.IsDir():
		if err := os.Mkdir(dest, 0700); err != nil {
			return err
		}
		entries, err := os.ReadDir(src)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyPath(filepath.Join(src, e.Name()), filepath.Join(dest, e.Name())); err != nil {
				return err
			}
		}
		return os.Chmod(dest, mode.Perm())
	case mode.IsRegular():
		return CopyFileMode(src, dest, mode.Perm())
	}
	return errors.New(src + " is neither a file, a folder nor a link")
}
