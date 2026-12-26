package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func welcomeFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(core.WorkPath(core.InstancesWord, "testinst-12345", core.PullinFolder, core.WelcomeMessagePath))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

func TestConfigWelcomeMessage(t *testing.T) {
	defer testSetup(t)()
	run := func(args ...string) string {
		t.Helper()
		out, err := runConfig(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	name := core.WelcomeMessageFile
	if out := run("view", name); !strings.Contains(out, "no welcome message") {
		t.Errorf("view without a message:\n%s", out)
	}
	source := filepath.Join(t.TempDir(), "message.md")
	if err := os.WriteFile(source, []byte("# Hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out := run("set", name, "--file", source); !strings.Contains(out, core.WelcomeMessageNote) || strings.Contains(out, "estart") {
		t.Errorf("set:\n%s", out)
	}
	if got := welcomeFile(t); got != "# Hello\n" {
		t.Errorf("saved %q", got)
	}

	orig := editInEditor
	defer func() { editInEditor = orig }()
	editInEditor = func(text, ext string) (string, error) {
		if ext != ".md" {
			t.Errorf("the editor got a %s file", ext)
		}
		return text + "\nMore.\n", nil
	}
	run("set", name)
	if got := welcomeFile(t); got != "# Hello\n\nMore.\n" {
		t.Errorf("edited to %q", got)
	}
	if out := run("view", name); !strings.Contains(out, "More.") {
		t.Errorf("view:\n%s", out)
	}
	if out := run("list"); !strings.Contains(out, name+": the instance has a text") {
		t.Errorf("list:\n%s", out)
	}

	// codes for a terminal in the text don't reach it
	if err := os.WriteFile(source, []byte("Safe\x1b]0;title\x07 \x1b[2Jtext\u009b2J\rX\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run("set", name, "--file", source)
	if out := run("view", name); !strings.Contains(out, "Safe text2JX\n") {
		t.Errorf("view of a text with codes: %q", out)
	}

	large := filepath.Join(t.TempDir(), "large.md")
	if err := os.WriteFile(large, bytes.Repeat([]byte("a"), core.GivenFileMaxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"set", name, "--key", "a", "--value", "b"},
		{"set", name, "--file", filepath.Join(t.TempDir(), "none.md")},
		{"set", name, "--file", filepath.Dir(source)},
		{"set", name, "--file", large},
		{"set", "config/spectra.yml", "--file", source},
		{"view", name, "--sections"},
		{"delete", name, "--key", "a"},
	} {
		if _, err := runConfig(t, args...); err == nil {
			t.Errorf("%v: no error", args)
		}
	}
	run("delete", name)
	if got := welcomeFile(t); got != "" {
		t.Errorf("left %q", got)
	}
}
