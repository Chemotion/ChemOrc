//go:build linux

package core

import "golang.org/x/sys/unix"

// blockSize is the unit Bavail counts in: the fundamental block size, which
// differs from the preferred transfer size (Bsize) on some file systems.
func blockSize(stat *unix.Statfs_t) uint64 {
	if stat.Frsize > 0 {
		return uint64(stat.Frsize)
	}
	return uint64(stat.Bsize)
}
