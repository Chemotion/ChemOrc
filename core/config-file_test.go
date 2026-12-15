package core

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/viper"
)

// A first config write (e.g. recording --airgap on a brand-new installation)
// stores quiet/debug as false but must not switch them off for the rest of
// the run: `chemOrc --airgap -q ...` must not turn interactive and fail on a
// prompt with no terminal.
func TestWriteConfigFirstRunKeepsThisRunsQuietAndDebug(t *testing.T) {
	coreTestFixture(t)
	cfgPath := WorkDir.Join(DefaultConfigFilepath).String()
	Conf.SetConfigFile(cfgPath)
	Conf.Set(JoinKey(StateWord, "quiet"), true)
	Conf.Set(JoinKey(StateWord, "debug"), true)

	if err := WriteConfig(true); err != nil {
		t.Fatalf("WriteConfig: %v", err)
	}

	if !Conf.GetBool(JoinKey(StateWord, "quiet")) || !Conf.GetBool(JoinKey(StateWord, "debug")) {
		t.Errorf("quiet/debug switched off in memory after a first-run write")
	}
	stored := viper.New()
	stored.SetConfigFile(cfgPath)
	if err := stored.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if stored.GetBool(JoinKey(StateWord, "quiet")) || stored.GetBool(JoinKey(StateWord, "debug")) {
		t.Errorf("first-run write stored this run's quiet/debug in %s", cfgPath)
	}
}

// A setting whose write failed is not kept in memory: the dashboard runs on,
// and a later operation must not act on what was never saved (a backup key
// recorded in memory only, whose key file was already removed).
func TestReplaceAndWriteKeepsTheOldValueWhenTheWriteFails(t *testing.T) {
	coreTestFixture(t)
	dir := WorkDir.Join("ro").String()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(dir, DefaultConfigFilepath)
	if err := os.WriteFile(cfgPath, []byte("instances:\n  alpha:\n    backup_encryption:\n      recipient: old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	Conf.SetConfigFile(cfgPath)
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if os.WriteFile(filepath.Join(dir, "probe"), nil, 0o644) == nil {
		t.Skip("the folder is still writable (running as root)")
	}
	key := "instances.alpha.backup_encryption"
	if err := ReplaceAndWrite(key, map[string]any{"recipient": "new"}); err == nil {
		t.Fatal("the write into a read-only folder succeeded")
	}
	if got := Conf.GetString(key + ".recipient"); got != "old" {
		t.Errorf("recipient in memory after the failed write = %q, want the old one", got)
	}
	if err := ReplaceAndWrite("instances.alpha.fresh", "x"); err == nil || Conf.IsSet("instances.alpha.fresh") {
		t.Errorf("a new key stays in memory after a failed write: %v", err)
	}
}
