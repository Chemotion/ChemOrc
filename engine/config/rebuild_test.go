package config

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core/coretest"
)

// At an upgrade, a pulled-in copy is rendered again from the new image's
// file plus the recorded keys: a value only the old image had (here the
// NMRium wrapper path) doesn't survive, the admin's keys do. A copy without
// recorded keys is kept.
func TestRebuildPulledInConfigs(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{
		"config/spectra.yml": "production:\n  :chemspectra:\n    :url: http://spectra:4000/\n  :nmriumwrapper:\n    :url: /nmrium/v1.2.0/\n",
		".env":               "A=1\nB=2\n",
	})
	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://mine:4000/", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := SetStructuredConfigValue("alpha", "env", "B", "3", ""); err != nil {
		t.Fatal(err)
	}
	writePulled(t, "alpha-123", "config/converter.yml", "edited: whole\n")

	// the new release's image
	stubImage(t, map[string]string{
		"config/spectra.yml": "production:\n  :chemspectra:\n    :url: http://spectra:4000/\n  :nmriumwrapper:\n    :url: /nmrium/v1.3.0/\n",
		".env":               "A=1\nB=2\nC=4\n",
	})
	buf, _ := coretest.CaptureLog(t)
	rebuilt, err := RebuildPulledInConfigs("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(rebuilt, ",") != "config/spectra.yml,.env" {
		t.Errorf("rebuilt = %q", rebuilt)
	}
	got := pulledIn(t, "alpha-123", "config/spectra.yml")
	if !strings.Contains(got, "/nmrium/v1.3.0/") || !strings.Contains(got, "http://mine:4000/") {
		t.Errorf("spectra.yml:\n%s", got)
	}
	if got := pulledIn(t, "alpha-123", ".env"); got != "A=1\nB=3\nC=4\n" {
		t.Errorf(".env = %q", got)
	}
	if got := pulledIn(t, "alpha-123", "config/converter.yml"); got != "edited: whole\n" {
		t.Errorf("converter.yml = %q", got)
	}
	log := buf.String()
	if !strings.Contains(log, `"choice":"rebuilt"`) || !strings.Contains(log, `"choice":"kept"`) || strings.Contains(log, "mine:4000") {
		t.Errorf("decision lines (and no value) expected:\n%s", log)
	}
}
