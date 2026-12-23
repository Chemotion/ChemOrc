//go:build !windows && !linux

package core

import "golang.org/x/sys/unix"

func blockSize(stat *unix.Statfs_t) uint64 { return uint64(stat.Bsize) }
