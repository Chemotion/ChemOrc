package cli

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// TestConfigSetStructuredKeyValue covers the new structured-kind path of
// `instance settings config set`: setting a dotted key/value on one of the
// structured config kinds (config.ConfigKindForFilename) should persist to
// chem_orc.yml and regenerate the real on-disk file.
func TestConfigSetStructuredKeyValue(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/spectra.yml", "--key", "chemspectra.url", "--value", "http://chemspectra.local"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("config set failed: %v", err)
		}
	})
	if !strings.Contains(output, "successfully set") {
		t.Errorf("expected success message, got: %s", output)
	}

	rendered, err := config.GetInstanceConfig("testinst", "config/spectra.yml")
	if err != nil {
		t.Fatalf("failed to read rendered file: %v", err)
	}
	if !strings.Contains(rendered, "http://chemspectra.local") {
		t.Errorf("rendered file did not contain the set value, got:\n%s", rendered)
	}

	cfg, err := config.GetStructuredConfig("testinst", "spectra")
	if err != nil {
		t.Fatalf("GetStructuredConfig failed: %v", err)
	}
	chemspectra, ok := cfg["chemspectra"].(map[string]any)
	if !ok || chemspectra["url"] != "http://chemspectra.local" {
		t.Errorf("expected structured config to store chemspectra.url, got: %#v", cfg)
	}
}

// TestConfigViewStructured covers the new structured-kind path of `manage
// config view`: after a set, view should print flattened dotted key/value
// lines instead of raw file text.
func TestConfigViewStructured(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/ketcher_service.yml", "--key", "host", "--value", "dbhost"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("config set failed: %v", err)
		}
	})

	// Force a real disk round trip (write chem_orc.yml, then re-read it) so
	// this test exercises the same map shape (yaml.v3-decoded, potentially
	// map[any]any nested values) `view` sees from a freshly started real
	// process — not just the exact map[string]any Go value this process
	// happened to insert via Set().
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatalf("failed to re-read chem_orc.yml from disk: %v", err)
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "view", "config/ketcher_service.yml"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("config view failed: %v", err)
		}
	})
	if !strings.Contains(output, "host: dbhost") {
		t.Errorf("expected structured view output to contain 'host: dbhost', got:\n%s", output)
	}
}

// TestConfigDeleteStructuredKey covers the new structured-kind path of
// `manage config delete --key`: it should remove just the one key, leaving
// the rest of the structured config (and the file itself) intact, unlike
// the existing whole-file delete (config.DeleteInstanceConfig) that still
// applies when --key is omitted.
func TestConfigDeleteStructuredKey(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/indigo_service.yml", "--key", "indigo_service_url", "--value", "http://indigo.local"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("config set failed: %v", err)
		}
	})
	captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/indigo_service.yml", "--key", "other_key", "--value", "keep-me"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("config set (second key) failed: %v", err)
		}
	})

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "delete", "config/indigo_service.yml", "--key", "indigo_service_url"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("config delete failed: %v", err)
		}
	})
	if !strings.Contains(output, "has the image's value again") {
		t.Errorf("expected success message, got: %s", output)
	}

	// Same real-disk round trip as TestConfigViewStructured: read back the
	// chem_orc.yml this test's process just wrote, so the assertions below
	// exercise the exact map shape a fresh `chemOrc` process would see.
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatalf("failed to re-read chem_orc.yml from disk: %v", err)
	}

	cfg, err := config.GetStructuredConfig("testinst", "indigo_service")
	if err != nil {
		t.Fatalf("GetStructuredConfig failed: %v", err)
	}
	if _, exists := cfg["indigo_service_url"]; exists {
		t.Errorf("expected indigo_service_url to be removed, got: %#v", cfg)
	}
	if cfg["other_key"] != "keep-me" {
		t.Errorf("expected other_key to survive the single-key delete, got: %#v", cfg)
	}

	// The file itself must still exist (only the one key was removed).
	rendered, err := config.GetInstanceConfig("testinst", "config/indigo_service.yml")
	if err != nil {
		t.Fatalf("failed to read rendered file: %v", err)
	}
	if strings.TrimSpace(rendered) == "" {
		t.Error("expected the config file to still exist after a single-key delete")
	}
}

// TestConfigSetOffersRestartOnlyWhenRunningAndChanged mirrors
// TestDozzleConfigureOffersRestartOnlyWhenRunningAndChanged's exact pattern
// (cli/root_test.go) for the new structured config-set restart offer: a
// restart should be offered only when the instance was running before the
// change AND the change actually altered the rendered file.
func TestConfigSetOffersRestartOnlyWhenRunningAndChanged(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Track a single "is the instance running" bit shared between the
	// docker-compose invocations (CallVirtualizerDir) and the `ps` status
	// check (ExecCommand) InstanceStatus relies on, so InstanceRestart's
	// internal Stop-then-Start sees a consistent state.
	running := false

	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = origCallVirtualizerDir }()
	core.CallVirtualizerDir = func(_ string, args []string) error {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "up") {
			running = true
		} else if strings.Contains(argsStr, "stop") {
			running = false
		}
		return nil
	}

	origExecCommand := core.ExecCommand
	defer func() { core.ExecCommand = origExecCommand }()
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "ps") {
			if running {
				return []byte("Up 5 minutes testinst-eln-1"), nil
			}
			return []byte("Exited testinst-eln-1"), nil
		}
		return origExecCommand(stdin, name, args...)
	}

	restartConfirmAsked := false
	prompter = stubPrompter{
		confirmFn: func() bool {
			restartConfirmAsked = true
			return true
		},
	}

	// 1. Instance not running yet: even though this is a brand-new key, no
	// restart should be offered.
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/ketcher_service.yml", "--key", "url", "--value", "http://scifinder.local"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("initial set failed: %v", err)
		}
	})
	if restartConfirmAsked {
		t.Error("should not have offered a restart: instance was not running yet")
	}
	if strings.Contains(output, "Successfully started instance") {
		t.Errorf("should not have restarted, output was:\n%s", output)
	}

	// 2. Now simulate the instance running, then set the SAME value again:
	// nothing actually changed, so still no restart offer.
	running = true
	restartConfirmAsked = false
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/ketcher_service.yml", "--key", "url", "--value", "http://scifinder.local"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("unchanged re-set failed: %v", err)
		}
	})
	if restartConfirmAsked {
		t.Error("should not have offered a restart: configuration did not change")
	}
	if strings.Contains(output, "Successfully started instance") {
		t.Errorf("should not have restarted (unchanged config), output was:\n%s", output)
	}

	// 3. Still running, but this time actually change the value: a restart
	// should be offered, and (confirmFn answering yes) actually performed.
	restartConfirmAsked = false
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/ketcher_service.yml", "--key", "url", "--value", "http://scifinder.changed"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("changed re-set failed: %v", err)
		}
	})
	if !restartConfirmAsked {
		t.Error("should have offered a restart: instance is running and its config changed")
	}
	if !strings.Contains(output, "Successfully started instance") {
		t.Errorf("expected a restart to have happened, output was:\n%s", output)
	}
}

// The settings files are edited key by key: there is no way to give one as raw
// text (--file is the welcome message's).
func TestConfigSetHasNoRawTextFlags(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	for flag, want := range map[string]string{"--content": "unknown flag", "--file": "edited key by key"} {
		var err error
		captureOutput(func() {
			rootCmd.SetArgs([]string{"instance", "settings", "config", "set", "config/converter.yml", flag, "x"})
			err = rootCmd.Execute()
		})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", flag, err, want)
		}
		resetCommandFlagsRecursively(rootCmd)
	}
}

const converterImageFile = "shared:\n  :url: http://converter:4000/\n  :ext:\n    - .aif\n    - .csv\nproduction:\n  :ext:\n    - .aif\n"

func runConfig(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var err error
	out := captureOutput(func() {
		rootCmd.SetArgs(append([]string{"instance", "settings", "config"}, args...))
		err = rootCmd.Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	return out, err
}

// A key set for every environment does nothing while production has its own
// value: the command says so, and only then.
func TestASharedKeyThatProductionOverrides(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		return converterImageFile, name == "config/converter.yml", nil
	}
	for _, c := range []struct {
		key, value, section string
		warned              bool
	}{
		{"ext", "[.aif]", "shared", true},
		{"url", "http://other:4000/", "shared", false},
		{"ext", "[.cif]", "production", false},
	} {
		out, err := runConfig(t, "set", "config/converter.yml", "--key", c.key, "--value", c.value, "--section", c.section)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(out, "has its own value for ext"); got != c.warned {
			t.Errorf("%s in %s: warned = %v, want %v\n%s", c.key, c.section, got, c.warned, out)
		}
	}
}

// set and delete --key take a section; view --sections shows both apart and
// marks a shared key production has its own value for.
func TestConfigSectionsFromTheCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		return converterImageFile, name == "config/converter.yml", nil
	}

	if _, err := runConfig(t, "set", "config/converter.yml", "--key", "ext", "--value", "[.aif, .cif]", "--section", "production"); err != nil {
		t.Fatal(err)
	}
	secs, err := config.GetConfigSections("testinst", "converter")
	if err != nil {
		t.Fatal(err)
	}
	if len(secs.Shared["ext"].([]any)) != 2 || secs.Production["ext"].([]any)[1] != ".cif" {
		t.Errorf("sections = %+v", secs)
	}

	// view keeps showing what the ELN reads
	out, err := runConfig(t, "view", "config/converter.yml")
	if err != nil || !strings.Contains(out, `ext: [".aif",".cif"]`) || strings.Contains(out, "production has its own") {
		t.Errorf("view: %v\n%s", err, out)
	}
	out, err = runConfig(t, "view", "config/converter.yml", "--sections")
	if err != nil {
		t.Fatal(err)
	}
	shared := out[strings.Index(out, "shared (every"):strings.Index(out, "production (only")]
	prod := out[strings.Index(out, "production (only"):]
	if !strings.Contains(shared, `ext: [".aif",".csv"]  (production has its own)`) || !strings.Contains(shared, "url: http://converter:4000/\n") || strings.Contains(shared, "url: http://converter:4000/  (") {
		t.Errorf("shared part:\n%s", shared)
	}
	if !strings.Contains(prod, `ext: [".aif",".cif"]`) || strings.Contains(prod, "production has its own") || strings.Contains(prod, "url:") {
		t.Errorf("production part:\n%s", prod)
	}

	if _, err := runConfig(t, "delete", "config/converter.yml", "--key", "ext", "--section", "production"); err != nil {
		t.Fatal(err)
	}
	secs, _ = config.GetConfigSections("testinst", "converter")
	if got := secs.Production["ext"].([]any); len(got) != 1 || got[0] != ".aif" {
		t.Errorf("production not back to the image's: %v", got)
	}

	// negative cases
	if _, err := runConfig(t, "set", "config/converter.yml", "--key", "ext", "--value", "[.x]", "--section", "staging"); err == nil || !strings.Contains(err.Error(), "shared") || !strings.Contains(err.Error(), "production") {
		t.Errorf("bad section: %v", err)
	}
	if _, err := runConfig(t, "set", ".env", "--key", "A", "--value", "1", "--section", "shared"); err == nil {
		t.Error(".env with a section was accepted")
	}
	if _, err := runConfig(t, "delete", "config/converter.yml", "--section", "shared"); err == nil || !strings.Contains(err.Error(), "--key") {
		t.Errorf("--section without --key: %v", err)
	}
}

// TestConfigDeleteRefusesOtherPaths: `manage config delete` accepts only
// the names `instance settings config list` shows (config/<file>.yml, .env). Anything
// else is refused before the confirmation, naming the accepted ones.
func TestConfigDeleteRefusesOtherPaths(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked := false
	prompter = stubPrompter{confirmFn: func() bool { asked = true; return true }}

	for _, name := range []string{"spectra.yml", "shared/pullin/config/spectra.yml", "../chem_orc.yml"} {
		var err error
		captureOutput(func() {
			rootCmd.SetArgs([]string{"instance", "settings", "config", "delete", name})
			err = rootCmd.Execute()
		})
		if err == nil {
			t.Errorf("delete %s: no error", name)
			continue
		}
		for _, want := range []string{name, "config/spectra.yml", ".env", "instance settings config list"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("delete %s: error %q lacks %q", name, err, want)
			}
		}
	}
	if asked {
		t.Error("an unknown name was asked to be confirmed before it was refused")
	}
	if !strings.Contains(configDeleteCmd.Long, "config/<file>.yml") || !strings.Contains(configDeleteCmd.Long, ".env") {
		t.Errorf("the help doesn't say which names delete accepts: %q", configDeleteCmd.Long)
	}
}
