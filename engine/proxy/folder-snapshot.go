package proxy

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/Chemotion/chemOrc/core"
)

// snapshotMaxFileBytes is the size above which a file of the proxy's folder
// is left alone by a snapshot (certificates and settings are far smaller).
const snapshotMaxFileBytes = 4 << 20

type snapshotFile struct {
	content []byte
	mode    fs.FileMode
	kept    bool // its content was read
}

// folderSnapshot is the files of the proxy's folder, kept in memory so that a
// configuration that fails half-way can put them back; the log folder is not
// part of it.
type folderSnapshot struct {
	dir   string
	files map[string]snapshotFile
	dirs  map[string]bool
}

// snapshotProxyFolder reads the folder dir.
func snapshotProxyFolder(dir string) *folderSnapshot {
	s := &folderSnapshot{dir: dir, files: map[string]snapshotFile{}, dirs: map[string]bool{}}
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == core.ProxyLogFolder && filepath.Dir(p) == dir {
				return filepath.SkipDir
			}
			s.dirs[p] = true
			return nil
		}
		info, errInfo := d.Info()
		if errInfo != nil || !info.Mode().IsRegular() {
			return nil
		}
		entry := snapshotFile{mode: info.Mode().Perm()}
		if info.Size() <= snapshotMaxFileBytes {
			if b, errRead := os.ReadFile(p); errRead == nil {
				entry.content, entry.kept = b, true
			}
		}
		s.files[p] = entry
		return nil
	})
	return s
}

// restore puts the folder back as it was snapshot: files written since are
// removed, files changed or removed are written again.
func (s *folderSnapshot) restore() {
	var added []string
	_ = filepath.WalkDir(s.dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == core.ProxyLogFolder && filepath.Dir(p) == s.dir {
				return filepath.SkipDir
			}
			if !s.dirs[p] {
				added = append(added, p)
			}
			return nil
		}
		if _, was := s.files[p]; !was {
			if errRemove := os.Remove(p); errRemove != nil {
				core.LogWarn(errRemove, "Could not remove %s again", p)
			}
		}
		return nil
	})
	slices.SortFunc(added, func(a, b string) int { return len(b) - len(a) })
	for _, p := range added {
		_ = os.Remove(p)
	}
	for p, f := range s.files {
		if !f.kept {
			continue
		}
		if errMake := os.MkdirAll(filepath.Dir(p), 0o755); errMake != nil {
			core.LogWarn(errMake, "Could not make the folder of %s again", p)
			continue
		}
		if errWrite := core.WriteFileAtomic(p, f.content, f.mode); errWrite != nil {
			core.LogWarn(errWrite, "Could not put %s back", p)
		}
	}
}
