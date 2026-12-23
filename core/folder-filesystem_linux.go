//go:build linux

package core

import "os"

// folderFileSystem reads the type from the mount table.
func folderFileSystem(path string) string {
	mounts, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return ""
	}
	return mountFileSystem(string(mounts), ResolvedPath(path))
}
