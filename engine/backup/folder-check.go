package backup

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// The folder part of a snapshot may come from another computer or a remote
// place, so it is read before it is extracted: nothing in it may be written
// outside the folder it goes into. Links that point out of the folder are
// part of a real one (an admin's own) and pass; an entry that extraction
// would write through a link does not.

// CheckFolderArchive reads the folder archive of a snapshot (encrypted or
// not) to its end and refuses one that is damaged or that holds an absolute
// name, a name with "..", a hard link to such a name, an entry written
// through a link of the archive, or a device or fifo.
func CheckFolderArchive(givenName, archivePath string) error {
	checked, err := scanFolderArchive(archivePath)
	decided := func(choice string) {
		core.LogDecision(givenName, "folder-archive").Str("choice", choice).Str("file", filepath.Base(archivePath)).
			Int("entries", checked.entries).Int("links", len(checked.links)).Msg("Checked the folder archive before extracting it")
	}
	var refused *refusedEntryError
	switch {
	case errors.As(err, &refused):
		decided("refused")
		return core.ToError("the folder archive %s was refused and nothing was changed: %w", filepath.Base(archivePath), err)
	case err != nil:
		decided("damaged")
		return core.ToError("the folder archive %s is damaged, nothing was changed: %w", filepath.Base(archivePath), err)
	}
	decided("accepted")
	return nil
}

// refusedEntryError names the entry of an archive that is not extracted.
type refusedEntryError struct{ name, why string }

func (e *refusedEntryError) Error() string { return core.ToSprintf("its entry %q %s", e.name, e.why) }

// folderScan is what scanFolderArchive has read so far, by cleaned name.
type folderScan struct {
	entries int
	// links are the symbolic links, and the hard links to one
	links map[string]bool
	// parents are the folders that hold an entry
	parents map[string]bool
}

func scanFolderArchive(archivePath string) (folderScan, error) {
	scan := folderScan{links: map[string]bool{}, parents: map[string]bool{}}
	f, err := openSetFile(archivePath)
	if err != nil {
		return scan, err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return scan, err
	}
	defer gz.Close()
	for tr := tar.NewReader(gz); ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		// an unsafe name is reported below, with the entry's own words
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return scan, err
		}
		scan.entries++
		if err := scan.add(h); err != nil {
			return scan, err
		}
	}
	if scan.entries == 0 {
		return scan, errors.New("it holds no files")
	}
	// to the gzip trailer, whose checksum covers the whole stream
	_, err = io.Copy(io.Discard, gz)
	return scan, err
}

// add takes one entry into the scan, or refuses it.
func (s *folderScan) add(h *tar.Header) error {
	refuse := func(why string, args ...any) error {
		return &refusedEntryError{name: h.Name, why: core.ToSprintf(why, args...)}
	}
	if leavesFolder(h.Name) {
		return refuse("is not a name inside the folder")
	}
	name := path.Clean(h.Name)
	if link := s.linkOnTheWay(name); link != "" {
		return refuse("would be written through the link %q", link)
	}
	if s.links[name] {
		return refuse("would be written through the link of the same name")
	}
	isLink := false
	switch h.Typeflag {
	case tar.TypeReg, tar.TypeDir, tar.TypeGNUSparse, tar.TypeXGlobalHeader:
	case tar.TypeSymlink:
		isLink = true
	case tar.TypeLink:
		// a hard link's target is named from the top of the archive
		if leavesFolder(h.Linkname) {
			return refuse("is a hard link to %q, outside the folder", h.Linkname)
		}
		target := path.Clean(h.Linkname)
		if link := s.linkOnTheWay(target); link != "" {
			return refuse("is a hard link through the link %q", link)
		}
		isLink = s.links[target]
	default:
		return refuse("is a device, a fifo or of an unknown kind")
	}
	if isLink {
		if s.parents[name] {
			return refuse("is a link where the archive also holds files")
		}
		s.links[name] = true
	}
	for dir := path.Dir(name); dir != "." && !s.parents[dir]; dir = path.Dir(dir) {
		s.parents[dir] = true
	}
	return nil
}

// linkOnTheWay is the first folder of name that the archive makes a link, or
// "".
func (s *folderScan) linkOnTheWay(name string) string {
	parts := strings.Split(name, "/")
	for i := 1; i < len(parts); i++ {
		if prefix := strings.Join(parts[:i], "/"); s.links[prefix] {
			return prefix
		}
	}
	return ""
}

// leavesFolder reports whether a name of an archive is absolute, empty or
// steps up.
func leavesFolder(name string) bool {
	return name == "" || path.IsAbs(name) || slices.Contains(strings.Split(name, "/"), "..")
}
