package compose

import (
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
)

const imagesTestCompose = `services:
  dbupgrade:
    image: c:dbupgrade-4.0.2
  db:
    image: c:db-4.0.2
  eln:
    image: c:eln-4.0.2
  worker:
    image: c:eln-4.0.2
  spectra:
    image: c:spectra-4.0.2
  ketchersvc:
    image: c:ketchersvc-4.0.2
`

// imagesTestMatrix: spectra and eln/worker have an alternative each,
// ketchersvc's image is known bad when bad is true, and so is dbupgrade's.
func imagesTestMatrix(bad bool) string {
	m := `schema: 1
releases:
  "4.0.2":
    services:
      dbupgrade:
        image: c:dbupgrade-4.0.2
        known_bad: [{image: c:dbupgrade-4.0.2, replacement: c:dbupgrade-4.0.1, reason: skips maintenance}]
      db:
        image: c:db-4.0.2
        alternatives: [{image: c:db-4.0.9}]
      eln:
        image: c:eln-4.0.2
        alternatives: [{image: c:eln-4.0.2b}]
      worker:
        image: c:eln-4.0.2
        alternatives: [{image: c:eln-4.0.2b}]
      spectra:
        image: c:spectra-4.0.2
        alternatives: [{image: c:spectra-4.1.0}]
      ketchersvc:
        image: c:ketchersvc-4.0.2
`
	if bad {
		m += "        known_bad: [{image: c:ketchersvc-4.0.2, replacement: c:ketchersvc-4.0.1, reason: renders blank}]\n"
	}
	return m
}

// imagesInstance makes the instance "img" with imagesTestCompose and the
// matrix, and returns its folder.
func imagesInstance(t *testing.T, bad bool) string {
	t.Helper()
	coretest.CoreTestFixture(t)
	setTestMatrix(t, imagesTestMatrix(bad))
	core.Conf.Set(core.JoinKey(core.InstancesWord, "img", "name"), "img-1")
	dir := core.WorkDir.Join(core.InstancesWord, "img-1").String()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir+"/"+core.ComposeFilename, []byte(imagesTestCompose), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func setTestMatrix(t *testing.T, content string) {
	t.Helper()
	orig := config.DefaultConfigsFS
	t.Cleanup(func() { config.DefaultConfigsFS = orig; resetMatrixCache() })
	config.DefaultConfigsFS = fstest.MapFS{core.MatrixPayloadPath: &fstest.MapFile{Data: []byte(content)}}
	resetMatrixCache()
}

// orcImages are the `image:` entries of the instance's compose.orc.yml.
func orcImages(t *testing.T, dir string) map[string]string {
	t.Helper()
	doc, err := core.ReadYamlNode(dir + "/" + core.OrcComposeFilename)
	if err != nil {
		t.Fatal(err)
	}
	images := map[string]string{}
	services := core.FindMapValue(doc.Content[0], "services")
	for i := 0; i+1 < len(services.Content); i += 2 {
		if image := core.FindMapValue(services.Content[i+1], "image"); image != nil {
			images[services.Content[i].Value] = image.Value
		}
	}
	return images
}

func generate(t *testing.T) {
	t.Helper()
	if err := WriteOverrideCompose("img", map[string]string{"name": "img-1"}); err != nil {
		t.Fatal(err)
	}
}

func pin(service, image string, unsupported bool) {
	core.SetServiceModel("img", service, core.ServiceModel{Enabled: true, Image: image, Unsupported: unsupported})
}

// compose.orc.yml carries an image only where it differs from compose.yml:
// allowed pins, the replacement of known-bad images; refused pins are not
// used; each choice is a decision line.
func TestGeneratorWritesImages(t *testing.T) {
	dir := imagesInstance(t, true)
	buf, _ := coretest.CaptureLog(t)
	pin("spectra", "c:spectra-4.1.0", false) // alternative
	pin("eln", "c:eln-4.0.2b", false)        // without worker: refused
	pin("db", "c:db-4.0.9", true)            // data service: refused, unsupported or not
	pin("ketchersvc", "", false)             // follows the matrix: the replacement
	generate(t)
	got := orcImages(t, dir)
	want := map[string]string{"spectra": "c:spectra-4.1.0", "ketchersvc": "c:ketchersvc-4.0.1", "dbupgrade": "c:dbupgrade-4.0.1"}
	if len(got) != len(want) {
		t.Errorf("images %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}
	log := buf.String()
	for _, want := range []string{`"choice":"pinned"`, `"choice":"known bad"`, `"reason":"renders blank"`, `"choice":"pin refused"`,
		`eln and worker share one image`, `db and dbupgrade change only with a full ELN upgrade`} {
		if !strings.Contains(log, want) {
			t.Errorf("log lacks %s", want)
		}
	}

	// eln and worker together; an explicit pin back to the known-bad image
	// wins; an off-matrix pin needs unsupported; a service that is off has
	// no image.
	pin("eln", "c:eln-4.0.2b", false)
	pin("worker", "c:eln-4.0.2b", false)
	pin("ketchersvc", "c:ketchersvc-4.0.2", false)
	pin("spectra", "c:spectra-9", true)
	buf.Reset()
	generate(t)
	got = orcImages(t, dir)
	if got["eln"] != "c:eln-4.0.2b" || got["worker"] != "c:eln-4.0.2b" || got["ketchersvc"] != "" || got["spectra"] != "c:spectra-9" {
		t.Errorf("images %v", got)
	}
	if !strings.Contains(buf.String(), `"choice":"pinned back"`) || !strings.Contains(buf.String(), `"choice":"unsupported"`) {
		t.Errorf("log %s", buf.String())
	}
	pin("spectra", "c:spectra-9", false)
	core.SetServiceModel("img", "ketchersvc", core.ServiceModel{Enabled: false, Image: "c:ketchersvc-4.0.1"})
	generate(t)
	got = orcImages(t, dir)
	if _, has := got["spectra"]; has {
		t.Errorf("an off-matrix pin without unsupported was used: %v", got)
	}
	if _, has := got["ketchersvc"]; has {
		t.Errorf("a service that is off has an image: %v", got)
	}
}

// The commands that set a pin ask ValidateServicePin first.
func TestValidateServicePin(t *testing.T) {
	imagesInstance(t, true)
	for _, tc := range []struct {
		service, image string
		unsupported    bool
		ok             bool
	}{
		{"spectra", "c:spectra-4.1.0", false, true},
		{"spectra", "c:spectra-9", false, false},
		{"spectra", "c:spectra-9", true, true},
		{"eln", "c:eln-4.0.2b", false, true}, // the pair moves together
		{"eln", "c:eln-9", true, false},      // coupled: never unsupported
		{"db", "c:db-4.0.9", false, false},
		{"dbupgrade", "c:dbupgrade-4.0.1", false, true}, // the matrix's replacement
		{"ketchersvc", "c:ketchersvc-4.0.1", false, true},
		{"nope", "x", true, false},
	} {
		err := ValidateServicePin("img", tc.service, tc.image, tc.unsupported)
		if (err == nil) != tc.ok {
			t.Errorf("%s → %s (unsupported %v): %v", tc.service, tc.image, tc.unsupported, err)
		}
	}
}

// After a full upgrade, a pin the new release doesn't allow (and any
// unsupported pin) becomes previous_image.
func TestReconcilePins(t *testing.T) {
	imagesInstance(t, false)
	pin("spectra", "c:spectra-3.9", false)
	pin("ketchersvc", "c:ketchersvc-x", true)
	pin("dbupgrade", "c:dbupgrade-4.0.1", false) // the matrix's own replacement: cleared
	core.SetServiceModel("img", "eln", core.ServiceModel{Enabled: true, Image: "c:eln-4.0.2b"})
	core.SetServiceModel("img", "worker", core.ServiceModel{Enabled: true, Image: "c:eln-4.0.2b"})
	changed, err := ReconcilePins("img", true)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(changed, ",") != "dbupgrade,ketchersvc,spectra" {
		t.Errorf("changed %v", changed)
	}
	models, _ := core.ServiceModels("img")
	if m := models["spectra"]; m.Image != "" || m.PreviousImage != "c:spectra-3.9" || !m.Enabled {
		t.Errorf("spectra %+v", m)
	}
	if m := models["ketchersvc"]; m.Image != "" || m.Unsupported {
		t.Errorf("ketchersvc %+v", m)
	}
	if m := models["dbupgrade"]; m.Image != "" || m.PreviousImage != "" {
		t.Errorf("dbupgrade %+v", m)
	}
	if models["eln"].Image != "c:eln-4.0.2b" {
		t.Errorf("an allowed pin was dropped: %+v", models["eln"])
	}
}

// A matrix that newly lists a running image as known bad leaves a pending
// change until compose.orc.yml is generated again.
func TestPendingImageChanges(t *testing.T) {
	imagesInstance(t, false)
	generate(t)
	if changes, err := PendingImageChanges("img"); err != nil || len(changes) != 0 {
		t.Fatalf("changes %+v, %v", changes, err)
	}
	setTestMatrix(t, imagesTestMatrix(true))
	changes, err := PendingImageChanges("img")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range changes {
		if c.Service == "ketchersvc" {
			found = c.Current == "c:ketchersvc-4.0.2" && c.Image == "c:ketchersvc-4.0.1" && c.Why == ImageKnownBad
		}
	}
	if !found {
		t.Errorf("changes %+v", changes)
	}
	generate(t)
	if changes, _ := PendingImageChanges("img"); len(changes) != 0 {
		t.Errorf("still pending after generating: %+v", changes)
	}
}

// The service list shows what each service runs and why.
func TestListInstanceServicesShowsImages(t *testing.T) {
	imagesInstance(t, true)
	pin("spectra", "c:spectra-4.1.0", false)
	services, err := ListInstanceServices("img")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]ServiceStatus{}
	for _, s := range services {
		got[s.Name] = s
	}
	if s := got["spectra"]; s.Image != "c:spectra-4.1.0" || s.Default != "c:spectra-4.0.2" || s.ImageWhy != ImagePinned {
		t.Errorf("spectra %+v", s)
	}
	if s := got["ketchersvc"]; s.Image != "c:ketchersvc-4.0.1" || s.ImageWhy != ImageKnownBad {
		t.Errorf("ketchersvc %+v", s)
	}
}
