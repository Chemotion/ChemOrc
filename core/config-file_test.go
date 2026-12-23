package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/viper"
)

// A first config write (e.g. recording --airgap on a brand-new installation)
// stores quiet/debug as false but must not switch them off for the rest of
// the run: `chemOrc --airgap -q ...` must not turn interactive and fail on a
// prompt with no terminal.
func TestWriteConfigFirstRunKeepsThisRunsQuietAndDebug(t *testing.T) {
	coreTestFixture(t)
	cfgPath := WorkPath(DefaultConfigFilepath)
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
	dir := WorkPath("ro")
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

// What is written in place of a held value is not held afterwards, so
// another goroutine reading it meanwhile never sees the stored one.
func TestWriteConfigWithLeavesHeldValuesAlone(t *testing.T) {
	coreTestFixture(t)
	cfgPath := WorkPath(DefaultConfigFilepath)
	Conf.SetConfigFile(cfgPath)
	key := JoinKey(StateWord, "quiet")
	Conf.Set(key, true)
	if err := Conf.WriteConfigWith(map[string]any{key: false}); err != nil {
		t.Fatal(err)
	}
	if !Conf.GetBool(key) {
		t.Error("the held value was changed")
	}
	stored := viper.New()
	stored.SetConfigFile(cfgPath)
	if err := stored.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if stored.GetBool(key) {
		t.Error("the override was not written")
	}
}

// Removing a key edits the file under the same guards as a write: not while
// another process holds the configuration, and not over a file another
// process changed since this one read it.
func TestDeleteConfigKeyRespectsTheConfigurationGuards(t *testing.T) {
	coreTestFixture(t)
	cfgPath := WorkPath(DefaultConfigFilepath)
	content := "gui_state:\n  port: 1\nother: kept\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	Conf.SetConfigFile(cfgPath)
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	ReleaseConfigLock()

	// another process holds the lock
	held, err := AcquireGUILock()
	if err != nil {
		t.Fatal(err)
	}
	if err := DeleteConfigKey("gui_state"); !errors.Is(err, ErrConfigLocked) {
		t.Errorf("while the lock is held elsewhere: %v", err)
	}
	held.Unlock()

	// another process changed the file
	changed := content + "added: elsewhere\n"
	if err := os.WriteFile(cfgPath, []byte(changed), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := DeleteConfigKey("gui_state"); !errors.Is(err, ErrConfigLocked) {
		t.Errorf("over a changed file: %v", err)
	}
	if data, _ := os.ReadFile(cfgPath); string(data) != changed {
		t.Errorf("the file was rewritten:\n%s", data)
	}

	// read again: the key goes, from the file and from memory
	if err := Conf.Reload(); err != nil {
		t.Fatal(err)
	}
	if err := DeleteConfigKey("gui_state"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(cfgPath); strings.Contains(string(data), "gui_state") || !strings.Contains(string(data), "added: elsewhere") {
		t.Errorf("the file:\n%s", data)
	}
	if Conf.IsSet("gui_state") || Conf.ChangedOnDisk() {
		t.Error("memory and file disagree after the removal")
	}
}

// Without a configuration file there is nowhere to put the lock files: the
// write is refused instead of leaving them in the current folder.
func TestWriteConfigWithoutAFileLeavesNoLockFiles(t *testing.T) {
	coreTestFixture(t)
	Conf.SetConfigFile("")
	t.Chdir(t.TempDir())
	if err := WriteConfig(false); err == nil {
		t.Fatal("WriteConfig wrote without a configuration file")
	}
	entries, _ := os.ReadDir(".")
	if len(entries) != 0 {
		t.Errorf("the refused write left %d files in the current folder", len(entries))
	}
}
