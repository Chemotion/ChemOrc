package parcel

import (
	"encoding/json"
	"io"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/chigopher/pathlib"
	"gopkg.in/yaml.v3"
)

// requestEmbeddedCompose is the compose file built into this chemOrc in
// these tests: ELN LatestForThisCLIRelease with spectra and ketchersvc.
var requestEmbeddedCompose = `services:
  dbupgrade:
    image: c:dbupgrade-` + core.LatestForThisCLIRelease + `
  db:
    image: c:db-` + core.LatestForThisCLIRelease + `
  eln:
    image: c:eln-` + core.LatestForThisCLIRelease + `
  worker:
    image: c:eln-` + core.LatestForThisCLIRelease + `
  spectra:
    image: c:spectra-` + core.LatestForThisCLIRelease + `
  ketchersvc:
    image: c:ketchersvc-` + core.LatestForThisCLIRelease + `
`

// requestMatrix allows spectra-9.9 as an alternative with that release.
var requestMatrix = `schema: 1
releases:
  "` + core.LatestForThisCLIRelease + `":
    services:
      spectra:
        image: c:spectra-` + core.LatestForThisCLIRelease + `
        alternatives: [{image: c:spectra-9.9}]
`

// requestOldCompose is the compose file of an instance on ELN 4.0.0: only
// eln, worker, db and ketcher.
const requestOldCompose = `services:
  eln:
    image: c:eln-4.0.0
  worker:
    image: c:eln-4.0.0
  db:
    image: c:db-4.0.0
  ketcher:
    image: c:ketcher-4.0.0
`

// requestFixture makes the instance "air" on ELN 4.0.0 (requestOldCompose)
// with the embedded compose file and matrix above, and stubs Docker: the
// engine and every image are platform, `image inspect` of the Id finds
// only the images in present, pulls are recorded, save writes a file,
// load is recorded.
type requestDocker struct {
	platform string
	images   map[string]string // platform of single images
	present  []string
	pulls    []string
	loaded   bool
}

func requestFixture(t *testing.T) *requestDocker {
	t.Helper()
	coretest.CoreTestFixture(t)
	origFS := config.DefaultConfigsFS
	t.Cleanup(func() { config.DefaultConfigsFS = origFS })
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose.yml":  &fstest.MapFile{Data: []byte(requestEmbeddedCompose)},
		core.MatrixPayloadPath: &fstest.MapFile{Data: []byte(requestMatrix)},
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "air", "name"), "air-1")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "air", "image"), "c:eln-4.0.0")
	dir := core.WorkDir.Join(core.InstancesWord, "air-1")
	if err := dir.MkdirAll(); err != nil {
		t.Fatal(err)
	}
	if err := dir.Join(core.ComposeFilename).WriteFile([]byte(requestOldCompose)); err != nil {
		t.Fatal(err)
	}

	d := &requestDocker{platform: core.PlatformLinuxAmd64}
	origExec, origCall := core.ExecCommand, core.CallVirtualizer
	t.Cleanup(func() { core.ExecCommand, core.CallVirtualizer = origExec, origCall })
	core.CallVirtualizer = func(args []string) error {
		d.pulls = append(d.pulls, strings.Join(args, " "))
		return nil
	}
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, d.platform, d.images); ok {
			return out, nil
		}
		switch {
		case len(args) == 5 && args[0] == "image" && args[1] == "inspect":
			if slices.Contains(d.present, args[4]) {
				return []byte("sha256:1\n"), nil
			}
			return nil, coretest.ErrStubFailed
		case len(args) > 2 && args[0] == "save":
			return nil, os.WriteFile(args[2], []byte("saved images"), 0644)
		case len(args) > 0 && args[0] == "load":
			d.loaded = true
		}
		return nil, nil
	}
	return d
}

// The request names exactly the services that run, with their images at
// the target (a pin the target's matrix allows included), the target ELN
// version, the engine's platform and this chemOrc's version; nothing more.
func TestWriteParcelRequest(t *testing.T) {
	d := requestFixture(t)
	d.platform = core.PlatformLinuxArm64
	core.SetServiceModel("air", "spectra", core.ServiceModel{Enabled: true, Image: "c:spectra-9.9"})
	core.SetServiceModel("air", "ketchersvc", core.ServiceModel{Enabled: false})
	logBuf, _ := coretest.CaptureLog(t)

	out := pathlib.NewPath(t.TempDir()).Join("air" + core.ParcelRequestSuffix).String()
	req, err := WriteParcelRequest("air", "", "", out)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"dbupgrade": "c:dbupgrade-" + core.LatestForThisCLIRelease,
		"db":        "c:db-" + core.LatestForThisCLIRelease,
		"eln":       "c:eln-" + core.LatestForThisCLIRelease,
		"worker":    "c:eln-" + core.LatestForThisCLIRelease,
		"spectra":   "c:spectra-9.9",
	}
	if !reflect.DeepEqual(req.Services, want) {
		t.Errorf("services = %v, want %v", req.Services, want)
	}
	if req.ChemOrcVersion != core.VersionCLI || req.Instance != "air" || req.ElnVersion != "4.0.0" ||
		req.TargetElnVersion != core.LatestForThisCLIRelease || req.Platform != core.PlatformLinuxArm64 {
		t.Errorf("request = %+v", req)
	}

	content, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(content), core.ParcelRequestHeader) {
		t.Errorf("the file does not start with its header:\n%s", content)
	}
	var back ParcelRequest
	if err := yaml.Unmarshal(content, &back); err != nil || !reflect.DeepEqual(back.Services, want) || back.Platform != req.Platform {
		t.Errorf("the file reads back as %+v (%v)", back, err)
	}
	for _, decision := range []string{"parcel request target", "parcel request services", "parcel request platform"} {
		if !strings.Contains(logBuf.String(), `"decision":"`+decision+`"`) {
			t.Errorf("no decision line %q", decision)
		}
	}

	if _, err := WriteParcelRequest("air", "", "", out); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("an existing request file was replaced: %v", err)
	}
}

// For the version the instance runs now, the request names the images of
// its own compose file (a minimal instance: eln, worker, db, ketcher).
func TestWriteParcelRequestCurrentVersion(t *testing.T) {
	requestFixture(t)
	req, err := BuildParcelRequest("air", "4.0.0", "")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"eln": "c:eln-4.0.0", "worker": "c:eln-4.0.0", "db": "c:db-4.0.0", "ketcher": "c:ketcher-4.0.0"}
	if !reflect.DeepEqual(req.Services, want) || req.TargetElnVersion != "4.0.0" {
		t.Errorf("request = %+v", req)
	}
	if got := RequestTargets("4.0.0"); !slices.Equal(got, []string{core.LatestForThisCLIRelease, "4.0.0"}) {
		t.Errorf("targets = %v", got)
	}
	if _, err := BuildParcelRequest("air", "3.9.9", ""); err == nil {
		t.Error("a version the instance can't be brought to was taken")
	}
	if _, err := BuildParcelRequest("nobody", "", ""); err == nil {
		t.Error("a request for an unknown instance was made")
	}
}

func TestWriteParcelRequestDryRunWritesNothing(t *testing.T) {
	requestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	out := pathlib.NewPath(t.TempDir()).Join("r.yml").String()
	if _, err := WriteParcelRequest("air", "", "", out); err != nil {
		t.Fatal(err)
	}
	if core.ExistingFile(out) {
		t.Error("a dry run wrote the request")
	}
}

// writeRequest writes req as a request file and returns its path.
func writeRequest(t *testing.T, req ParcelRequest) string {
	t.Helper()
	content, err := MarshalParcelRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	path := pathlib.NewPath(t.TempDir()).Join("r.yml").String()
	if err := os.WriteFile(path, content, 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

// The export pulls exactly the requested images and the helpers, each for
// the request's platform, and the manifest records the request and the
// platform.
func TestExportRequestParcel(t *testing.T) {
	d := requestFixture(t)
	d.platform = core.PlatformLinuxArm64
	req := ParcelRequest{ChemOrcVersion: core.VersionCLI, Instance: "air", ElnVersion: "4.0.0", TargetElnVersion: core.LatestForThisCLIRelease,
		Platform: core.PlatformLinuxArm64, Services: map[string]string{"eln": "c:eln-4.0.2", "worker": "c:eln-4.0.2", "db": "c:db-4.0.2", "ketcher": "c:ketcher-4.0.2"}}
	out := pathlib.NewPath(t.TempDir()).Join("p.tar").String()
	if err := ExportRequestParcel(writeRequest(t, req), out, ""); err != nil {
		t.Fatal(err)
	}
	var wantPulls []string
	for _, image := range withHelperImages([]string{"c:db-4.0.2", "c:eln-4.0.2", "c:ketcher-4.0.2"}) {
		wantPulls = append(wantPulls, "pull --platform "+core.PlatformLinuxArm64+" "+image)
	}
	if !slices.Equal(d.pulls, wantPulls) {
		t.Errorf("pulls = %v, want %v", d.pulls, wantPulls)
	}
	manifest, imagesTar, err := VerifyParcel(out, "")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(imagesTar)
	if manifest.Platform != core.PlatformLinuxArm64 || manifest.ElnVersion != core.LatestForThisCLIRelease || manifest.Request == nil ||
		!reflect.DeepEqual(manifest.Request.Services, req.Services) || manifest.Request.Instance != "air" {
		t.Errorf("manifest = %+v", manifest)
	}
}

// A request made by another chemOrc version is refused, naming both, before
// anything is pulled.
func TestExportRequestParcelRefusesOtherVersion(t *testing.T) {
	d := requestFixture(t)
	req := ParcelRequest{ChemOrcVersion: "0.0.1-other", Instance: "air", TargetElnVersion: core.LatestForThisCLIRelease,
		Platform: core.PlatformLinuxAmd64, Services: map[string]string{"eln": "c:eln-4.0.2"}}
	out := pathlib.NewPath(t.TempDir()).Join("p.tar").String()
	err := ExportRequestParcel(writeRequest(t, req), out, "")
	if err == nil || !strings.Contains(err.Error(), "0.0.1-other") || !strings.Contains(err.Error(), core.VersionCLI) {
		t.Fatalf("expected a refusal naming both versions, got %v", err)
	}
	if len(d.pulls) > 0 || core.ExistingFile(out) {
		t.Errorf("a refused request pulled %v or wrote the parcel", d.pulls)
	}
	for name, bad := range map[string]ParcelRequest{
		"platform": {ChemOrcVersion: core.VersionCLI, Platform: "linux/s390x", Services: map[string]string{"eln": "c:eln"}},
		"services": {ChemOrcVersion: core.VersionCLI, Platform: core.PlatformLinuxAmd64},
		"image":    {ChemOrcVersion: core.VersionCLI, Platform: core.PlatformLinuxAmd64, Services: map[string]string{"eln": "--rm"}},
	} {
		if err := ExportRequestParcel(writeRequest(t, bad), out, ""); err == nil {
			t.Errorf("%s: a bad request was taken", name)
		}
	}
}

// After the pull, an image of another platform fails the export clearly,
// and no parcel is written.
func TestExportParcelRefusesImageOfOtherPlatform(t *testing.T) {
	d := requestFixture(t)
	d.images = map[string]string{"c:db-" + core.LatestForThisCLIRelease: core.PlatformLinuxArm64}
	out := pathlib.NewPath(t.TempDir()).Join("p.tar").String()
	err := ExportParcel("embedded", out, core.PlatformLinuxAmd64, "")
	if err == nil || !strings.Contains(err.Error(), "c:db-"+core.LatestForThisCLIRelease) || !strings.Contains(err.Error(), core.PlatformLinuxArm64) {
		t.Fatalf("expected a platform mismatch naming the image, got %v", err)
	}
	if core.ExistingFile(out) {
		t.Error("a parcel was written")
	}
}

// --platform goes to every pull and into the manifest; the engine's
// platform is the default; an unsupported one is refused.
func TestExportParcelPlatform(t *testing.T) {
	d := requestFixture(t)
	d.images = map[string]string{}
	for _, image := range []string{"c:dbupgrade-", "c:db-", "c:eln-", "c:spectra-", "c:ketchersvc-"} {
		d.images[image+core.LatestForThisCLIRelease] = core.PlatformLinuxArm64
	}
	for _, image := range core.HelperImages {
		d.images[image] = core.PlatformLinuxArm64
	}
	out := pathlib.NewPath(t.TempDir()).Join("p.tar").String()
	if err := ExportParcel("embedded", out, core.PlatformLinuxArm64, ""); err != nil {
		t.Fatal(err)
	}
	for _, pull := range d.pulls {
		if !strings.HasPrefix(pull, "pull --platform "+core.PlatformLinuxArm64+" ") {
			t.Errorf("pull without the platform: %q", pull)
		}
	}
	d.platform = core.PlatformLinuxArm64
	manifest, imagesTar, err := VerifyParcel(out, "")
	if err != nil {
		t.Fatal(err)
	}
	os.Remove(imagesTar)
	if manifest.Platform != core.PlatformLinuxArm64 || manifest.Request != nil {
		t.Errorf("manifest = %+v", manifest)
	}

	d.pulls = nil
	out2 := pathlib.NewPath(t.TempDir()).Join("p.tar").String()
	if err := ExportImageParcel("c:x-1", out2, "", ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(d.pulls, []string{"pull --platform " + core.PlatformLinuxArm64 + " c:x-1"}) {
		t.Errorf("the engine's platform is not the default: %v", d.pulls)
	}
	if err := ExportParcel("embedded", pathlib.NewPath(t.TempDir()).Join("p.tar").String(), "linux/s390x", ""); err == nil {
		t.Error("an unsupported platform was taken")
	}
}

// A parcel for another platform than the engine's, or without one, is
// refused before anything is loaded.
func TestVerifyParcelRefusesOtherPlatform(t *testing.T) {
	d := requestFixture(t)
	d.platform = core.PlatformLinuxArm64
	out := pathlib.NewPath(t.TempDir()).Join("p.tar").String()
	if err := ExportImageParcel("c:x-1", out, "", ""); err != nil {
		t.Fatal(err)
	}
	d.platform = core.PlatformLinuxAmd64
	_, _, err := VerifyParcel(out, "")
	if err == nil || !strings.Contains(err.Error(), core.PlatformLinuxArm64) || !strings.Contains(err.Error(), core.PlatformLinuxAmd64) {
		t.Fatalf("expected a refusal naming both platforms, got %v", err)
	}
	if entries, _ := os.ReadDir(core.WorkDir.String()); slices.ContainsFunc(entries, func(e os.DirEntry) bool { return strings.HasSuffix(e.Name(), ".parcel-images.tar") }) {
		t.Error("the extracted images were left behind")
	}

	sum, _ := Sha256File(writeFile(t, []byte("images")))
	noPlatform := buildRawParcelForTest(t, ParcelManifest{ChemOrcVersion: core.VersionCLI, SHA256: sum}, []byte("images"))
	if _, _, err := VerifyParcel(noPlatform, ""); err == nil || !strings.Contains(err.Error(), "no platform") {
		t.Errorf("a parcel without a platform was taken: %v", err)
	}
	if d.loaded {
		t.Error("docker load ran")
	}
}

func writeFile(t *testing.T, content []byte) string {
	t.Helper()
	p := pathlib.NewPath(t.TempDir()).Join("f").String()
	if err := os.WriteFile(p, content, 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

// CheckParcelImages accepts an image the host has, refuses one neither
// the parcel nor the host has, and names the request in its hint.
func TestCheckParcelImages(t *testing.T) {
	d := requestFixture(t)
	d.present = []string{"c:on-host"}
	m := ParcelManifest{Images: []string{"c:a"}, Request: &ParcelRequest{Instance: "air", TargetElnVersion: "4.0.2"}}
	if err := CheckParcelImages(m, map[string]string{"eln": "c:a", "db": "c:on-host"}, "air"); err != nil {
		t.Errorf("complete: %v", err)
	}
	err := CheckParcelImages(m, map[string]string{"eln": "c:a", "spectra": "c:missing"}, "new")
	if err == nil || !strings.Contains(err.Error(), "spectra (c:missing)") || !strings.Contains(err.Error(), "requested for air") {
		t.Errorf("expected a refusal naming the service and the request, got %v", err)
	}
	b, _ := json.Marshal(m)
	if !strings.Contains(string(b), `"request":{`) {
		t.Errorf("the manifest does not carry the request: %s", b)
	}
}
