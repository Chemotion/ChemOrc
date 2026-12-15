//go:build windows

package core

import "os"

// ownedByCurrentUserOS: Windows has no POSIX owner to fix (and Docker Desktop
// presents bind-mounted files as the user's), so every existing file counts
// as the user's.
func ownedByCurrentUserOS(path string) (bool, error) {
	if _, err := os.Lstat(path); err != nil {
		return false, err
	}
	return true, nil
}
