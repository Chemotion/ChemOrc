package compose

import (
	"reflect"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The images an instance needs follow its own services and pins, not a
// fixed list: a service that is off is left out, a pin the matrix allows
// is kept, the matrix replaces a known-bad image, dbupgrade is always
// needed, and an upgrade leaves out an unsupported pin.
func TestInstanceImagesFor(t *testing.T) {
	imagesInstance(t, true)
	core.SetServiceModel("img", "spectra", core.ServiceModel{Enabled: false})
	pin("eln", "c:eln-4.0.2b", false)
	pin("worker", "c:eln-4.0.2b", false)
	pin("db", "c:db-4.0.9", false) // refused: db moves only with a full upgrade

	got, err := InstanceImagesFor("img", []byte(imagesTestCompose), false)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"dbupgrade":  "c:dbupgrade-4.0.1",
		"db":         "c:db-4.0.2",
		"eln":        "c:eln-4.0.2b",
		"worker":     "c:eln-4.0.2b",
		"ketchersvc": "c:ketchersvc-4.0.1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("images = %v, want %v", got, want)
	}

	core.SetServiceModel("img", "spectra", core.ServiceModel{Enabled: true, Image: "c:spectra-9", Unsupported: true})
	if got, _ := InstanceImagesFor("img", []byte(imagesTestCompose), false); got["spectra"] != "c:spectra-9" {
		t.Errorf("the instance's own unsupported pin = %q, want it kept", got["spectra"])
	}
	if got, _ := InstanceImagesFor("img", []byte(imagesTestCompose), true); got["spectra"] != "c:spectra-4.0.2" {
		t.Errorf("an upgrade's spectra = %q, want the release's image", got["spectra"])
	}
}

// A minimal instance: only the services of its compose.yml, nothing more.
func TestInstanceImagesForMinimalCompose(t *testing.T) {
	imagesInstance(t, false)
	minimal := []byte("services:\n  eln:\n    image: c:eln-4.0.2\n  worker:\n    image: c:eln-4.0.2\n  db:\n    image: c:db-4.0.2\n  ketcher:\n    image: c:ketcher-1\n")
	got, err := InstanceImagesFor("img", minimal, true)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"eln": "c:eln-4.0.2", "worker": "c:eln-4.0.2", "db": "c:db-4.0.2", "ketcher": "c:ketcher-1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("images = %v, want %v", got, want)
	}
}

func TestNewInstanceImages(t *testing.T) {
	imagesInstance(t, true)
	got, err := NewInstanceImages([]byte(imagesTestCompose))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 6 || got["ketchersvc"] != "c:ketchersvc-4.0.1" || got["spectra"] != "c:spectra-4.0.2" {
		t.Errorf("images = %v", got)
	}
	if _, err := NewInstanceImages([]byte("version: 3\n")); err == nil {
		t.Error("a compose file without services was taken")
	}
}
