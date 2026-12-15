package core

import (
	"os"
	"path/filepath"
)

// PartialSuffix ends the name of a file that is being written, until it is
// whole and takes the place of the old one (WriteFileAtomic).
const PartialSuffix = ".partial"

// WriteFileAtomic writes content to path so that the file is, at every
// moment, either the old one or the new one, whole: with a full disk, a
// power cut or a kill in the middle the old one stays, and a reader never
// sees half of it. The content goes to a file beside it, down to the disk,
// and then takes the old one's place. A link at path stays a link. Two
// writers of one path need a lock between them.
func WriteFileAtomic(path string, content []byte, mode os.FileMode) (err error) {
	if target, errLink := filepath.EvalSymlinks(path); errLink == nil {
		path = target
	}
	partial := path + PartialSuffix
	_ = os.Remove(partial) // of a writer that was killed
	f, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(partial)
		}
	}()
	_, err = f.Write(content)
	if err == nil {
		err = f.Sync()
	}
	if errClose := f.Close(); err == nil {
		err = errClose
	}
	if err != nil {
		return err
	}
	if err = os.Chmod(partial, mode); err != nil { // whatever the umask took
		return err
	}
	if old, errStat := os.Stat(path); errStat == nil {
		if err = keepOwner(partial, old); err != nil {
			return err
		}
	}
	if err = replaceFile(partial, path); err != nil {
		return err
	}
	hideDotFile(path) // the new file took the old one's place, not its attributes
	return nil
}
