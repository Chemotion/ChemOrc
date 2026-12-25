package core

import (
	"path/filepath"
	"runtime"
	"strings"
)

// FolderFileSystem is the type of the file system that holds path (or
// would hold it, for a folder still to be made): /proc's name for it on
// Linux ("nfs4", "fuse.sshfs", "cifs"), statfs's on macOS; "" when it can't
// be told. A seam: tests name one.
var FolderFileSystem = folderFileSystem

// NetworkFolderKind names the network file system that holds path, as
// NetworkFileSystems words it ("NFS", "sshfs", "SMB"); "" for a local one,
// or when it can't be told.
func NetworkFolderKind(path string) string {
	return NetworkFileSystems[FolderFileSystem(path)]
}

// mountFileSystem is the type of the mount, of the table mounts (lines of
// /proc/self/mounts: device, mount point, type, ...), that holds path: the
// one with the longest mount point path lies in, and of several on one point
// the last, which covers the others. "" when none does.
func mountFileSystem(mounts, path string) string {
	best, fsType := -1, ""
	for _, line := range strings.Split(mounts, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		point := unescapeMountField(fields[1])
		if !PathWithin(path, point) || len(point) < best {
			continue
		}
		best, fsType = len(point), fields[2]
	}
	return fsType
}

// PathWithin: path is dir or lies below it (both clean and absolute). On
// Windows upper and lower case are the same.
func PathWithin(path, dir string) bool {
	if runtime.GOOS == "windows" {
		path, dir = strings.ToLower(path), strings.ToLower(dir)
	}
	if path == dir || dir == "/" {
		return true
	}
	return strings.HasPrefix(path, strings.TrimSuffix(dir, string(filepath.Separator))+string(filepath.Separator))
}

// unescapeMountField undoes the octal escapes of the mount table (\040 for
// a space, \011, \012, \134).
func unescapeMountField(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if code, ok := octal3(s[i+1 : i+4]); ok {
				b.WriteByte(code)
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// octal3 reads three octal digits.
func octal3(s string) (byte, bool) {
	if len(s) != 3 {
		return 0, false
	}
	n := 0
	for _, c := range s {
		if c < '0' || c > '7' {
			return 0, false
		}
		n = n*8 + int(c-'0')
	}
	return byte(n), n < 256
}

// ResolvedPath is path, absolute, with its links resolved as far as it
// exists: the nearest existing parent resolved, and the rest joined to it.
// Two paths name one folder when their ResolvedPath is the same.
func ResolvedPath(path string) string {
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	parent := existingParent(abs)
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return abs
	}
	rest, err := filepath.Rel(parent, abs)
	if err != nil || rest == "." {
		return resolved
	}
	return filepath.Join(resolved, rest)
}
