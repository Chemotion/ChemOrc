package core

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func updateConfigTest(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	origConf, origWorkDir := Conf, WorkDir
	Conf, WorkDir = NewSafeViper(), "."
	t.Cleanup(func() { Conf, WorkDir = origConf, origWorkDir })
	start := "version: \"3.0\"\ncli_state:\n  quiet: false\n  selected: one\ninstances:\n  one:\n    name: one-x\n    extra:\n      a: 1\n      b: 2\n"
	if err := os.WriteFile("chem_orc.yml", []byte(start), 0o600); err != nil {
		t.Fatal(err)
	}
	Conf.SetConfigFile("chem_orc.yml")
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	flags := pflag.NewFlagSet("x", pflag.ContinueOnError)
	flags.Bool("quiet", false, "")
	if err := Conf.BindPFlag("cli_state.quiet", flags.Lookup("quiet")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("kept", []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
}

func change(c *ConfigChange) error {
	return errors.Join(
		c.Set("cli_state.selected", "two"),
		c.Set("instances.two.name", "two-x"),
		c.Set("instances.one.extra", map[string]any{"a": 5}),
		c.Remove("instances.one.name"),
		c.WriteFile("kept", []byte("new"), 0o600),
		c.WriteFile("made", []byte("new"), 0o600),
		c.KeepFile("by-others"),
		os.WriteFile("by-others", []byte("new"), 0o600))
}

// A change that works is in memory and in the file, a smaller map included.
func TestUpdateConfigWritesTheWholeChange(t *testing.T) {
	updateConfigTest(t)
	if err := UpdateConfig(change); err != nil {
		t.Fatal(err)
	}
	stored, err := ReadYAML("chem_orc.yml")
	if err != nil {
		t.Fatal(err)
	}
	for name, get := range map[string]func(string) string{"memory": Conf.GetString, "the file": stored.GetString} {
		if get("cli_state.selected") != "two" || get("instances.two.name") != "two-x" || get("instances.one.extra.a") != "5" || get("instances.one.extra.b") != "" || get("instances.one.name") != "" {
			t.Errorf("%s does not have the change: %v", name, Conf.GetStringMap("instances"))
		}
	}
	if b, _ := os.ReadFile("made"); string(b) != "new" {
		t.Error("the file that goes with it was not written")
	}
}

// Whatever fails, nothing of the change is left, and what was set by others
// meanwhile is.
func TestUpdateConfigUndoesAFailedChange(t *testing.T) {
	broken := errors.New("broken")
	for name, run := range map[string]func(t *testing.T) error{
		"the change fails": func(*testing.T) error {
			return UpdateConfig(func(c *ConfigChange) error {
				_ = change(c)
				Conf.Set("telemetry.failures", 3)
				return broken
			})
		},
		"the write fails": func(t *testing.T) error {
			return UpdateConfig(func(c *ConfigChange) error {
				Conf.Set("telemetry.failures", 3)
				before, _ := os.ReadFile("chem_orc.yml")
				t.Cleanup(func() { _ = os.WriteFile("chem_orc.yml", before, 0o600) })
				if err := os.WriteFile("chem_orc.yml", []byte("a: [\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				return change(c)
			})
		},
		"a panic": func(*testing.T) (err error) {
			defer func() { err, _ = recover().(error) }()
			return UpdateConfig(func(c *ConfigChange) error {
				_ = change(c)
				Conf.Set("telemetry.failures", 3)
				panic(broken)
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			updateConfigTest(t)
			if err := run(t); err == nil {
				t.Fatal("no error")
			}
			if Conf.GetString("cli_state.selected") != "one" || Conf.GetString("instances.one.name") != "one-x" || Conf.GetInt("instances.one.extra.b") != 2 || Conf.GetInt("instances.one.extra.a") != 1 || Conf.IsSet("instances.two") {
				t.Errorf("the settings are not as before: %v, selected %s", Conf.GetStringMap("instances"), Conf.GetString("cli_state.selected"))
			}
			if Conf.GetInt("telemetry.failures") != 3 {
				t.Error("a setting of someone else was undone")
			}
			b, _ := os.ReadFile("kept")
			info, _ := os.Stat("kept")
			if string(b) != "old" || info.Mode().Perm() != 0o640 {
				t.Errorf("the file has %q, mode %v", b, info.Mode())
			}
			if _, err := os.Stat("made"); err == nil {
				t.Error("the new file is still there")
			}
			if _, err := os.Stat("by-others"); err == nil {
				t.Error("the file other code wrote is still there")
			}
		})
	}
}

// What other code set is put back when its key was noted first.
func TestUpdateConfigUndoesWhatOtherCodeSet(t *testing.T) {
	updateConfigTest(t)
	err := UpdateConfig(func(c *ConfigChange) error {
		for _, key := range []string{"instances.one.extra", "instances.one.added"} {
			c.KeepSetting(key)
		}
		Conf.Set("instances.one.extra.a", 7)
		Conf.Set("instances.one.added", "x")
		return errors.New("broken")
	})
	if err == nil || Conf.GetInt("instances.one.extra.a") != 1 || Conf.GetInt("instances.one.extra.b") != 2 || Conf.IsSet("instances.one.added") {
		t.Errorf("err %v, the settings are not as before: %v", err, Conf.GetStringMap("instances"))
	}
}

// A dry run writes neither the configuration nor the files.
func TestUpdateConfigInADryRunWritesNothing(t *testing.T) {
	updateConfigTest(t)
	Conf.Set(JoinKey(StateWord, "dry-run"), true)
	if !DryRun() {
		t.Skip("not a dry run")
	}
	before, _ := os.ReadFile("chem_orc.yml")
	if err := UpdateConfig(change); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile("chem_orc.yml")
	kept, _ := os.ReadFile("kept")
	if string(after) != string(before) || string(kept) != "old" || strings.Contains(string(after), "two") {
		t.Error("a dry run wrote a file")
	}
}
