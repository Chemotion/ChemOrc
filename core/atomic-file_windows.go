//go:build windows

package core

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// keepOwner: Windows gives a new file the rights of its folder.
func keepOwner(string, os.FileInfo) error { return nil }

// replaceFile moves the file at from over the one at to. Windows refuses
// that while another process has the old file open (an editor, a virus
// scanner, a backup program); a scanner lets go within moments, so it is
// tried again for ReplaceFileWait before it is given up with a message that
// says so.
func replaceFile(from, to string) (err error) {
	deadline := time.Now().Add(ReplaceFileWait)
	for {
		if err = os.Rename(from, to); err == nil {
			return nil
		}
		if !fileInUse(err) || time.Now().After(deadline) {
			break
		}
		time.Sleep(ReplaceFileRetry)
	}
	if fileInUse(err) {
		return ToError("%s is open in another program (an editor, a virus scanner or a backup program?), and Windows doesn't let it be replaced meanwhile; close it there and try again: %w", filepath.Base(to), err)
	}
	return err
}

// fileInUse reports whether err is Windows refusing a file another process
// holds open.
func fileInUse(err error) bool {
	const errorSharingViolation = syscall.Errno(32)
	return errors.Is(err, syscall.ERROR_ACCESS_DENIED) || errors.Is(err, errorSharingViolation)
}
