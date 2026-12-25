package core

import (
	"os"
	"path/filepath"
	"strings"
)

// RefuseLinks is an error when rel, or a folder on its way below root, is a
// link: a container that may write to such a folder could lead chemOrc to
// any file of this user. What is not there yet is no link.
func RefuseLinks(root, rel string) error {
	path := root
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(rel)), "/") {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return ToError("%s is a link; it is not followed", path)
		}
	}
	return nil
}
