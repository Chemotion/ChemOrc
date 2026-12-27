package core

import (
	"os"
)

// WriteNewFile creates the file at path with content and mode, and only when
// nothing is there: a file or a link put in place after the caller looked is
// neither replaced nor followed. When it fails, the file is gone again.
func WriteNewFile(path string, content []byte, mode os.FileMode) (err error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	defer func() {
		if errClose := f.Close(); err == nil {
			err = errClose
		}
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if mode == PrivateFileMode { // whatever the umask took
		if err = f.Chmod(mode); err != nil {
			return err
		}
	}
	_, err = f.Write(content)
	return err
}
