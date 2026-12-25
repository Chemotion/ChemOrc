package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// TestIsAllowedWorkspacePath locks in the path-traversal/allow-list guard
// used by `workspace view`/`workspace edit` before any os.ReadFile/WriteFile
// call. This is a real security boundary (arbitrary file read/write via a
// user-supplied path) with no prior test coverage at all — TestWorkspaceListCLI
// and TestWorkspaceViewCLI (below) only cover the happy path.
func TestIsAllowedWorkspacePath(t *testing.T) {
	cases := []struct {
		path    string
		allowed bool
	}{
		{"chem_orc.yml", true},
		{"chem_orc.debug.yml", true},
		{"chem_cli.debug.yml", true},
		{"foo.log", true},
		{"instances/testinst-12345/compose.yml", true},
		{"instances/anything/deep/path.txt", true},
		{".", false},
		{"..", false},
		{"../etc/passwd", false},
		{"../../etc/passwd", false},
		{"/etc/passwd", false},
		{"secret.txt", false},
		{"chem_orc.yml.lock", false},
		{"chem_orc.credentials", false},
		{"instances/../../../etc/passwd", false},
	}
	for _, c := range cases {
		if got := isAllowedWorkspacePath(c.path); got != c.allowed {
			t.Errorf("isAllowedWorkspacePath(%q) = %v, want %v", c.path, got, c.allowed)
		}
	}
}

// TestWorkspaceViewCLIGuardedPaths covers the error paths TestWorkspaceViewCLI
// (in this file) doesn't: quiet mode with no path, and access-denied
// for both a traversal attempt and a disallowed top-level filename.
func TestWorkspaceViewCLIGuardedPaths(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "files", "view"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected error for `workspace view` with no path in quiet mode")
	} else if !strings.Contains(err.Error(), "quiet mode") {
		t.Errorf("unexpected error: %v", err)
	}

	rootCmd.SetArgs([]string{"system", "maintain", "files", "view", "../../etc/passwd"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected access-denied error for a path-traversal attempt")
	} else if !strings.Contains(err.Error(), "access denied") {
		t.Errorf("unexpected error: %v", err)
	}

	rootCmd.SetArgs([]string{"system", "maintain", "files", "view", "secret.txt"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected access-denied error for a disallowed top-level file")
	}
}

// TestWorkspaceEditCLIGuardedPaths covers the same guard/quiet-mode paths for
// `edit` (the actual $EDITOR round-trip is not exercised here — see
// editWorkspaceContentInEditor, which shells out to a real editor process).
func TestWorkspaceEditCLIGuardedPaths(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"--quiet", "system", "maintain", "files", "edit"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected error for `workspace edit` with no path in quiet mode")
	}

	rootCmd.SetArgs([]string{"system", "maintain", "files", "edit", "/etc/passwd"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected access-denied error for an absolute path")
	} else if !strings.Contains(err.Error(), "access denied") {
		t.Errorf("unexpected error: %v", err)
	}
}

// A log is read, never edited: the logger appends to it.
func TestWorkspaceEditCLIRefusesALog(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	t.Chdir(core.WorkDir)
	if err := os.WriteFile("old.log", []byte("kept\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rootCmd.SetArgs([]string{"system", "maintain", "files", "edit", "old.log"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "read-only") {
		t.Errorf("edit of a log: %v, want a refusal", err)
	}
}

func TestWorkspaceListCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = os.WriteFile("chem_orc.yml", []byte("version: \"3.0\"\ncli_state:\n  version: 3.0.0"), 0644)
	t.Cleanup(func() {
		_ = os.Remove("chem_orc.yml")
	})

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "files", "list"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "chem_orc.yml") {
		t.Errorf("Expected chem_orc.yml in workspace list output, got:\n%s", output)
	}
}

func TestWorkspaceViewCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = os.WriteFile("chem_orc.yml", []byte("version: \"3.0\"\ncli_state:\n  version: 3.0.0"), 0644)
	t.Cleanup(func() {
		_ = os.Remove("chem_orc.yml")
	})

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "files", "view", "chem_orc.yml"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "version: ") {
		t.Errorf("Expected content of chem_orc.yml in output, got:\n%s", output)
	}
}

func TestWorkspacePathRefusesCredentialFiles(t *testing.T) {
	if isAllowedWorkspacePath("instances/a/backup/x.secrets.env") || isAllowedWorkspacePath("instances/a/archive/x.secrets.env") {
		t.Error("a credential file is allowed")
	}
	if !isAllowedWorkspacePath("instances/a/compose.yml") {
		t.Error("a compose file is refused")
	}
}

// A credential file says how to see it in a terminal instead of opening.
func TestWorkspaceViewOfACredentialFileSaysHowToSeeIt(t *testing.T) {
	defer testSetup(t)()
	if err := core.MkdirAllDefault("instances/a/archive"); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault("instances/a/archive/x.secrets.env", []byte("x")); err != nil {
		t.Fatal(err)
	}
	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "files", "view", "instances/a/archive/x.secrets.env"})
		err = rootCmd.Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "cat '") || !strings.Contains(err.Error(), "x.secrets.env") {
		t.Errorf("view of a credential file: %v", err)
	}
}

// A folder inside instances/ that is a link out of the work folder doesn't
// open a way out: the file behind it is refused, as the dashboard refuses it.
func TestWorkspaceViewRefusesALinkedFolderOutside(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "notes.txt"), []byte("OUTSIDE"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(core.InstancesWord, "linked")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	rootCmd.SetArgs([]string{"system", "maintain", "files", "view", filepath.Join(dir, "out", "notes.txt")})
	err := rootCmd.Execute()
	if err == nil || !strings.Contains(err.Error(), "access denied") {
		t.Errorf("a file behind a linked folder: %v, want access denied", err)
	}
	// the hint for a credential file comes only for a path that is allowed
	rootCmd.SetArgs([]string{"system", "maintain", "files", "view", "../../etc/backup.key"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "access denied") {
		t.Errorf("a key file outside the work folder: %v, want access denied", err)
	}
}

// A folder of an instance that is a link back to the work folder opens no way
// to create a file at its top, for `view` and `edit` alike.
func TestWorkspaceCLIRefusesALinkToTheWorkFolder(t *testing.T) {
	defer testSetup(t)()
	if err := os.MkdirAll("instances/a", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", ".."), "instances/a/link"); err != nil {
		t.Skip("no symlinks here:", err)
	}
	t.Setenv("EDITOR", "true")
	for _, sub := range []string{"view", "edit"} {
		var err error
		captureOutput(func() {
			rootCmd.SetArgs([]string{"system", "maintain", "files", sub, "instances/a/link/evil.txt"})
			err = rootCmd.Execute()
		})
		if err == nil {
			t.Errorf("%s of a file at the top of the work folder through a link was not refused", sub)
		}
	}
	if _, err := os.Lstat("evil.txt"); !os.IsNotExist(err) {
		t.Errorf("evil.txt exists: %v", err)
	}
}

// `edit` saves no configuration chemOrc could not start with, offers the text
// again, and takes no change of somebody else away unasked.
func TestEditingTheConfigurationIsSafe(t *testing.T) {
	const good = "version: \"3.0\"\ncli_state:\n  version: 3.0.0\n  quiet: false\n"
	const better = "version: \"3.0\"\ncli_state:\n  version: 3.0.0\n  quiet: true\n"
	const foreign = "version: \"3.0\"\ncli_state:\n  version: 3.0.0\n  debug: true\n"
	if err := core.ValidateConfigText([]byte(good)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		texts   []string // what the editor gives back, one after the other
		quiet   bool
		answers []bool
		foreign bool // another program writes the file meanwhile
		saved   string
		refusal string
	}{
		{name: "a valid change", texts: []string{better}, saved: better},
		{name: "no change", texts: []string{good}, saved: good},
		{name: "broken, then corrected", texts: []string{"version: [", better}, answers: []bool{true}, saved: better},
		{name: "broken, given up", texts: []string{"version: ["}, answers: []bool{false}, saved: good, refusal: "was not saved"},
		{name: "broken, quiet", texts: []string{"version: ["}, quiet: true, saved: good, refusal: "was not saved"},
		{name: "changed meanwhile, quiet", texts: []string{better}, quiet: true, foreign: true, saved: foreign, refusal: "changed by something else"},
		{name: "changed meanwhile, kept", texts: []string{better}, answers: []bool{false}, foreign: true, saved: foreign, refusal: "changed by something else"},
		{name: "changed meanwhile, overwritten", texts: []string{better}, answers: []bool{true}, foreign: true, saved: better},
	} {
		t.Run(c.name, func(t *testing.T) {
			defer testSetup(t)()
			orig := editInEditor
			t.Cleanup(func() { editInEditor = orig })
			given := []string{}
			editInEditor = func(text, _ string) (string, error) {
				given = append(given, text)
				if c.foreign {
					if err := os.WriteFile(core.DefaultConfigFilepath, []byte(foreign), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				return c.texts[len(given)-1], nil
			}
			asked := 0
			prompter = stubPrompter{confirmFn: func() bool { asked++; return c.answers[asked-1] }}
			core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), c.quiet)
			if err := os.WriteFile(core.DefaultConfigFilepath, []byte(good), 0o600); err != nil {
				t.Fatal(err)
			}
			var err error
			captureOutput(func() { err = workspaceEditCmd.RunE(workspaceEditCmd, []string{core.DefaultConfigFilepath}) })
			if (c.refusal == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.refusal)) {
				t.Errorf("error %v, want %q", err, c.refusal)
			}
			if b, _ := os.ReadFile(core.DefaultConfigFilepath); string(b) != c.saved {
				t.Errorf("saved %q, want %q", b, c.saved)
			}
			if asked != len(c.answers) || len(given) != len(c.texts) {
				t.Errorf("asked %d times, edited %d times", asked, len(given))
			}
			if len(given) == 2 && given[1] != c.texts[0] {
				t.Errorf("the second round started from %q, not from the user's text", given[1])
			}
		})
	}
}

// EDITOR may hold options, and a path with spaces, whole or in quotes.
func TestTheEditorsCommand(t *testing.T) {
	spaced := filepath.Join(t.TempDir(), "my editor")
	if err := os.WriteFile(spaced, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	for value, want := range map[string][]string{
		"":                               nil,
		"  ":                             nil,
		"vi":                             {"vi"},
		"code --wait":                    {"code", "--wait"},
		spaced:                           {spaced},
		`"C:\Program Files\x.exe" -m -n`: {`C:\Program Files\x.exe`, "-m", "-n"},
	} {
		if got := editorCommand(value); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", value, got, want)
		}
	}
}
