package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// JoinPath joins base and parts with the platform separator (a part may be
// written with slashes) and does no cleaning, so "." joined with "a" is
// "./a". A base that ends in a separator (a root) gets no second one, and an
// empty base is no root: the parts are joined relative.
func JoinPath(base string, parts ...string) string {
	sep := string(os.PathSeparator)
	out := filepath.FromSlash(base)
	for _, part := range parts {
		part = filepath.FromSlash(part)
		switch {
		case out == "":
			out = part
		case strings.HasSuffix(out, sep):
			out += part
		default:
			out += sep + part
		}
	}
	return out
}

// WorkPath is the path of parts under the work folder.
func WorkPath(parts ...string) string {
	return JoinPath(WorkDir, parts...)
}

// PathExists reports whether p exists, following symlinks: a broken symlink
// does not exist. An error other than "not found" is returned as is.
func PathExists(p string) (bool, error) {
	_, err := os.Stat(p)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// FileExists reports whether p is an existing regular file; a path that is
// not there is no error. Any other error is returned as is.
func FileExists(p string) (bool, error) {
	fi, err := os.Stat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return fi.Mode().IsRegular(), nil
}

// MkdirAllDefault creates p and its parents with DefaultDirMode.
func MkdirAllDefault(p string) error { return os.MkdirAll(p, DefaultDirMode) }

// WriteFileDefault writes data to p with DefaultFileMode, truncating it.
func WriteFileDefault(p string, data []byte) error {
	return os.WriteFile(p, data, DefaultFileMode)
}
