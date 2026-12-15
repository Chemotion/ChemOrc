package core

import (
	"os"
	"strings"
	"testing"
)

// The model round-trips through chem_orc.yml and passes the schema.
func TestServiceModelRoundTrip(t *testing.T) {
	coreTestFixture(t)
	Conf.SetConfigFile(WorkDir.Join(DefaultConfigFilepath).String())
	Conf.Set("version", VersionConfig)
	Conf.Set(JoinKey(StateWord, "version"), "test")
	Conf.Set(JoinKey(InstancesWord, "alpha", "name"), "alpha-1")
	want := ServiceModel{Enabled: true, Image: "complat/chemotion:spectra-4.0.1", PreviousImage: "complat/chemotion:spectra-4.0.0", Unsupported: true}
	SetServiceModel("alpha", "spectra", want)
	SetServiceModel("alpha", "converter", ServiceModel{Enabled: false})
	if err := WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	if err := ValidateConfig(Conf.ConfigFileUsed()); err != nil {
		t.Fatalf("schema: %v", err)
	}
	Conf = NewSafeViper()
	Conf.SetConfigFile(WorkDir.Join(DefaultConfigFilepath).String())
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	models, err := ServiceModels("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if models["spectra"] != want || models["converter"] != (ServiceModel{}) {
		t.Errorf("models %+v", models)
	}
	raw, _ := os.ReadFile(Conf.ConfigFileUsed())
	if strings.Contains(string(raw), "converter:\n                image") || strings.Contains(string(raw), "unsupported: false") {
		t.Errorf("empty fields written:\n%s", raw)
	}
}

// Going back to the default image clears image from the file: a rollback
// to the default, or an upgrade dropping a pin, left the old image in
// chem_orc.yml (Viper's Set of a smaller map doesn't remove the key), and
// compose.orc.yml kept running the pinned image.
func TestServiceModelClearedImageLeavesTheFile(t *testing.T) {
	coreTestFixture(t)
	path := WorkDir.Join(DefaultConfigFilepath).String()
	Conf.SetConfigFile(path)
	Conf.Set("version", VersionConfig)
	Conf.Set(JoinKey(StateWord, "version"), "test")
	Conf.Set(JoinKey(InstancesWord, "alpha", "name"), "alpha-1")
	SetServiceModel("alpha", "spectra", ServiceModel{Enabled: true, Image: "ptrxyz/chemotion:spectra-3.1.2", Unsupported: true})
	if err := WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	Conf = NewSafeViper()
	Conf.SetConfigFile(path)
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	Conf.Set(JoinKey(InstancesWord, "alpha", "port"), 4000) // a real run Sets under the section first
	want := ServiceModel{Enabled: true, PreviousImage: "ptrxyz/chemotion:spectra-3.1.2"}
	SetServiceModel("alpha", "spectra", want)
	if err := WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	Conf = NewSafeViper()
	Conf.SetConfigFile(path)
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	models, err := ServiceModels("alpha")
	if err != nil {
		t.Fatal(err)
	}
	if models["spectra"] != want || Conf.GetInt(JoinKey(InstancesWord, "alpha", "port")) != 4000 {
		t.Errorf("spectra %+v, port %d", models["spectra"], Conf.GetInt(JoinKey(InstancesWord, "alpha", "port")))
	}
}
