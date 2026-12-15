package core

import (
	"os"
	"path/filepath"
	"strings"
)

// SidecarLockPath is the lock file that belongs to path: a hidden file next
// to it (dir/.name.lock).
func SidecarLockPath(path string) string {
	return filepath.Join(filepath.Dir(path), LockFilePrefix+filepath.Base(path)+LockFileSuffix)
}

// hideDotFile gives a file whose name starts with a dot the hidden attribute
// on Windows, as the dot hides it elsewhere; a failure is only logged.
func hideDotFile(path string) {
	if !strings.HasPrefix(filepath.Base(path), ".") {
		return
	}
	if err := hideFile(path); err != nil {
		LogDebugErr(err, "Could not mark %s hidden", path)
	}
}

// OpenLockFile opens (creating it if needed, mode 0600) a lock file and, on
// Windows, gives it the hidden attribute.
func OpenLockFile(path string, flag int) (*os.File, error) {
	f, err := os.OpenFile(path, flag|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if errHide := hideFile(path); errHide != nil {
		LogDebugErr(errHide, "Could not mark the lock file %s hidden", path)
	}
	return f, nil
}
