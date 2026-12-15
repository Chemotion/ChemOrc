package coretest

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// BaselineConfigYAML is a realistic, schema-valid chem_orc.yml as found on a
// production install: two instances, one of them carrying the optional
// shibboleth_app_id and resticPassword keys (the latter in the camelCase
// spelling restic.go writes; ValidateConfig lowercases keys
// before checking the schema), services toggles and a structured config
// block, so round-trip tests exercise the real-world shapes rather than a
// minimal one-key document.
const BaselineConfigYAML = `version: "3.0"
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
    services:
      spectra:
        enabled: true
      ketchersvc:
        enabled: false
  beta:
    name: beta-d4e5f6
    image: ptrxyz/chemotion:eln-2.1.0
    port: 4100
    accessaddress: https://eln.example.org
    shibboleth_app_id: https://eln.example.org/shibboleth
    resticPassword: s3cr3t-r3st1c
    config:
      spectra:
        - chemspectra.url=http://0.0.0.0:3007
`

// ConfigBaselineFixture points WorkDir/Conf at a fresh temp workspace (via
// CoreTestFixture), writes BaselineConfigYAML to WorkDir/chem_orc.yml, checks
// that the baseline itself passes ValidateConfig, and loads it into Conf
// exactly as InitConf would. CurrentInstance is set to the baseline's
// selected instance and restored afterwards. Returns the config file path.
func ConfigBaselineFixture(t *testing.T) string {
	t.Helper()
	CoreTestFixture(t)
	origCurrentInstance := core.CurrentInstance
	t.Cleanup(func() { core.CurrentInstance = origCurrentInstance })

	cfgPath := core.WorkDir.Join(core.DefaultConfigFilepath).String()
	if err := os.WriteFile(cfgPath, []byte(BaselineConfigYAML), 0644); err != nil {
		t.Fatalf("failed to write baseline %s: %v", core.DefaultConfigFilepath, err)
	}
	if err := core.ValidateConfig(cfgPath); err != nil {
		t.Fatalf("baseline %s is not schema-valid (fix the fixture): %v", core.DefaultConfigFilepath, err)
	}
	core.Conf.SetConfigFile(cfgPath)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatalf("failed to load baseline %s: %v", core.DefaultConfigFilepath, err)
	}
	core.CurrentInstance = core.Conf.GetString(core.JoinKey(core.StateWord, core.SelectorWord))
	return cfgPath
}

// StubDockerOK makes every Docker call succeed, so operations reach their
// config writes without a daemon.
func StubDockerOK(t *testing.T) {
	t.Helper()
	origCall, origCallDir, origExec, origExecDir := core.CallVirtualizer, core.CallVirtualizerDir, core.ExecCommand, core.ExecCommandDir
	t.Cleanup(func() {
		core.CallVirtualizer, core.CallVirtualizerDir, core.ExecCommand, core.ExecCommandDir = origCall, origCallDir, origExec, origExecDir
	})
	core.CallVirtualizer = func([]string) error { return nil }
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "volumes"):
			return []byte("alpha-a1b2c3_chemotion_app\nbeta-d4e5f6_chemotion_app\n"), nil
		case strings.Contains(joined, "pg_isready"):
			return []byte("accepting connections"), nil
		}
		return []byte("success"), nil
	}
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return core.ExecCommandDir("", stdin, name, args...)
	}
}
