package core

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrNoLock: a lock file can't be opened or locked at all, for example in a
// folder without write permission or on a network share without file locks.
// Nothing is said about another process.
var ErrNoLock = errors.New("chemOrc can't lock its files in this folder; it needs a folder on a local disk that it may write to")

// lockNonBlock is LockFileNonBlock; a variable for tests.
var lockNonBlock = LockFileNonBlock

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
// If it succeeds, it returns the LockFile. If it is already locked, it returns
// an error; one that wraps ErrNoLock when the file can't be locked at all.
func AcquireGUILock() (*LockFile, error) {
	lockFilePath := JoinPath(filepath.Dir(Conf.ConfigFileUsed()), ConfigLockFilename)
	file, err := OpenLockFile(lockFilePath, os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return nil, ToError("%w (%w)", ErrNoLock, err)
	}
	if errLock := lockNonBlock(file); errLock != nil {
		_ = file.Close()
		if !isLockHeld(errLock) {
			return nil, ToError("%w (%s: %w)", ErrNoLock, lockFilePath, errLock)
		}
		return nil, ToError("GUI server is already running (failed to acquire lock: %w)", errLock)
	}
	return &LockFile{file: file}, nil
}
