package core

import (
	"os"
	"runtime"
)

// RetireProgram sets the program file at path aside as path+RetiredProgramSuffix
// (replacing an earlier one) and takes the execute permission off it, so it
// can't be started by mistake. On Windows the rename is enough: a file is
// started by its name there. It returns the new path.
func RetireProgram(path string) (string, error) {
	retired := path + RetiredProgramSuffix
	if err := os.Rename(path, retired); err != nil {
		return "", err
	}
	return retired, RemoveExecutePermission(retired)
}

// RemoveExecutePermission takes the execute bits off the file at path; it
// does nothing on Windows, and none for a link (chmod would change what it
// points to).
func RemoveExecutePermission(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	return os.Chmod(path, info.Mode().Perm()&^0o111)
}
