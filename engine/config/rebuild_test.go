package config

import (
	"errors"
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
	rebuilt, err := RebuildPulledInConfigs("alpha", nil)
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

// Changes made besides the recorded keys (by hand, in the Workspace, before a
// takeover) outlive an upgrade: those of .env are carried over line by line,
// a YAML file with some is kept.
func TestRebuildCarriesOwnEditsOver(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	spectra := "production:\n  :chemspectra:\n    :url: http://spectra:4000/\n"
	stubImage(t, map[string]string{"config/spectra.yml": spectra, ".env": "A=1\nB=2\nGONE=x\n"})
	if _, err := SetStructuredConfigValue("alpha", "spectra", "chemspectra.url", "http://mine:4000/", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := SetStructuredConfigValue("alpha", "env", "TITLE", "Lab", ""); err != nil {
		t.Fatal(err)
	}
	if edits := ReadOwnEdits("alpha"); len(edits) != 0 {
		t.Errorf("only recorded keys, but edits = %+v", edits)
	}
	env := "A=1\nB=9\n# mail\nSMTP_PASSWORD='correct horse'\nexport SMTP_URL=\"smtp://${HOST}\" # ours\nTITLE='Changed'\n"
	writePulled(t, "alpha-123", ".env", env)
	mine := strings.Replace(pulledIn(t, "alpha-123", "config/spectra.yml"), "production:\n", "production:\n  :own: 1\n", 1)
	writePulled(t, "alpha-123", "config/spectra.yml", mine)
	own := ReadOwnEdits("alpha")

	stubImage(t, map[string]string{"config/spectra.yml": spectra + "  :new: 1\n", ".env": "A=5\nB=2\nGONE=x\nC=4\n"})
	buf, _ := coretest.CaptureLog(t)
	rebuilt, err := RebuildPulledInConfigs("alpha", own)
	if err != nil || strings.Join(rebuilt, ",") != ".env" {
		t.Fatalf("rebuilt %v, %v", rebuilt, err)
	}
	want := "A=5\nB=9\nC=4\nTITLE='Changed'\nSMTP_PASSWORD='correct horse'\nexport SMTP_URL=\"smtp://${HOST}\" # ours\n"
	if got := pulledIn(t, "alpha-123", ".env"); got != want {
		t.Errorf(".env:\n%s\nwant:\n%s", got, want)
	}
	if got := pulledIn(t, "alpha-123", "config/spectra.yml"); got != mine {
		t.Errorf("spectra.yml was not kept:\n%s", got)
	}
	if log := buf.String(); !strings.Contains(log, "changed by hand too") || strings.Contains(log, "correct horse") {
		t.Errorf("a warning (and no value) expected:\n%s", log)
	}
}

// A copy that can't be compared, or has lines chemOrc doesn't understand, is
// kept: better an old file than a lost setting.
func TestRebuildKeepsWhatItCannotCompare(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{".env": "A=1\n"})
	if _, err := SetStructuredConfigValue("alpha", "env", "TITLE", "Lab", ""); err != nil {
		t.Fatal(err)
	}
	env := pulledIn(t, "alpha-123", ".env") + "KEY=\"-----BEGIN\nabc\n-----END\"\n"
	writePulled(t, "alpha-123", ".env", env)
	unreadable := func() OwnEdits {
		orig := ImageFileReader
		defer func() { ImageFileReader = orig }()
		ImageFileReader = func(string, string) (string, bool, error) { return "", false, errors.New("no such image") }
		return ReadOwnEdits("alpha")
	}
	for name, own := range map[string]OwnEdits{"several lines": ReadOwnEdits("alpha"), "no image": unreadable()} {
		if rebuilt, err := RebuildPulledInConfigs("alpha", own); err != nil || len(rebuilt) != 0 || pulledIn(t, "alpha-123", ".env") != env {
			t.Errorf("%s: rebuilt %v (%v)", name, rebuilt, err)
		}
	}
}

// The dashboard sends a new key's value as typed: a YAML file gets the type
// it reads as, .env keeps the text.
func TestNewKeyAsTyped(t *testing.T) {
	coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
	stubImage(t, map[string]string{"config/spectra.yml": "production:\n  :a: 1\n", ".env": "A=1\n"})
	for key, value := range map[string]string{"pool": "5", "on": "true", "name": "x y"} {
		if _, err := SetStructuredConfigValue("alpha", "spectra", key, value, ""); err != nil {
			t.Fatal(err)
		}
	}
	got := pulledIn(t, "alpha-123", "config/spectra.yml")
	for _, want := range []string{"pool: 5\n", "on: true\n", "name: x y\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in\n%s", want, got)
		}
	}
	if _, err := SetStructuredConfigValue("alpha", "env", "GROUP", "0049", ""); err != nil {
		t.Fatal(err)
	}
	if got := pulledIn(t, "alpha-123", ".env"); !strings.Contains(got, "0049") {
		t.Errorf(".env:\n%s", got)
	}
}
