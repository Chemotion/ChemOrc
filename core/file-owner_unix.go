//go:build !windows

package core

import (
	"os"
	"syscall"
)

// ownedByCurrentUserOS reports whether the file at path belongs to the user
// running chemOrc (the file itself, not a symlink's target).
func ownedByCurrentUserOS(path string) (bool, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return true, nil
	}
	return int(stat.Uid) == os.Getuid(), nil
}
