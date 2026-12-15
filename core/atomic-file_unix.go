//go:build !windows

package core

import (
	"os"
	"syscall"
)

// keepOwner gives the file at path the owner and group of the one it is
// about to replace: `sudo chemOrc` must not leave the user with a
// configuration only root can read. Only root can do that, and only root
// needs to: anyone else's new file is their own.
func keepOwner(path string, old os.FileInfo) error {
	stat, ok := old.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 {
		return nil
	}
	return os.Chown(path, int(stat.Uid), int(stat.Gid))
}

// replaceFile moves the file at from over the one at to.
func replaceFile(from, to string) error {
	return os.Rename(from, to)
}
