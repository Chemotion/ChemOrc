package parcel

import (
	"archive/tar"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// Duplicated from engine/parcel-import_test.go (engine tests of ImportParcel, the air-gap and
// dry-run harnesses use the originals): a _test.go helper cannot be shared across packages.
// parcelTestComposeBody has 3 services referencing 2 unique images, to
// exercise composeImages' dedup (eln+worker share an image).
const parcelTestComposeBody = `services:
  eln:
    image: test/chemotion:eln-4.0.0
    ports:
      - "4000:4000"
  worker:
    image: test/chemotion:eln-4.0.0
  db:
    image: postgres:15
`

// Duplicated from engine/parcel-import_test.go (engine tests of ImportParcel, the air-gap and
// dry-run harnesses use the originals): a _test.go helper cannot be shared across packages.
// parcelTestStubDocker stubs CallVirtualizer (the "compose ... pull" step)
// to always succeed, and ExecCommand to fake `docker save`/`docker load`:
// "save" writes a small deterministic byte string to the -o path so
// downstream checksum/archive logic has a real file to work with; "load"
// just records that it was called.
func parcelTestStubDocker(t *testing.T) (loadCalled *bool) {
	t.Helper()
	origCallVirtualizer := core.CallVirtualizer
	origExecCommand := core.ExecCommand
	t.Cleanup(func() {
		core.CallVirtualizer = origCallVirtualizer
		core.ExecCommand = origExecCommand
	})

	core.CallVirtualizer = func(args []string) error { return nil }

	called := false
	loadCalled = &called
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxAmd64, nil); ok {
			return out, nil
		}
		if len(args) > 0 && args[0] == "save" {
			for i, a := range args {
				if a == "-o" && i+1 < len(args) {
					_ = os.WriteFile(args[i+1], []byte("fake docker save tar content"), 0644)
				}
			}
			return nil, nil
		}
		if len(args) > 0 && args[0] == "load" {
			*loadCalled = true
			return nil, nil
		}
		return nil, nil
	}
	return loadCalled
}

func TestExportParcelBuildsManifestAndDedupsImages(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)

	composePath := filepath.Join(t.TempDir(), "compose.yml")
	if err := core.WriteFileDefault(composePath, []byte(parcelTestComposeBody)); err != nil {
		t.Fatalf("failed to write fixture compose file: %v", err)
	}

	outPath := filepath.Join(t.TempDir(), "test.parcel.tar")
	if err := ExportParcel(composePath, outPath, "", ""); err != nil {
		t.Fatalf("ExportParcel failed: %v", err)
	}

	manifest, imagesTarPath, err := VerifyParcel(outPath, "")
	if err != nil {
		t.Fatalf("verifyParcel on a freshly exported parcel failed: %v", err)
	}
	defer os.Remove(imagesTarPath)

	if manifest.ChemOrcVersion != core.VersionCLI {
		t.Errorf("expected manifest chemOrcVersion %q, got %q", core.VersionCLI, manifest.ChemOrcVersion)
	}
	if manifest.ElnVersion != "4.0.0" {
		t.Errorf("expected elnVersion \"4.0.0\", got %q", manifest.ElnVersion)
	}
	// the compose file's images plus the helpers chemOrc runs outside it
	wantImages := []string{core.ImageBusybox, "postgres:15", core.ImageRestic, "test/chemotion:eln-4.0.0"}
	if strings.Join(manifest.Images, ",") != strings.Join(wantImages, ",") {
		t.Errorf("expected deduped sorted images %v, got %v", wantImages, manifest.Images)
	}
	if manifest.CreatedAt.After(time.Now()) || manifest.CreatedAt.IsZero() {
		t.Errorf("expected a sane CreatedAt timestamp, got %v", manifest.CreatedAt)
	}

	extracted, err := os.ReadFile(imagesTarPath)
	if err != nil {
		t.Fatalf("failed to read extracted images tar: %v", err)
	}
	if string(extracted) != "fake docker save tar content" {
		t.Errorf("expected the extracted images archive to match what docker save wrote, got: %q", string(extracted))
	}
}

// A local --use file belongs to the user: the export must leave it in place
// (not removed on any exit), and the detached <parcel>.sha256
// must hold the checksum of the whole parcel file.
func TestExportParcelKeepsLocalComposeAndWritesChecksumFile(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)

	composePath := filepath.Join(t.TempDir(), "user-compose.yml")
	if err := core.WriteFileDefault(composePath, []byte(parcelTestComposeBody)); err != nil {
		t.Fatalf("failed to write fixture compose file: %v", err)
	}
	outPath := filepath.Join(t.TempDir(), "p.tar")
	if err := ExportParcel(composePath, outPath, "", ""); err != nil {
		t.Fatalf("ExportParcel failed: %v", err)
	}

	if b, err := os.ReadFile(composePath); err != nil || string(b) != parcelTestComposeBody {
		t.Fatalf("the user's --use file must survive the export unchanged (err=%v)", err)
	}
	sumFile, err := os.ReadFile(outPath + core.ParcelChecksumSuffix)
	if err != nil {
		t.Fatalf("expected a detached checksum file: %v", err)
	}
	want, err := Sha256File(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(sumFile) != want+"  p.tar\n" {
		t.Errorf("checksum file = %q, want %q (sha256sum format)", sumFile, want+"  p.tar\n")
	}
	if _, img, err := VerifyParcel(outPath, ""); err != nil {
		t.Errorf("verifyParcel with a matching checksum file failed: %v", err)
	} else {
		os.Remove(img)
	}
}

// The helper images (busybox, restic) aren't in any compose file: the export
// must pull them itself and hand them to `docker save` with the rest.
func TestExportParcelPullsAndSavesHelperImages(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	var virtCalls []string
	core.CallVirtualizer = func(args []string) error {
		virtCalls = append(virtCalls, strings.Join(args, " "))
		return nil
	}
	var saveArgs []string
	stubExec := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "save" {
			saveArgs = args
		}
		return stubExec(stdin, name, args...)
	}

	composePath := filepath.Join(t.TempDir(), "compose.yml")
	if err := core.WriteFileDefault(composePath, []byte(parcelTestComposeBody)); err != nil {
		t.Fatal(err)
	}
	if err := ExportParcel(composePath, filepath.Join(t.TempDir(), "p.tar"), "", ""); err != nil {
		t.Fatalf("ExportParcel failed: %v", err)
	}
	for _, helper := range core.HelperImages {
		if !slices.Contains(virtCalls, "pull --platform "+core.PlatformLinuxAmd64+" "+helper) {
			t.Errorf("expected `docker pull --platform %s %s`, calls: %v", core.PlatformLinuxAmd64, helper, virtCalls)
		}
		if !slices.Contains(saveArgs, helper) {
			t.Errorf("expected %s in `docker save`, argv: %v", helper, saveArgs)
		}
	}
}

// An early refusal (here: no images) must not touch the --use file either.
func TestExportParcelRefusalKeepsLocalCompose(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)

	composePath := filepath.Join(t.TempDir(), "user-compose.yml")
	if err := core.WriteFileDefault(composePath, []byte("services:\n  eln:\n    build: .\n")); err != nil {
		t.Fatal(err)
	}
	if err := ExportParcel(composePath, filepath.Join(t.TempDir(), "p.tar"), "", ""); err == nil {
		t.Fatal("expected a refusal for a compose file without images")
	}
	if !core.ExistingFile(composePath) {
		t.Error("the user's --use file was removed by a refused export")
	}
}

func TestExportParcelRefusesExistingOutput(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)

	outPath := filepath.Join(t.TempDir(), "p.tar")
	if err := os.WriteFile(outPath, []byte("not ours"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := ExportParcel("embedded", outPath, "", ""); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected a refusal to replace %s, got %v", outPath, err)
	}
	if b, _ := os.ReadFile(outPath); string(b) != "not ours" {
		t.Error("an existing file at the output path was changed")
	}
}

func TestExportParcelDryRunWritesNothing(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	t.Cleanup(func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false) })

	dir := t.TempDir()
	outPath := filepath.Join(dir, "p.tar")
	if err := ExportParcel("embedded", outPath, "", ""); err != nil {
		t.Fatalf("dry-run export failed: %v", err)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("dry-run export wrote %d file(s) to the output folder", len(entries))
	}
	if entries, _ := os.ReadDir(core.WorkDir); len(entries) != 0 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("dry-run export left files in the work folder: %v", names)
	}
}

func TestVerifyParcelRejectsDetachedChecksumMismatch(t *testing.T) {
	coretest.CoreTestFixture(t)
	loadCalled := parcelTestStubDocker(t)

	images := []byte("images content")
	sum, err := func() (string, error) {
		p := filepath.Join(t.TempDir(), "i")
		if err := os.WriteFile(p, images, 0644); err != nil {
			return "", err
		}
		return Sha256File(p)
	}()
	if err != nil {
		t.Fatal(err)
	}
	parcelPath := buildRawParcelForTest(t, ParcelManifest{ChemOrcVersion: core.VersionCLI, SHA256: sum}, images)
	if err := os.WriteFile(parcelPath+core.ParcelChecksumSuffix, []byte(strings.Repeat("0", 64)+"  test.parcel.tar\n"), 0644); err != nil {
		t.Fatal(err)
	}
	_, img, err := VerifyParcel(parcelPath, "")
	if err == nil {
		os.Remove(img)
		t.Fatal("expected verifyParcel to reject a parcel that doesn't match its checksum file")
	}
	if !strings.Contains(err.Error(), "checksum file") {
		t.Errorf("expected the error to name the checksum file, got: %v", err)
	}
	if *loadCalled {
		t.Error("docker load must never run before verification passes")
	}
	if entries, _ := os.ReadDir(core.WorkDir); len(entries) != 0 {
		t.Errorf("the extracted images archive was left behind: %v", entries)
	}
}

func TestVerifyParcelRejectsVersionMismatch(t *testing.T) {
	coretest.CoreTestFixture(t)

	manifest := ParcelManifest{
		ChemOrcVersion: "9.9.9-not-this-build",
		ElnVersion:     "1.0.0",
		Images:         []string{"test/chemotion:eln-4.0.0"},
		SHA256:         "irrelevant",
		CreatedAt:      time.Now(),
	}
	parcelPath := buildRawParcelForTest(t, manifest, []byte("images content"))

	loadCalled := parcelTestStubDocker(t)
	_, _, err := VerifyParcel(parcelPath, "")
	if err == nil {
		t.Fatal("expected verifyParcel to reject a chemOrc version mismatch")
	}
	if !strings.Contains(err.Error(), "chemOrc") {
		t.Errorf("expected error to mention the version mismatch, got: %v", err)
	}
	if *loadCalled {
		t.Error("docker load must never run before version verification passes")
	}
}

func TestVerifyParcelRejectsChecksumMismatch(t *testing.T) {
	coretest.CoreTestFixture(t)

	manifest := ParcelManifest{
		ChemOrcVersion: core.VersionCLI,
		ElnVersion:     "1.0.0",
		Images:         []string{"test/chemotion:eln-4.0.0"},
		SHA256:         "0000000000000000000000000000000000000000000000000000000000000000",
		CreatedAt:      time.Now(),
	}
	parcelPath := buildRawParcelForTest(t, manifest, []byte("images content that won't match the bogus checksum"))

	loadCalled := parcelTestStubDocker(t)
	_, _, err := VerifyParcel(parcelPath, "")
	if err == nil {
		t.Fatal("expected verifyParcel to reject a checksum mismatch")
	}
	if !strings.Contains(err.Error(), "integrity verification") {
		t.Errorf("expected error to mention integrity verification, got: %v", err)
	}
	if *loadCalled {
		t.Error("docker load must never run before checksum verification passes")
	}
}

func TestVerifyParcelRejectsMissingManifest(t *testing.T) {
	coretest.CoreTestFixture(t)

	parcelPath := core.WorkPath("no-manifest.parcel.tar")
	f, err := os.Create(parcelPath)
	if err != nil {
		t.Fatalf("failed to create test parcel: %v", err)
	}
	tw := tar.NewWriter(f)
	body := []byte("images only, no manifest entry")
	_ = tw.WriteHeader(&tar.Header{Name: core.ParcelImagesEntry, Size: int64(len(body)), Mode: 0644})
	_, _ = tw.Write(body)
	_ = tw.Close()
	_ = f.Close()

	if _, _, err := VerifyParcel(parcelPath, ""); err == nil {
		t.Fatal("expected verifyParcel to reject a parcel with no manifest entry")
	}
}

// buildRawParcelForTest writes a parcel archive with a hand-specified
// manifest and images-entry body, bypassing ExportParcel entirely, to
// construct deliberately invalid parcels for VerifyParcel's rejection tests.
func buildRawParcelForTest(t *testing.T, manifest ParcelManifest, imagesBody []byte) string {
	t.Helper()
	manifestBytes, err := json.Marshal(manifest)
	if err != nil {
		t.Fatalf("failed to marshal test manifest: %v", err)
	}
	imagesTarPath := filepath.Join(t.TempDir(), "images.tar")
	if err := os.WriteFile(imagesTarPath, imagesBody, 0644); err != nil {
		t.Fatalf("failed to write test images tar: %v", err)
	}
	parcelPath := filepath.Join(t.TempDir(), "test.parcel.tar")
	if _, err := WriteParcelArchive(parcelPath, core.ParcelFormatTar, manifestBytes, imagesTarPath); err != nil {
		t.Fatalf("failed to build test parcel archive: %v", err)
	}
	return parcelPath
}

// A parcel of one image: pulled alone, saved with a manifest without an
// ELN version; a flag is not an image.
func TestExportImageParcel(t *testing.T) {
	coretest.CoreTestFixture(t)
	parcelTestStubDocker(t)
	var pulled []string
	core.CallVirtualizer = func(args []string) error { pulled = append(pulled, strings.Join(args, " ")); return nil }
	outPath := filepath.Join(t.TempDir(), "spectra.parcel")
	if err := ExportImageParcel("c:spectra-4.1.0", outPath, "", ""); err != nil {
		t.Fatal(err)
	}
	if strings.Join(pulled, "|") != "pull --platform "+core.PlatformLinuxAmd64+" c:spectra-4.1.0" {
		t.Errorf("pulled %q", pulled)
	}
	manifest, imagesTar, err := VerifyParcel(outPath, "")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(imagesTar)
	if strings.Join(manifest.Images, ",") != "c:spectra-4.1.0" || manifest.ElnVersion != "" {
		t.Errorf("manifest = %+v", manifest)
	}
	if err := ExportImageParcel("-x", outPath+"2", "", ""); err == nil {
		t.Error("a flag was taken as an image")
	}
}

// rawParcelEntries writes a plain tar parcel of the given entries, to make
// parcels no export would.
func rawParcelEntries(t *testing.T, entries []tar.Header, bodies [][]byte, tail int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "odd.parcel.tar")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(f)
	for i := range entries {
		entries[i].Size = int64(len(bodies[i]))
		if entries[i].Mode == 0 {
			entries[i].Mode = 0644
		}
		_ = tw.WriteHeader(&entries[i])
		_, _ = tw.Write(bodies[i])
	}
	_ = tw.Close()
	_, _ = f.Write(make([]byte, tail))
	_ = f.Close()
	return path
}

func TestVerifyParcelRefusesOddEntries(t *testing.T) {
	coretest.CoreTestFixture(t)
	manifest, _ := json.Marshal(ParcelManifest{ChemOrcVersion: core.VersionCLI, Platform: core.PlatformLinuxAmd64})
	cases := map[string]struct {
		entries []tar.Header
		bodies  [][]byte
		tail    int
		want    string
	}{
		"duplicate images": {
			[]tar.Header{{Name: core.ParcelManifestEntry}, {Name: core.ParcelImagesEntry}, {Name: core.ParcelImagesEntry}},
			[][]byte{manifest, []byte("a"), []byte("b")}, 0, "twice"},
		"link as manifest": {
			[]tar.Header{{Name: core.ParcelManifestEntry, Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}},
			[][]byte{nil}, 0, "not a regular file"},
		"data after the archive": {
			[]tar.Header{{Name: core.ParcelManifestEntry}},
			[][]byte{manifest}, core.ParcelTailLimit + 4096, "after its archive"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			path := rawParcelEntries(t, c.entries, c.bodies, c.tail)
			if _, _, err := VerifyParcel(path, ""); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("want an error with %q, got %v", c.want, err)
			}
		})
	}
}
