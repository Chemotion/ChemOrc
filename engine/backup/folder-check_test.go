package backup

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// tarGzEntries writes an archive with exactly these entries; a regular file
// holds its own name.
func tarGzEntries(t *testing.T, archive string, entries []tar.Header) {
	t.Helper()
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, h := range entries {
		h.Mode = 0o644
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(h.Name))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if h.Typeflag == tar.TypeReg {
			if _, err := tw.Write([]byte(h.Name)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
}

func file(name string) tar.Header { return tar.Header{Name: name, Typeflag: tar.TypeReg} }
func dir(name string) tar.Header  { return tar.Header{Name: name, Typeflag: tar.TypeDir} }
func symlink(name, target string) tar.Header {
	return tar.Header{Name: name, Typeflag: tar.TypeSymlink, Linkname: target}
}
func hardlink(name, target string) tar.Header {
	return tar.Header{Name: name, Typeflag: tar.TypeLink, Linkname: target}
}

// An archive that would reach outside the folder it is restored into is
// refused before any container runs, naming the entry.
func TestRestoreFolderIntoRefusesAnArchiveThatLeavesTheFolder(t *testing.T) {
	coretest.DuplicateTestSetup(t, "foldevil")
	orig := core.CallVirtualizer
	t.Cleanup(func() { core.CallVirtualizer = orig })
	core.CallVirtualizer = func(args []string) error {
		t.Errorf("a container ran: %v", args)
		return nil
	}
	for name, c := range map[string]struct {
		entries []tar.Header
		named   string
	}{
		"absolute name":              {[]tar.Header{file("/etc/passwd")}, "/etc/passwd"},
		"parent name":                {[]tar.Header{file("./shared/../../out")}, "./shared/../../out"},
		"absolute hard link":         {[]tar.Header{hardlink("./h", "/etc/passwd")}, "./h"},
		"parent hard link":           {[]tar.Header{hardlink("./shared/h", "../out")}, "./shared/h"},
		"through a link":             {[]tar.Header{symlink("./shared/out", "/etc"), file("./shared/out/passwd")}, "./shared/out/passwd"},
		"through an inward link":     {[]tar.Header{dir("./a/"), symlink("./b", "a"), file("./b/f")}, "./b/f"},
		"link after what is in it":   {[]tar.Header{file("./b/f"), symlink("./b", "/etc")}, "./b"},
		"over a link":                {[]tar.Header{symlink("./x", "/etc/passwd"), file("./x")}, "./x"},
		"hard link through a link":   {[]tar.Header{symlink("./out", "/etc"), hardlink("./h", "out/passwd")}, "./h"},
		"through a hard-linked link": {[]tar.Header{symlink("./out", "/etc"), hardlink("./h", "./out"), file("./h/passwd")}, "./h/passwd"},
		"device":                     {[]tar.Header{{Name: "./dev", Typeflag: tar.TypeChar}}, "./dev"},
		"block device":               {[]tar.Header{{Name: "./blk", Typeflag: tar.TypeBlock}}, "./blk"},
		"fifo":                       {[]tar.Header{{Name: "./pipe", Typeflag: tar.TypeFifo}}, "./pipe"},
	} {
		archive := filepath.Join(t.TempDir(), "foldevil-4.0.2-20261201-000000.folder.tar.gz")
		tarGzEntries(t, archive, c.entries)
		err := RestoreFolderInto("foldevil", archive)
		if err == nil || !strings.Contains(err.Error(), `"`+c.named+`"`) || !strings.Contains(err.Error(), "nothing was changed") {
			t.Errorf("%s: %v", name, err)
		}
	}

	// a damaged archive: cut short, so the checksum at its end is missing
	archive := filepath.Join(t.TempDir(), "foldevil-4.0.2-20261201-000000.folder.tar.gz")
	tarGzEntries(t, archive, []tar.Header{file("./a")})
	content, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, content[:len(content)-4], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := RestoreFolderInto("foldevil", archive); err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Errorf("a cut archive: %v", err)
	}
}

// What tar writes of a real folder passes: links that point out of it (an
// admin's own), links within it, and hard links.
func TestCheckFolderArchiveAcceptsWhatAFolderHolds(t *testing.T) {
	archive := filepath.Join(t.TempDir(), "x-4.0.2-20261201-000000.folder.tar.gz")
	tarGzEntries(t, archive, []tar.Header{
		dir("./"), dir("./shared/"), dir("./shared/pullin/"),
		file("./shared/pullin/a"),
		file("./..a"),
		symlink("./shared/pullin/outside", "/etc/ssl/certs"),
		symlink("./shared/pullin/up", "../../../elsewhere"),
		symlink("./shared/pullin/same", "a"),
		hardlink("./shared/pullin/b", "./shared/pullin/a"),
		hardlink("./shared/pullin/up2", "./shared/pullin/up"),
		file("./shared/pullin/outside-not-under-it"),
	})
	if err := CheckFolderArchive("x", archive); err != nil {
		t.Error(err)
	}
}
