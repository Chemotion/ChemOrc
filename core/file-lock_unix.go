//go:build !windows

package core

import (
	"errors"
	"os"
	"syscall"
)

// flock calls syscall.Flock again when a signal interrupts it.
func flock(file *os.File, how int) error {
	for {
		err := syscall.Flock(int(file.Fd()), how)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// LockFileBlocking takes an exclusive lock on file, waiting until it is free.
func LockFileBlocking(file *os.File) error {
	return flock(file, syscall.LOCK_EX)
}

// LockFileNonBlock takes an exclusive lock on file, or fails at once if it is
// held by another process.
func LockFileNonBlock(file *os.File) error {
	return flock(file, syscall.LOCK_EX|syscall.LOCK_NB)
}

// UnlockFile releases a lock taken with LockFileBlocking or LockFileNonBlock.
func UnlockFile(file *os.File) error {
	return flock(file, syscall.LOCK_UN)
}

// isLockHeld reports whether LockFileNonBlock failed because another holder
// has the lock, not because the file can't be locked at all.
func isLockHeld(err error) bool { return errors.Is(err, syscall.EWOULDBLOCK) }
