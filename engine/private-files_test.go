package engine

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	composepkg "github.com/Chemotion/chemOrc/engine/compose"
	"github.com/rs/zerolog"
	"github.com/spf13/viper"
)

// chem_orc.yml holds the GUI session token (gui_state) and restic passwords.
// The fixture writes it 0644, as older chemOrc versions left it; any config
// write must leave it readable by its owner only.
func TestWriteConfigMakesConfigOwnerOnly(t *testing.T) {
	configRoundTrip(t, func() error { return core.PersistAirgap(true) },
		func(t *testing.T, _ *viper.Viper) {
			assertOwnerOnly(t, core.Conf.ConfigFileUsed())
		})
}

func TestClearGUIStateMakesConfigOwnerOnly(t *testing.T) {
	coretest.CoreTestFixture(t)
	cfgPath := core.WorkDir.Join(core.DefaultConfigFilepath).String()
	content := coretest.BaselineConfigYAML + "gui_state:\n  port: 24366\n  token: alpha-beta-gamma-delta\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfgPath)

	if err := core.ClearGUIState(); err != nil {
		t.Fatalf("ClearGUIState: %v", err)
	}
	data, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(data), "gui_state") {
		t.Errorf("gui_state not removed:\n%s", data)
	}
	assertOwnerOnly(t, cfgPath)
}

// The dashboard URL and the headless connect command carry the session token
// and must reach the user, but chem_orc.log is served by the dashboard and
// mirrored by `gui connect`, so the logged copy must not contain it.
func TestInfoWithSecretKeepsSecretOutOfLog(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true) // keep the test's stdout clean
	origLog := core.ZLog
	t.Cleanup(func() { core.ZLog = origLog })
	var buf bytes.Buffer
	core.ZLog = zerolog.New(&buf)

	core.InfoWithSecret("Opening browser to http://localhost:1/?token=apple-pear-plum-fig...", "apple-pear-plum-fig")

	logged := buf.String()
	if strings.Contains(logged, "apple-pear-plum-fig") {
		t.Errorf("token reached the log: %s", logged)
	}
	if !strings.Contains(logged, "?token=<redacted>") {
		t.Errorf("logged message lost its context: %s", logged)
	}
}

func assertOwnerOnly(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if mode := info.Mode().Perm(); mode != core.PrivateFileMode {
		t.Errorf("%s has mode %o, want %o", path, mode, core.PrivateFileMode)
	}
}

// compose.orc.yml holds the instance's SECRET_KEY_BASE and
// OTP_SECRET_KEY. chemCLI 0.2 leaves its file 0644; the next
// write must leave it readable by its owner only.
func TestWriteOverrideComposeMakesOverrideOwnerOnly(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "accessAddress"), "http://localhost:4000")
	instDir := core.WorkDir.Join(core.InstancesWord, "web-123")
	if err := os.MkdirAll(instDir.String(), 0755); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  worker:\n    image: complat/chemotion:eln-4.0.2\n"
	if err := os.WriteFile(instDir.Join(core.ComposeFilename).String(), []byte(compose), 0644); err != nil {
		t.Fatal(err)
	}
	overridePath := instDir.Join(core.OrcComposeFilename).String()
	if err := os.WriteFile(overridePath, []byte("services:\n  eln:\n    environment:\n      - OTP_SECRET_KEY=x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := composepkg.WriteOverrideCompose("web", map[string]string{"name": "web-123", "accessAddress": "http://localhost:4000"}); err != nil {
		t.Fatal(err)
	}
	assertOwnerOnly(t, overridePath)
}
