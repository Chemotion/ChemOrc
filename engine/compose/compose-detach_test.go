package compose

import (
	"strings"
	"testing"
)

// A copied admin file that names a volume another instance uses gets that
// name commented out, so the new instance has its own volume; other
// volumes, tags and comments stay.
func TestDetachSharedNames(t *testing.T) {
	admin := "# mine\nservices:\n  spectra:\n    container_name: m-spectra\n  eln:\n    labels: !override\n      - a=b\nvolumes:\n  chemotion_data:\n    name: main-1_chemotion_data\n  extra:\n    name: my-own\n    driver: local\n"
	out, detached, err := DetachSharedNames([]byte(admin), map[string]string{"main-1_chemotion_data": "main"}, map[string]string{"m-spectra": "main"})
	if err != nil {
		t.Fatal(err)
	}
	if len(detached) != 2 || detached[0] != (Detached{Kind: TiedVolumeName, Where: "volumes.chemotion_data", Name: "main-1_chemotion_data", UsedBy: "main"}) ||
		detached[1] != (Detached{Kind: TiedContainerName, Where: "services.spectra", Name: "m-spectra", UsedBy: "main"}) {
		t.Fatalf("detached: %+v", detached)
	}
	got := string(out)
	for _, want := range []string{"# mine", "!override", "# chemOrc took out `name: main-1_chemotion_data` (main's) so this instance can have its own; put it back only once \"main\" is gone\n  chemotion_data: {}", "# chemOrc took out `container_name: m-spectra` (main's)", "spectra: {}", "name: my-own", "driver: local"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "\n    name: main-1_chemotion_data") {
		t.Errorf("the shared name is still set:\n%s", got)
	}
	if same, none, _ := DetachSharedNames([]byte(admin), map[string]string{"other": "x"}, nil); string(same) != admin || len(none) != 0 {
		t.Error("a file without a shared volume must come back unchanged")
	}
}
