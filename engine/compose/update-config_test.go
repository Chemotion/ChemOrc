package compose

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A change of a service's image that can't be recorded leaves the settings
// and compose.orc.yml as they were: a service without an entry gets none.
func TestServiceImageChangeThatCannotBeRecordedLeavesNothing(t *testing.T) {
	newChangeFixture(t)
	orc := core.WorkPath(core.InstancesWord, core.GetInternalName("img"), core.OrcComposeFilename)
	before := mustRead(t, orc)
	key := core.ServiceModelKey("img", "spectra")
	if core.Conf.IsSet(key) {
		t.Fatal("the fixture has an entry for the service")
	}
	if err := os.WriteFile(core.Conf.ConfigFileUsed(), []byte("a: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeServiceModels("img", map[string]core.ServiceModel{"spectra": {Enabled: true, Image: "example.org/spectra:2"}}); err == nil {
		t.Fatal("no error")
	}
	if core.Conf.IsSet(key) {
		t.Errorf("the service model stayed: %v", core.Conf.Get(key))
	}
	if string(mustRead(t, orc)) != string(before) {
		t.Error("compose.orc.yml was left changed")
	}
}

// The same for a change of where the ELN gets a service.
func TestServiceUseThatCannotBeRecordedLeavesNothing(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	orc := core.WorkPath(core.InstancesWord, internal, core.OrcComposeFilename)
	before, _ := os.ReadFile(orc)
	key := core.ServiceModelKey(instName, "spectra")
	if core.Conf.IsSet(key) {
		t.Fatal("the fixture has an entry for the service")
	}
	core.Conf.SetConfigFile(core.WorkPath("missing-folder", core.DefaultConfigFilepath))
	if _, err := SetServiceUse(instName, "spectra", ServiceUse{Source: core.ServiceHere}); err == nil {
		t.Fatal("no error")
	}
	if core.Conf.IsSet(key) {
		t.Errorf("the service model stayed: %v", core.Conf.Get(key))
	}
	if after, _ := os.ReadFile(orc); string(after) != string(before) {
		t.Error("compose.orc.yml was left changed")
	}
}

// Several services are changed together: when one of them can't be, none is,
// neither in the settings and compose.orc.yml nor in the ELN's own files.
func TestServiceUsesAreChangedTogetherOrNotAtAll(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	orc := core.WorkPath(core.InstancesWord, internal, core.OrcComposeFilename)
	far := ServiceUse{core.ServiceElsewhere, "https://s.example.org"}
	state := func() string {
		content, _ := os.ReadFile(orc)
		pulled := ""
		for _, l := range core.ServiceElnLinks {
			pulled += pullin(internal, filepath.Base(l.File))
		}
		return string(content) + pulled + core.ToSprintf("%v %v", core.Conf.Get(core.ServiceModelKey(instName, "spectra")), core.Conf.Get(core.ServiceModelKey(instName, "ketchersvc")))
	}
	before := state()
	for _, c := range []struct {
		name string
		uses map[string]ServiceUse
	}{
		{"an address that is none", map[string]ServiceUse{"ketchersvc": far, "spectra": {core.ServiceElsewhere, "nowhere"}}},
		{"a core service", map[string]ServiceUse{"ketchersvc": far, "eln": {Source: core.ServiceOff}}},
		{"an unknown service", map[string]ServiceUse{"ketchersvc": far, "zzz": {Source: core.ServiceOff}}},
		{"one that goes with another", map[string]ServiceUse{"msconvert": {Source: core.ServiceOff}, "spectra": far}},
	} {
		if _, err := SetServiceUses(instName, c.uses); err == nil {
			t.Errorf("%s: no error", c.name)
		}
		if state() != before {
			t.Errorf("%s: something was changed", c.name)
		}
	}

	config := core.Conf.ConfigFileUsed()
	good := mustRead(t, config)
	core.Conf.SetConfigFile(core.WorkPath("missing-folder", core.DefaultConfigFilepath))
	var removed []string
	stubComposeRm(t, &removed)
	if _, err := SetServiceUses(instName, map[string]ServiceUse{"ketchersvc": far, "spectra": far}); err == nil {
		t.Error("no error although the settings can't be written")
	}
	if len(removed) > 0 {
		t.Errorf("containers were removed although the settings can't be written: %v", removed)
	}
	if state() != before {
		t.Error("something was changed although the settings can't be written")
	}
	core.Conf.SetConfigFile(config)
	if string(mustRead(t, config)) != string(good) {
		t.Error("the configuration file was changed")
	}

	results, err := SetServiceUses(instName, map[string]ServiceUse{"ketchersvc": far, "spectra": {Source: core.ServiceOff}})
	if err != nil {
		t.Fatal(err)
	}
	if results["ketchersvc"].Source != core.ServiceElsewhere || results["spectra"].Source != core.ServiceOff || len(results["spectra"].Warnings) == 0 {
		t.Errorf("results: %+v", results)
	}
	services, err := ListInstanceServices(instName)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, s := range services {
		got[s.Name] = s.Source
	}
	if got["ketchersvc"] != core.ServiceElsewhere || got["spectra"] != core.ServiceOff {
		t.Errorf("the services come from %v", got)
	}
}
