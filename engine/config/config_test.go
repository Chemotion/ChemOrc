package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"go.yaml.in/yaml/v3"
)

func TestInstanceConfigsCore(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	// Mock global state
	origWorkDir := core.WorkDir
	origConf := core.Conf
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
	}()

	instName := "testcfg"
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), "testcfg-123")
	instDir := core.WorkPath(core.InstancesWord, "testcfg-123")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
	}

	// 1. List configs (should all show as exists = false initially)
	configs, err := ListInstanceConfigs(instName)
	if err != nil {
		t.Fatalf("ListInstanceConfigs failed: %v", err)
	}
	if want := len(ServiceElnLinkFiles()) + len(ownerlessFiles); len(configs) != want {
		t.Errorf("Expected %d editable config files, got %d", want, len(configs))
	}
	for _, c := range configs {
		if c.Exists {
			t.Errorf("Expected config %s to not exist initially", c.Name)
		}
	}

	// 2. Write database.yml
	dbContent := "production:\n  adapter: postgresql"
	err = WriteInstanceConfig(instName, "config/indigo_service.yml", dbContent)
	if err != nil {
		t.Fatalf("WriteInstanceConfig failed: %v", err)
	}

	// 3. Verify existence and read content
	configs, err = ListInstanceConfigs(instName)
	if err != nil {
		t.Fatalf("ListInstanceConfigs failed: %v", err)
	}
	foundDb := false
	for _, c := range configs {
		if c.Name == "config/indigo_service.yml" {
			foundDb = true
			if !c.Exists {
				t.Errorf("Expected config/indigo_service.yml to exist")
			}
		}
	}
	if !foundDb {
		t.Errorf("config/indigo_service.yml not found in configs list")
	}

	readContent, err := GetInstanceConfig(instName, "config/indigo_service.yml")
	if err != nil {
		t.Fatalf("GetInstanceConfig failed: %v", err)
	}
	if readContent != dbContent {
		t.Errorf("Expected content %q, got %q", dbContent, readContent)
	}

	// 4. Test path traversal rejection (sandbox validation)
	err = WriteInstanceConfig(instName, "../malicious.yml", "malicious")
	if err == nil {
		t.Errorf("Expected path traversal attempt to return an error, got nil")
	}

	_, err = GetInstanceConfig(instName, "config/nonexistent.yml")
	if err == nil {
		t.Errorf("Expected reading unallowed file to return an error, got nil")
	}

	// 5. Delete database.yml: the image's file goes back into the app volume
	stubImage(t, map[string]string{"config/indigo_service.yml": "production:\n  adapter: postgresql\n"})
	err = DeleteInstanceConfig(instName, "config/indigo_service.yml")
	if err != nil {
		t.Fatalf("DeleteInstanceConfig failed: %v", err)
	}

	configs, err = ListInstanceConfigs(instName)
	if err != nil {
		t.Fatalf("ListInstanceConfigs failed: %v", err)
	}
	for _, c := range configs {
		if c.Name == "config/indigo_service.yml" && c.Exists {
			t.Errorf("Expected config/indigo_service.yml to be deleted")
		}
	}
}

func TestConfigKindForFilename(t *testing.T) {
	cases := []struct {
		filename string
		wantKind string
		wantOK   bool
	}{
		{"config/spectra.yml", "spectra", true},
		{"config/ketcher_service.yml", "ketcher_service", true},
		{"config/indigo_service.yml", "indigo_service", true},
		{"config/sds_text_service.yml", "sds_text_service", true},
		{".env", "env", true},
		// kept by chemOrc, not edited through the config commands
		{"config/scifinder_n.yml", "", false},
		{"config/database.yml", "", false},
		{"config/datacollectors.yml", "", false},
		{"config/structure_editors.yml", "", false},
		{"config/profile_default.yml", "", false},
		{"config/ui_components.yml", "", false},
		// user_props.yml is left out (!ruby/regexp)
		{"config/user_props.yml", "", false},
		{"config/converter.yml", "converter", true},
		{"not/a/real/filename.yml", "", false},
	}
	for _, c := range cases {
		kind, ok := ConfigKindForFilename(c.filename)
		if kind != c.wantKind || ok != c.wantOK {
			t.Errorf("ConfigKindForFilename(%q) = (%q, %v), want (%q, %v)", c.filename, kind, ok, c.wantKind, c.wantOK)
		}
	}
}

func TestStructuredConfigDoesNotAffectServices(t *testing.T) {
	// This design is explicitly additive: instances.<name>.services must
	// stay exactly as the service model left it, untouched by any of the
	// instances.<name>.config machinery.
	givenName, internalName := "servicesinst", "servicesinst-123"
	coretest.SpectraConfigTestFixture(t, givenName, internalName, "")
	stubImage(t, nil)

	core.SetServiceModel(givenName, "spectra", core.ServiceModel{Enabled: false, Image: "complat/chemotion:spectra-4.0.1"})
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("failed to write services state: %v", err)
	}

	if _, err := SetStructuredConfigValue(givenName, "spectra", "chemspectra.url", "http://0.0.0.0:3007", ""); err != nil {
		t.Fatalf("SetStructuredConfigValue failed: %v", err)
	}

	if models, err := core.ServiceModels(givenName); err != nil || models["spectra"] != (core.ServiceModel{Enabled: false, Image: "complat/chemotion:spectra-4.0.1"}) {
		t.Errorf("expected services.spectra to stay as it was, untouched by config edits, got %+v (%v)", models, err)
	}
}

func TestGetEmbeddedCompose(t *testing.T) {
	origFS := DefaultConfigsFS
	DefaultConfigsFS = nil
	defer func() { DefaultConfigsFS = origFS }()

	_, err := GetEmbeddedCompose()
	if err == nil {
		t.Errorf("Expected error when DefaultConfigsFS is nil, got nil")
	}

	DefaultConfigsFS = fstest.MapFS{
		"payload/compose.yml": &fstest.MapFile{
			Data: []byte("services:\n  db:\n    image: postgres"),
		},
	}
	content, err := GetEmbeddedCompose()
	if err != nil {
		t.Fatalf("Unexpected error: %v", err)
	}
	if !strings.Contains(content, "postgres") {
		t.Errorf("Expected mock content, got %q", content)
	}
}

// Structured .env editing must keep variable names exactly: Viper lowercases
// map keys, so .env content stored as a map came back as public_url=... and
// the rendered file set variables the ELN never reads. It is stored as a list
// of KEY=VALUE strings instead.
func TestStructuredEnvKeepsVariableNameCase(t *testing.T) {
	origWorkDir, origConf := core.WorkDir, core.Conf
	t.Cleanup(func() { core.WorkDir, core.Conf = origWorkDir, origConf })
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()

	cfgPath := core.WorkPath(core.DefaultConfigFilepath)
	yml := `version: "3.0"
cli_state:
  selected: alpha
  quiet: false
  debug: false
  version: 3.0.0
  first_port: 4000
instances:
  alpha:
    name: alpha-a1b2c3
    image: complat/chemotion:eln-4.0.2
    port: 4000
    accessaddress: http://localhost:4000
`
	if err := os.WriteFile(cfgPath, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	envDir := core.WorkPath(core.InstancesWord, "alpha-a1b2c3", "shared", "pullin")
	if err := core.MkdirAllDefault(envDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(envDir, ".env"), []byte("SECRET_KEY_BASE='abc'\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfgPath)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}

	if _, err := SetStructuredConfigValue("alpha", "env", "PUBLIC_URL", "https://eln.example.org", ""); err != nil {
		t.Fatalf("SetStructuredConfigValue: %v", err)
	}

	cfg, err := GetStructuredConfig("alpha", "env")
	if err != nil {
		t.Fatal(err)
	}
	if cfg["PUBLIC_URL"] != "https://eln.example.org" || cfg["SECRET_KEY_BASE"] != "abc" {
		t.Errorf("GetStructuredConfig(env) = %v, want PUBLIC_URL and SECRET_KEY_BASE with their case", cfg)
	}

	rendered, err := os.ReadFile(core.JoinPath(envDir, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PUBLIC_URL='https://eln.example.org'", "SECRET_KEY_BASE='abc'"} {
		if !strings.Contains(string(rendered), want) {
			t.Errorf("rendered .env lacks %q:\n%s", want, rendered)
		}
	}

	if err := core.ValidateConfig(cfgPath); err != nil {
		data, _ := os.ReadFile(cfgPath)
		t.Fatalf("chem_orc.yml doesn't validate: %v\n%s", err, data)
	}
	data, _ := os.ReadFile(cfgPath)
	var doc struct {
		Instances map[string]struct {
			Config map[string]any `yaml:"config"`
		} `yaml:"instances"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(toStrings(doc.Instances["alpha"].Config["env"]), "\n"), "PUBLIC_URL=https://eln.example.org") {
		t.Errorf("chem_orc.yml doesn't store PUBLIC_URL with its case:\n%s", data)
	}

	inst, err := core.GetInstance("alpha")
	if err != nil || inst.Name != "alpha-a1b2c3" {
		t.Errorf("GetInstance after an env edit = %+v, %v", inst, err)
	}
}

func toStrings(v any) []string {
	list, _ := v.([]any)
	out := make([]string, 0, len(list))
	for _, item := range list {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// A dry run leaves the held configuration as it was: what a set or a delete
// would record is not kept in memory, where a long-running dashboard would
// go on to write it.
func TestDryRunKeepsTheRecordedConfig(t *testing.T) {
	origWorkDir, origConf := core.WorkDir, core.Conf
	t.Cleanup(func() { core.WorkDir, core.Conf = origWorkDir, origConf })
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	cfgPath := core.WorkPath(core.DefaultConfigFilepath)
	yml := "version: \"3.0\"\ncli_state:\n  selected: alpha\n  quiet: false\n  debug: false\n  version: 3.0.0\n  first_port: 4000\ninstances:\n  alpha:\n    name: alpha-a1b2c3\n    image: complat/chemotion:eln-4.0.2\n    port: 4000\n    accessaddress: http://localhost:4000\n"
	if err := os.WriteFile(cfgPath, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	envDir := core.WorkPath(core.InstancesWord, "alpha-a1b2c3", "shared", "pullin")
	if err := core.MkdirAllDefault(envDir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(envDir, ".env"), []byte("SECRET_KEY_BASE='abc'\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfgPath)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	before := core.Conf.Get(recordKey("alpha", "env"))
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	defer core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)
	if _, err := SetStructuredConfigValue("alpha", "env", "PUBLIC_URL", "https://eln.example.org", ""); err != nil {
		t.Fatal(err)
	}
	if after := core.Conf.Get(recordKey("alpha", "env")); !reflect.DeepEqual(before, after) {
		t.Errorf("a dry run recorded %v (was %v)", after, before)
	}
}
