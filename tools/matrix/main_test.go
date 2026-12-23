package main

import (
	"reflect"
	"testing"

	"go.yaml.in/yaml/v3"
)

func parse(t *testing.T, s string) *composeFile {
	t.Helper()
	var c composeFile
	if err := yaml.Unmarshal([]byte(s), &c); err != nil {
		t.Fatal(err)
	}
	return &c
}

// Variables chemOrc's generator sets are not differences; new, removed and
// renamed ones are, and so are new and removed services.
func TestEnvDifferences(t *testing.T) {
	ours := parse(t, "services:\n  eln:\n    environment:\n      - CONFIG_ROLE=eln\n      - RUBYOPT=-W0\n  pdftext: {}\n")
	release := parse(t, "services:\n  eln:\n    environment:\n      CONFIG_ROLE: eln\n      SECRET_KEY_BASE: x\n      NEW_ONE: y\n  nmrium:\n    environment: [A=1]\n")
	got := envDifferences(release, ours)
	want := []string{
		"eln: NEW_ONE is set by the release, not by chemOrc",
		"eln: RUBYOPT is set by payload/compose.yml, not by the release",
		"nmrium: new in the release (environment: [A])",
		"pdftext: in payload/compose.yml, not in the release",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q", got)
	}
	if d := envDifferences(ours, ours); len(d) != 0 {
		t.Errorf("same files differ: %q", d)
	}
}

func TestCutImageTag(t *testing.T) {
	for ref, want := range map[string][3]string{
		"example.org/app:1.2":               {"example.org/app", "1.2", "true"},
		"registry.example.org:5000/app:1.2": {"registry.example.org:5000/app", "1.2", "true"},
		"registry.example.org:5000/app":     {"registry.example.org:5000/app", "", "false"},
		"app":                               {"app", "", "false"},
	} {
		image, tag, ok := cutImageTag(ref)
		if image != want[0] || tag != want[1] || (want[2] == "true") != ok {
			t.Errorf("%s: got %q %q %v", ref, image, tag, ok)
		}
	}
}
