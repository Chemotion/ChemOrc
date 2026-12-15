package core

import (
	"os"

	"github.com/chigopher/pathlib"
)

// LockFile represents a held file lock
type LockFile struct {
	file *os.File
}

// Unlock releases the file lock
func (l *LockFile) Unlock() {
	if l.file != nil {
		_ = UnlockFile(l.file)
		_ = l.file.Close()
		l.file = nil
	}
}

// AcquireGUILock attempts to lock the GUI lock file non-blockingly.
// If it succeeds, it returns the LockFile. If it is already locked, it returns an error.
func AcquireGUILock() (*LockFile, error) {
	lockFilePath := pathlib.NewPath(Conf.ConfigFileUsed()).Parent().Join(ConfigLockFilename).String()
	file, err := OpenLockFile(lockFilePath, os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return nil, ToError("failed to open GUI lock file: %w", err)
	}
	if errLock := LockFileNonBlock(file); errLock != nil {
		_ = file.Close()
		return nil, ToError("GUI server is already running (failed to acquire lock: %w)", errLock)
	}
	return &LockFile{file: file}, nil
}
