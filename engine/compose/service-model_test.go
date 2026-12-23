package compose

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"go.yaml.in/yaml/v3"
)

// What a compose.orc.yml stands for in the model: off services and pins.
func TestServiceModelFromOrc(t *testing.T) {
	orc := "name: x\nservices:\n  spectra: !reset null\n  msconvert: !reset null\n  ketchersvc:\n    image: complat/chemotion:ketchersvc-4.0.0\n    labels: [a]\n  eln:\n    labels: [a]\n"
	got, err := ServiceModelFromOrc([]byte(orc))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]core.ServiceModel{
		"spectra":    {Enabled: false},
		"msconvert":  {Enabled: false},
		"ketchersvc": {Enabled: true, Image: "complat/chemotion:ketchersvc-4.0.0"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

// A new instance: every service on, except what it carries over; a engine
// service always on; a carried service compose.yml lacks is dropped.
func TestInitialServiceModels(t *testing.T) {
	coretest.CoreTestFixture(t)
	buf, _ := coretest.CaptureLog(t)
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte("services:\n  db: {}\n  eln: {}\n  spectra: {}\n  converter: {}\n"), &doc); err != nil {
		t.Fatal(err)
	}
	carried := map[string]core.ServiceModel{
		"spectra": {Enabled: false},
		"db":      {Enabled: false},
		"gone":    {Enabled: true},
	}
	got := InitialServiceModels("new", core.FindMapValue(doc.Content[0], "services"), carried)
	want := map[string]core.ServiceModel{
		"db": {Enabled: true}, "eln": {Enabled: true}, "spectra": {Enabled: false}, "converter": {Enabled: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if !strings.Contains(buf.String(), `"choice":"dropped"`) || !strings.Contains(buf.String(), `"choice":"carried"`) {
		t.Errorf("decision lines missing: %s", buf.String())
	}
}

// The model decides; a service without an entry keeps what compose.orc.yml
// says; a core service can't be turned off by the model.
func TestWriteOverrideFollowsTheModel(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "m", "name"), "m-1")
	dir := core.WorkPath(core.InstancesWord, "m-1")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  db:\n    image: d\n  eln:\n    image: complat/chemotion:eln-4.0.2\n    depends_on: [db, spectra]\n  spectra:\n    image: s\n  converter:\n    image: c\n  ketchersvc:\n    image: k\n"
	if err := os.WriteFile(core.JoinPath(dir, core.ComposeFilename), []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(dir, core.OrcComposeFilename), []byte("services:\n  ketchersvc: !reset null\n  converter: !reset null\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	core.SetServiceModel("m", "spectra", core.ServiceModel{Enabled: false})
	core.SetServiceModel("m", "converter", core.ServiceModel{Enabled: true})
	core.SetServiceModel("m", "db", core.ServiceModel{Enabled: false})
	if err := WriteOverrideCompose("m", map[string]string{"name": "m-1"}); err != nil {
		t.Fatal(err)
	}
	doc, err := core.ReadYamlNode(core.JoinPath(dir, core.OrcComposeFilename))
	if err != nil {
		t.Fatal(err)
	}
	services := core.FindMapValue(doc.Content[0], "services")
	for service, off := range map[string]bool{"spectra": true, "ketchersvc": true, "converter": false, "db": false, "eln": false} {
		if got := isNullOverride(core.FindMapValue(services, service)); got != off {
			t.Errorf("%s off = %v, want %v", service, got, off)
		}
	}
	deps := core.FindMapValue(core.FindMapValue(services, "eln"), "depends_on")
	if deps == nil || deps.Tag != "!override" || len(deps.Content) != 1 || deps.Content[0].Value != "db" {
		t.Errorf("eln depends_on not filtered: %+v", deps)
	}
}

// The instance's shared/log is writable by every container user, with the
// sticky bit so one of them can't delete another's files.
func TestWriteOverrideLogFolderIsSticky(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "s", "name"), "s-1")
	dir := core.WorkPath(core.InstancesWord, "s-1")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteOverrideCompose("s", map[string]string{"name": "s-1"}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(core.JoinPath(dir, "shared", "log"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSticky == 0 || info.Mode().Perm() != 0o777 {
		t.Errorf("shared/log mode = %v, want drwxrwxrwt", info.Mode())
	}
}
