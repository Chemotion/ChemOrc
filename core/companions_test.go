package core

import (
	"path/filepath"
	"slices"
	"testing"
)

// withCompanion adds c to the registry for one test (coretest's
// FakeCompanion can't be imported here).
func withCompanion(t *testing.T, c *Companion) {
	t.Helper()
	orig := Companions
	t.Cleanup(func() { Companions = orig })
	Companions = append(append([]*Companion{}, orig...), c)
}

// The proxy and the web tools are the registry's entries, with the folders,
// components and files chemOrc always gave them.
func TestCompanionRegistry(t *testing.T) {
	if !slices.Equal(Companions, []*Companion{ProxyCompanion, DozzleCompanion, GoAccessCompanion, GlancesCompanion}) {
		t.Fatalf("the registry is %v, want the proxy, Dozzle, GoAccess and Glances", Companions)
	}
	if got := ProxyCompanion.FilePatterns(); !slices.Equal(got, []string{"proxy/" + ComposeFilename, "proxy/*.conf", "proxy/traefik_dynamic/*.yml"}) {
		t.Errorf("the proxy's files: %v", got)
	}
	if got := DozzleCompanion.FilePatterns(); !slices.Equal(got, []string{"dozzle/" + ComposeFilename}) {
		t.Errorf("Dozzle's files: %v", got)
	}
	for component, want := range map[string]*Companion{"proxy": ProxyCompanion, "certbot": ProxyCompanion, "goaccess": GoAccessCompanion, "dozzle": DozzleCompanion, "mystery": nil} {
		if got := CompanionOfComponent(component); got != want {
			t.Errorf("CompanionOfComponent(%q) = %v, want %v", component, got, want)
		}
	}
	if CompanionNamed("dozzle") != DozzleCompanion || CompanionNamed("Dozzle") != nil {
		t.Error("CompanionNamed matches names exactly")
	}
	if !slices.Contains(CompanionImages(), ImageDozzle) || !slices.Contains(CompanionImages(), ImageTraefik) {
		t.Errorf("CompanionImages: %v", CompanionImages())
	}
}

// Another entry is a companion everywhere the registry is read here: its
// folder names its operations' log stream, the history tracks its files,
// its images are companion images, and it is configured once its compose
// file exists.
func TestCompanionRegistryDrivesTheLists(t *testing.T) {
	coreTestFixture(t)
	fake := &Companion{Name: "testcompanion", Folder: "testcompanion", ComposeFile: ComposeFilename, Component: "testcompanion",
		Images: []string{"example.org/testcompanion:1.0"}, ExtraFiles: []string{"*.toml"}}
	withCompanion(t, fake)

	if got := GetInstanceNameFromDir(filepath.Join(WorkDir, "testcompanion")); got != "testcompanion" {
		t.Errorf("GetInstanceNameFromDir of the companion's folder = %q", got)
	}
	patterns := HistoryPatterns()
	for _, want := range []string{"testcompanion/" + ComposeFilename, "testcompanion/*.toml", "proxy/*.conf", "dozzle/" + ComposeFilename, DefaultConfigFilepath} {
		if !slices.Contains(patterns, want) {
			t.Errorf("HistoryPatterns lacks %s: %v", want, patterns)
		}
	}
	if !slices.Contains(CompanionImages(), "example.org/testcompanion:1.0") {
		t.Errorf("CompanionImages lacks the third entry's: %v", CompanionImages())
	}
	if CompanionOfComponent("testcompanion") != fake {
		t.Error("the third entry's component has no companion")
	}
	if fake.IsConfigured() {
		t.Error("configured without a compose file")
	}
	if err := MkdirAllDefault(fake.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileDefault(WorkPath("testcompanion", ComposeFilename), []byte("services: {}\n")); err != nil {
		t.Fatal(err)
	}
	if !fake.IsConfigured() {
		t.Error("not configured with a compose file")
	}
}
