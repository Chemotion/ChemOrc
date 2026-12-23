package engine

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/patch"
	"go.yaml.in/yaml/v3"
)

// Removing one instance must leave the others' config exactly as it was:
// unmarshalling every instance into map[string]Instance and setting that
// back would write Go field names (shibbolethappid — rejected by the schema,
// so every later command failed) and dropped keys the struct doesn't declare
// (resticPassword — orphaning the instance's restic repository).
func TestInstanceRemoveKeepsOtherInstancesConfigIntact(t *testing.T) {
	origWorkDir, origConf, origCall := core.WorkDir, core.Conf, core.CallVirtualizerDir
	t.Cleanup(func() { core.WorkDir, core.Conf, core.CallVirtualizerDir = origWorkDir, origConf, origCall })
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	// the project's networks of both modes (compose down removes only the
	// current files' ones): all of them are removed
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	var removedNetworks []string
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case len(args) > 1 && args[0] == "network" && args[1] == "ls":
			if !slices.Contains(args, "label=com.docker.compose.project=alpha-a1b2c3") {
				t.Errorf("networks not filtered by the project: %v", args)
			}
			return []byte("alpha-a1b2c3_link-eln-worker-db|link-eln-worker-db\nalpha-a1b2c3_egress-eln-worker|egress-eln-worker\n"), nil
		case len(args) > 1 && args[0] == "network" && args[1] == "rm":
			removedNetworks = append(removedNetworks, args[2])
			return nil, nil
		}
		t.Errorf("unexpected docker call %v", args)
		return nil, nil
	}
	t.Cleanup(func() {
		if want := []string{"alpha-a1b2c3_link-eln-worker-db", "alpha-a1b2c3_egress-eln-worker"}; !slices.Equal(removedNetworks, want) {
			t.Errorf("removed networks %v, want %v", removedNetworks, want)
		}
	})

	cfgPath := core.WorkPath(core.DefaultConfigFilepath)
	yml := `version: "3.0"
cli_state:
  selected: beta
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
  beta:
    name: beta-d4e5f6
    image: complat/chemotion:eln-4.0.2
    port: 4100
    accessaddress: https://eln.example.org
    shibboleth_app_id: https://eln.example.org/shibboleth
    resticPassword: s3cr3t-r3st1c
`
	if err := os.WriteFile(cfgPath, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfgPath)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	// what the patch feed check found for both
	feedState := `{"instances":{"alpha":{"eln":"4.0.2"},"beta":{"eln":"4.0.2"}}}`
	if err := os.WriteFile(core.WorkPath(core.PatchFeedStateFilename), []byte(feedState), 0600); err != nil {
		t.Fatal(err)
	}

	if err := InstanceRemove("alpha", false); err != nil {
		t.Fatalf("InstanceRemove: %v", err)
	}
	if st := patch.ReadFeedState(); len(st.Instances) != 1 || st.Instances["beta"].ELN != "4.0.2" {
		t.Errorf("patch feed state after the removal: %+v, want beta only", st.Instances)
	}

	if err := core.ValidateConfig(cfgPath); err != nil {
		data, _ := os.ReadFile(cfgPath)
		t.Fatalf("chem_orc.yml no longer validates after removing an instance: %v\n%s", err, data)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Instances map[string]map[string]any `yaml:"instances"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if _, still := doc.Instances["alpha"]; still {
		t.Errorf("alpha still in chem_orc.yml:\n%s", data)
	}
	beta := doc.Instances["beta"]
	for key, want := range map[string]string{
		"name":              "beta-d4e5f6",
		"shibboleth_app_id": "https://eln.example.org/shibboleth",
		"resticpassword":    "s3cr3t-r3st1c",
	} {
		if got, _ := beta[key].(string); got != want {
			t.Errorf("beta.%s = %q, want %q; file:\n%s", key, got, want, data)
		}
	}
}

// A real run Sets values under instances before it removes one (the
// selection, an image, a mark); the removed section must not come back from
// the file chem_orc.yml was read from, in this write or a later one.
func TestInstanceRemoveForgetsTheSectionReadFromTheFile(t *testing.T) {
	origWorkDir, origConf, origCall, origExec := core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand = origWorkDir, origConf, origCall, origExec
	})
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }

	cfgPath := core.WorkPath(core.DefaultConfigFilepath)
	yml := `version: "3.0"
cli_state:
  selected: beta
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
  beta:
    name: beta-d4e5f6
    image: complat/chemotion:eln-4.0.2
    port: 4100
    accessaddress: http://localhost:4100
`
	if err := os.WriteFile(cfgPath, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfgPath)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "image"), "complat/chemotion:eln-4.0.3")

	if _, err := RemoveInstance("alpha", false, true); err != nil {
		t.Fatalf("RemoveInstance: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "beta", "port"), 4101) // a later write
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Instances map[string]map[string]any `yaml:"instances"`
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if _, back := doc.Instances["alpha"]; back || doc.Instances["beta"]["port"] != 4101 {
		t.Errorf("chem_orc.yml after removing alpha:\n%s", data)
	}
}

// When the containers cannot be removed the instance stays, so its backups
// must be back where they were, not in a folder of a removed instance.
func TestInstanceRemoveReturnsBackupsWhenDownFails(t *testing.T) {
	origWorkDir, origConf, origCall, origExec := core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand = origWorkDir, origConf, origCall, origExec
	})
	core.WorkDir = t.TempDir()
	core.Conf = core.NewSafeViper()
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	core.CallVirtualizerDir = func(_ string, args []string) error {
		if slices.Contains(args, "down") {
			return os.ErrPermission
		}
		return nil
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "name"), "alpha-a1b2c3")
	backups := core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3", "backup")
	if err := core.MkdirAllDefault(backups); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(backups, "one.tar"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	keptIn, err := RemoveInstance("alpha", false, false)
	if err == nil {
		t.Fatal("expected the removal to fail")
	}
	if keptIn != "" {
		t.Errorf("backups reported in %s", keptIn)
	}
	if _, statErr := os.Stat(core.JoinPath(backups, "one.tar")); statErr != nil {
		t.Errorf("backup not back in place: %v", statErr)
	}
	left, _ := filepath.Glob(core.WorkPath(core.InstancesWord, "*"+core.RemovedFolderInfix+"*"))
	if len(left) != 0 {
		t.Errorf("aside folder left: %v", left)
	}
}
