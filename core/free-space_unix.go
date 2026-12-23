//go:build !windows

package core

import "golang.org/x/sys/unix"

// freeSpaceOS is the space (Bavail counts blocks of blockSize), in bytes, left for the current user on the file
// system that holds dir.
func freeSpaceOS(dir string) (uint64, error) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, err
	}
	return uint64(stat.Bavail) * blockSize(&stat), nil
}
