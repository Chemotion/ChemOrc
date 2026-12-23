//go:build darwin

package core

import "golang.org/x/sys/unix"

// folderFileSystem asks statfs for the type.
func folderFileSystem(path string) string {
	var stat unix.Statfs_t
	if err := unix.Statfs(existingParent(ResolvedPath(path)), &stat); err != nil {
		return ""
	}
	return unix.ByteSliceToString(stat.Fstypename[:])
}
