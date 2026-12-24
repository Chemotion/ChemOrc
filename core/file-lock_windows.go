//go:build windows

package core

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

// LockFileBlocking takes an exclusive lock on file, waiting until it is free.
func LockFileBlocking(file *os.File) error {
	var overlapped windows.Overlapped
	// LOCKFILE_EXCLUSIVE_LOCK = 2
	return windows.LockFileEx(windows.Handle(file.Fd()), 2, 0, 1, 0, &overlapped)
}

// LockFileNonBlock takes an exclusive lock on file, or fails at once if it is
// held by another process.
func LockFileNonBlock(file *os.File) error {
	var overlapped windows.Overlapped
	// LOCKFILE_EXCLUSIVE_LOCK = 2, LOCKFILE_FAIL_IMMEDIATELY = 1
	return windows.LockFileEx(windows.Handle(file.Fd()), 2|1, 0, 1, 0, &overlapped)
}

// UnlockFile releases a lock taken with LockFileBlocking or LockFileNonBlock.
func UnlockFile(file *os.File) error {
	var overlapped windows.Overlapped
	return windows.UnlockFileEx(windows.Handle(file.Fd()), 0, 1, 0, &overlapped)
}

// isLockHeld reports whether LockFileNonBlock failed because another holder
// has the lock, not because the file can't be locked at all.
func isLockHeld(err error) bool { return errors.Is(err, windows.ERROR_LOCK_VIOLATION) }
