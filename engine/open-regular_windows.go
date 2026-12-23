//go:build windows

package engine

import (
	"errors"
	"os"
)

var errNotRegular = errors.New("not a regular file")

// openRegularNoFollow opens path for reading and refuses anything that is
// not a regular file, a link included (Lstat does not follow it).
func openRegularNoFollow(path string) (*os.File, os.FileInfo, error) {
	if info, err := os.Lstat(path); err != nil {
		return nil, nil, err
	} else if !info.Mode().IsRegular() {
		return nil, nil, errNotRegular
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, nil, err
	}
	if !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, errNotRegular
	}
	return f, info, nil
}
