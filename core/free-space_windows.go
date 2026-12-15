//go:build windows

package core

import "golang.org/x/sys/windows"

// freeSpaceOS is the space, in bytes, left for the current user on the
// volume that holds dir.
func freeSpaceOS(dir string) (uint64, error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(path, &free, &total, &totalFree); err != nil {
		return 0, err
	}
	return free, nil
}
