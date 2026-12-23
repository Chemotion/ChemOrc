package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateConfigRejectsBadValues(t *testing.T) {
	dir := t.TempDir()
	write := func(body string) string {
		p := filepath.Join(dir, "chem_orc.yml")
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := ValidateConfig(write("version: \"3\"\ncli_state:\n  debug: true\n  first_port: 4000\n")); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	// The key an earlier release candidate stored: read, and not used.
	if err := ValidateConfig(write("version: \"3\"\ncli_state:\n  accept-rootful-docker: true\n")); err != nil {
		t.Fatalf("a file with accept-rootful-docker rejected: %v", err)
	}
	err := ValidateConfig(write("cli_state:\n  debug: \"yes\"\n  first_port: 4000.5\n  surprise: 1\n"))
	if err == nil || !strings.Contains(err.Error(), "validation errors") || !strings.Contains(err.Error(), "cli_state.debug") {
		t.Fatalf("bad config error = %v, want validation errors naming cli_state.debug", err)
	}
	if err := ValidateConfig(write("a: [unclosed")); err == nil || !strings.Contains(err.Error(), "invalid YAML") {
		t.Fatalf("bad YAML error = %v", err)
	}
}

// What the sticky flags and the start choice store must pass the schema the
// next run checks chem_orc.yml against, or that run can't start.
func TestStoredChoicesPassTheSchema(t *testing.T) {
	coreTestFixture(t)
	cfgPath := WorkPath(DefaultConfigFilepath)
	Conf.SetConfigFile(cfgPath)
	for _, persist := range []func() error{
		func() error { return PersistStartTextMenu(true) },
		func() error { return PersistAirgap(true) },
		func() error { return PersistAccessible(true) },
	} {
		if err := persist(); err != nil {
			t.Fatal(err)
		}
		if err := ValidateConfig(cfgPath); err != nil {
			t.Fatalf("the stored file fails the schema: %v", err)
		}
	}
}

// An instance kept out of the proxy passes the schema; the mark is a boolean.
func TestNoProxyMarkPassesTheSchema(t *testing.T) {
	dir := t.TempDir()
	write := func(value string) string {
		p := filepath.Join(dir, "chem_orc.yml")
		body := "version: \"3\"\ncli_state:\n  first_port: 4000\ninstances:\n  alpha:\n    name: alpha-a1b2c3\n    accessAddress: http://eln.example.org:4000\n    port: 4000\n    " + NoProxyKey + ": " + value + "\n"
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := ValidateConfig(write("true")); err != nil {
		t.Fatalf("the mark is refused: %v", err)
	}
	if err := ValidateConfig(write("\"yes\"")); err == nil {
		t.Error("a mark that is no boolean passed")
	}
}

// TestConfigSchemaInAnyFolder: the name of the folder chemOrc runs in is no
// part of an address, so a "%" in it doesn't matter.
func TestConfigSchemaInAnyFolder(t *testing.T) {
	for _, name := range []string{"odd (100%) x", "a%20b", "plain #1"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		t.Chdir(dir)
		if _, err := compiledConfigSchema(); err != nil {
			t.Errorf("in %q: %v", name, err)
		}
	}
}
