package parcel

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// packToFile packs a prepared parcel to a writer and keeps the bytes as a
// file, to hand it to VerifyParcel.
func packToFile(t *testing.T, p *Prepared) string {
	t.Helper()
	var buf bytes.Buffer
	if err := p.Pack(&buf); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), p.Name)
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func verifyRemoving(path string) error {
	_, images, err := VerifyParcel(path, "")
	if err == nil {
		_ = os.Remove(images)
	}
	return err
}

func workFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(core.WorkDir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".tar") {
			names = append(names, e.Name())
		}
	}
	return names
}

// A parcel packed to a writer has no checksum file beside it: the images
// are checked against its own manifest, and a truncated or altered one is
// refused. Close removes the one temporary file.
func TestPreparedParcelPacksToAWriter(t *testing.T) {
	for _, format := range core.ParcelFormats {
		t.Run(format, func(t *testing.T) {
			coretest.CoreTestFixture(t)
			parcelTestStubDocker(t)
			dropped := false
			p, err := PrepareImageParcel("ptrxyz/chemotion:eln-2.0", "", format, func() { dropped = true })
			if err != nil {
				t.Fatal(err)
			}
			if !dropped {
				t.Error("the step before the save was not called")
			}
			if !strings.HasPrefix(p.Name, "chemotion-eln-2.0-linux-amd64-") || !strings.HasSuffix(p.Name, ".parcel."+format) {
				t.Errorf("name = %q", p.Name)
			}
			if got := workFiles(t); len(got) != 1 || !strings.HasPrefix(got[0], core.ParcelDownloadPrefix) {
				t.Errorf("temporary files: %v", got)
			}
			path := packToFile(t, p)
			if err := verifyRemoving(path); err != nil {
				t.Fatalf("a packed parcel is refused: %v", err)
			}

			whole, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			altered := bytes.Clone(whole)
			at := bytes.Index(altered, []byte("fake docker save"))
			if format == core.ParcelFormatGzip {
				at = len(altered) / 2
			}
			altered[at] ^= 0xff
			for what, content := range map[string][]byte{"truncated": whole[:len(whole)/2], "altered": altered} {
				bad := filepath.Join(t.TempDir(), "bad")
				if err := os.WriteFile(bad, content, 0o600); err != nil {
					t.Fatal(err)
				}
				if verifyRemoving(bad) == nil {
					t.Errorf("a %s parcel passed", what)
				}
			}

			p.Close()
			if got := workFiles(t); len(got) != 0 {
				t.Errorf("left behind: %v", got)
			}
		})
	}
}

// The name of a parcel of a compose spec and of a request.
func TestPreparedParcelNames(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	compose := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(compose, []byte(parcelTestComposeBody), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := PrepareParcel(compose, "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if !strings.HasPrefix(p.Name, "eln-4.0.0-linux-amd64-") {
		t.Errorf("name = %q", p.Name)
	}

	req := ParcelRequest{ChemOrcVersion: core.VersionCLI, Instance: "air", TargetElnVersion: core.LatestForThisCLIRelease,
		Platform: core.PlatformLinuxAmd64, Format: core.ParcelFormatTar, Services: map[string]string{"eln": "c:eln-" + core.LatestForThisCLIRelease}}
	fromRequest, err := PrepareRequestParcel(req, "a test", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fromRequest.Close()
	if !strings.HasPrefix(fromRequest.Name, "air-"+core.LatestForThisCLIRelease+"-linux-amd64-") || !strings.HasSuffix(fromRequest.Name, ".parcel.tar") {
		t.Errorf("name = %q", fromRequest.Name)
	}
}

// The room for the images is looked at before they are saved.
func TestSavingChecksFreeSpace(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	saved := false
	inner := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "image" && args[1] == "inspect" && strings.Contains(strings.Join(args, " "), "{{.Size}}") {
			return []byte(strconv.FormatInt(1<<60, 10) + "\n"), nil
		}
		saved = saved || (len(args) > 0 && args[0] == "save")
		return inner(stdin, name, args...)
	}
	_, err := PrepareImageParcel("c:spectra", "", "", nil)
	if err == nil || !strings.Contains(err.Error(), "not enough free space") {
		t.Fatalf("err = %v", err)
	}
	if saved || len(workFiles(t)) != 0 {
		t.Error("images were saved without room for them")
	}
}

// A dry run prepares nothing.
func TestPrepareDryRun(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })
	p, err := PrepareImageParcel("c:spectra", "", "", func() { t.Error("a dry run got to the save") })
	if err != nil || p != nil {
		t.Fatalf("p, err = %v, %v", p, err)
	}
	if got := workFiles(t); len(got) != 0 {
		t.Errorf("left behind: %v", got)
	}
}

// Only chemOrc's own temporary parcel files are swept away.
func TestRemoveLeftoverDownloads(t *testing.T) {
	coretest.CoreTestFixture(t)
	mine := core.WorkPath(core.ParcelDownloadPrefix + "1234" + core.ParcelDownloadSuffix)
	others := []string{core.WorkPath("1234.parcel-images.tar"), core.WorkPath(core.ParcelDownloadPrefix + "notes.txt"), core.WorkPath("x.parcel.tar")}
	for _, p := range append(others, mine) {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	RemoveLeftoverDownloads()
	if _, err := os.Stat(mine); err == nil {
		t.Error("the leftover was kept")
	}
	for _, p := range others {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was touched: %v", p, err)
		}
	}
}

// A request sent as content is read like the file.
func TestParseParcelRequest(t *testing.T) {
	coretest.CoreTestFixture(t)
	_, err := ParseParcelRequest([]byte("chemorc_version: 0.0.0\n"), "")
	if err == nil || !strings.Contains(err.Error(), "the parcel request file was made by") {
		t.Errorf("err = %v", err)
	}
	_, err = ParseParcelRequest([]byte("\tnot yaml"), "")
	if err == nil || !strings.Contains(err.Error(), "the file is not a parcel request") {
		t.Errorf("err = %v", err)
	}
}
