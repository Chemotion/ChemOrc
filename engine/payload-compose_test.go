package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

// The embedded payload/compose.yml must be the released compose file of
// LatestForThisCLIRelease (0.2.33's pin for it, ElnComposeURLs), not a
// hand-assembled mix: the eln and worker images carry that version, and the
// spectra/msconvert pair (which talk to each other) come from one release.
func TestEmbeddedComposeMatchesLatestRelease(t *testing.T) {
	raw, err := os.ReadFile("../payload/compose.yml")
	if err != nil {
		t.Fatalf("read embedded compose: %v", err)
	}
	var compose struct {
		Services map[string]struct {
			Image string `yaml:"image"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &compose); err != nil {
		t.Fatalf("parse embedded compose: %v", err)
	}
	image := func(service string) string {
		s, ok := compose.Services[service]
		if !ok || s.Image == "" {
			t.Fatalf("embedded compose has no image for service %q", service)
		}
		return s.Image
	}
	for _, svc := range []string{"eln", "worker"} {
		if got := core.ElnVersionFromImage(image(svc)); got != core.LatestForThisCLIRelease {
			t.Errorf("service %s runs ELN %q, want %s (LatestForThisCLIRelease)", svc, got, core.LatestForThisCLIRelease)
		}
	}
	tag := func(img string) string { return img[strings.LastIndex(img, "-")+1:] }
	if s, m := tag(image("spectra")), tag(image("msconvert")); s != m {
		t.Errorf("spectra (%s) and msconvert (%s) come from different releases", s, m)
	}
}
