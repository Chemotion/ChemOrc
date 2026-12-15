package parcel

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestResolveFormat(t *testing.T) {
	for _, c := range []struct{ format, out, want string }{
		{"", "a.parcel.tar.gz", "tar.gz"}, {"", "a.parcel", "tar.gz"}, {"", "a.parcel.tar", "tar"}, {"", "A.TAR", "tar"},
		{"tar", "a.parcel.tar.gz", "tar"}, {"tar.gz", "a.tar", "tar.gz"},
	} {
		if got, err := resolveFormat(c.format, c.out); err != nil || got != c.want {
			t.Errorf("%q for %s: %q, %v", c.format, c.out, got, err)
		}
	}
	if _, err := resolveFormat("zip", "a"); err == nil || !strings.Contains(err.Error(), "tar.gz or tar") {
		t.Errorf("zip: %v", err)
	}
}

// A parcel is compressed or plain as its name or the format says, and read
// by its content: renamed, it is the same parcel.
func TestParcelOfEitherFormatIsRead(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	for _, c := range []struct {
		name, format string
		packed       bool
	}{{"a.parcel.tar.gz", "", true}, {"b.parcel.tar", "", false}, {"c.parcel.tar.gz", "tar", false}} {
		out := filepath.Join(t.TempDir(), c.name)
		if err := ExportImageParcel("c:spectra-4.1.0", out, "", c.format); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(out)
		if err != nil {
			t.Fatal(err)
		}
		if got := content[0] == gzipMagic[0] && content[1] == gzipMagic[1]; got != c.packed {
			t.Errorf("%s %s compressed: %v", c.name, c.format, got)
		}
		renamed := filepath.Join(t.TempDir(), "x")
		if err := os.Rename(out, renamed); err != nil {
			t.Fatal(err)
		}
		manifest, images, err := VerifyParcel(renamed, "")
		if err != nil || !slices.Contains(manifest.Images, "c:spectra-4.1.0") {
			t.Fatalf("%s: %v %v", c.name, manifest, err)
		}
		os.Remove(images)
	}
}

// Damage and a cut-off transfer are found without the checksum file too,
// and nothing that was extracted stays.
func TestDamagedCompressedParcel(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	out := filepath.Join(t.TempDir(), "a.parcel.tar.gz")
	if err := ExportImageParcel("c:spectra-4.1.0", out, "", ""); err != nil {
		t.Fatal(err)
	}
	whole, _ := os.ReadFile(out)
	flipped := slices.Clone(whole)
	flipped[len(flipped)-6] ^= 0xff // in the stream's own checksum
	for name, content := range map[string][]byte{"cut": whole[:len(whole)-20], "flipped": flipped, "empty": nil, "other": []byte("not a parcel")} {
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, content, 0600); err != nil {
			t.Fatal(err)
		}
		_, _, err := VerifyParcel(p, "")
		if err == nil {
			t.Errorf("%s: no error", name)
		} else if name != "empty" && !strings.Contains(err.Error(), "copy it again") {
			t.Errorf("%s: the error does not say what to do: %v", name, err)
		} else {
			t.Logf("%s: %v", name, err)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(core.WorkDir.String(), "*.parcel-images.tar")); len(left) > 0 {
		t.Errorf("left over: %v", left)
	}
}

// A parcel is larger than the memory of the machine may be: writing and
// reading one takes small buffers only.
func TestParcelIsNeverHeldInMemory(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	const size = 80 << 20
	images := filepath.Join(t.TempDir(), "images.tar")
	f, err := os.Create(images)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.CopyN(f, &pattern{}, size); err != nil {
		t.Fatal(err)
	}
	f.Close()
	sum, err := Sha256File(images)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(ParcelManifest{ChemOrcVersion: core.VersionCLI, Platform: core.PlatformLinuxAmd64, Images: []string{"a:1"}, SHA256: sum})

	for _, format := range core.ParcelFormats {
		out := filepath.Join(t.TempDir(), "big")
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := WriteParcelArchive(out, format, manifest, images); err != nil {
			t.Fatal(err)
		}
		_, extracted, err := VerifyParcel(out, "")
		if err != nil {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if used := after.TotalAlloc - before.TotalAlloc; used > 8<<20 {
			t.Errorf("%s: %d MB allocated for %d MB", format, used>>20, size>>20)
		}
		if info, err := os.Stat(extracted); err != nil || info.Size() != size {
			t.Errorf("%s: %v %v", format, info, err)
		}
		os.Remove(extracted)
	}
}

// pattern is an endless stream that compresses somewhat.
type pattern struct{ n uint32 }

func (p *pattern) Read(b []byte) (int, error) {
	for i := range b {
		if i%4 == 0 {
			p.n = p.n*1664525 + 1013904223
		}
		b[i] = byte(p.n>>24) & 0x3f
	}
	return len(b), nil
}

// Only the platform of the parcel is saved, where Docker can be told so.
func TestParcelSavesItsPlatformOnly(t *testing.T) {
	for versions, want := range map[string]bool{"1.55 1.55": true, "1.48 1.55": true, "1.47 1.55": false, "1.55 1.41": false, "": false} {
		coretest.CoreTestFixture(t)
		parcelTestStubDocker(t)
		stub := core.ExecCommand
		var save []string
		core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
			if args[0] == "version" && strings.Contains(args[len(args)-1], "APIVersion") {
				return []byte(versions + "\n"), nil
			}
			if args[0] == "save" {
				save = args
			}
			return stub(stdin, name, args...)
		}
		if err := ExportImageParcel("c:spectra-4.1.0", filepath.Join(t.TempDir(), "p"), core.PlatformLinuxAmd64, ""); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(strings.Join(save, " "), "--platform "+core.PlatformLinuxAmd64+" c:spectra"); got != want {
			t.Errorf("API %q: %v", versions, save)
		}
	}
}

// The air-gapped side can ask for a format; the one given at the export goes
// before it.
func TestRequestNamesTheFormat(t *testing.T) {
	requestFixture(t)
	path := filepath.Join(t.TempDir(), "r.yml")
	if _, err := WriteParcelRequest("air", "", "tar", path); err != nil {
		t.Fatal(err)
	}
	req, err := ReadParcelRequest(path)
	if err != nil || req.Format != "tar" {
		t.Fatalf("%+v %v", req, err)
	}
	if name := ParcelFileName("air", "4.1.0", core.PlatformLinuxAmd64, req.Format, nameAt); !strings.HasSuffix(name, ".parcel.tar") {
		t.Error(name)
	}
	for format, packed := range map[string]bool{"": false, "tar.gz": true} {
		out := filepath.Join(t.TempDir(), "x.parcel")
		if err := ExportRequestParcel(path, out, format); err != nil {
			t.Fatal(err)
		}
		content, _ := os.ReadFile(out)
		if got := content[0] == gzipMagic[0]; got != packed {
			t.Errorf("format %q: compressed %v", format, got)
		}
	}
	if _, err := WriteParcelRequest("air", "", "zip", path+"2"); err == nil {
		t.Error("a request for a zip was written")
	}
}

// A request that names a folder-leaving instance or version is not read.
func TestReadParcelRequestRefusesPathNames(t *testing.T) {
	requestFixture(t)
	path := filepath.Join(t.TempDir(), "r.yml")
	if _, err := WriteParcelRequest("air", "", "", path); err != nil {
		t.Fatal(err)
	}
	good, _ := os.ReadFile(path)
	for _, from := range []string{"instance: air", "target_eln_version: " + core.LatestForThisCLIRelease} {
		bad := strings.Replace(string(good), from, strings.SplitN(from, ":", 2)[0]+": ../../x", 1)
		if bad == string(good) {
			t.Fatalf("%q not in the request", from)
		}
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadParcelRequest(path); err == nil {
			t.Errorf("accepted %q", strings.SplitN(from, ":", 2)[0])
		}
	}
}
