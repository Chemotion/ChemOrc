package core

import (
	"io"
	"os"
)

// ReadGivenFile reads a file the user named (a credentials or key file): a
// regular file of at most GivenFileMaxBytes. A pipe or a device would block
// the read while the operation holds the gate, and a huge file would fill
// the memory. A missing file gives the error of os.Open (os.IsNotExist).
func ReadGivenFile(path string) ([]byte, error) {
	if info, err := os.Stat(path); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, ToError("%s is not a regular file", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// the file may have been swapped between the two looks
	if info, err := f.Stat(); err != nil {
		return nil, err
	} else if !info.Mode().IsRegular() {
		return nil, ToError("%s is not a regular file", path)
	}
	content, err := io.ReadAll(io.LimitReader(f, GivenFileMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > GivenFileMaxBytes {
		return nil, ToError("%s is larger than %d KiB, too large to be what is asked for", path, GivenFileMaxBytes>>10)
	}
	return content, nil
}
