package cli

import (
	"os"
	"strings"
	"testing"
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
	if isAllowedWorkspacePath("instances/a/backup/x.secrets.env") || isAllowedWorkspacePath("instances/a/archive/restic-password.txt") {
		t.Error("a credential file is allowed")
	}
	if !isAllowedWorkspacePath("instances/a/compose.yml") {
		t.Error("a compose file is refused")
	}
}

// A credential file says how to see it in a terminal instead of opening.
func TestWorkspaceViewOfACredentialFileSaysHowToSeeIt(t *testing.T) {
	defer testSetup(t)()
	var err error
	captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "files", "view", "instances/a/archive/restic-password.txt"})
		err = rootCmd.Execute()
	})
	if err == nil || !strings.Contains(err.Error(), "cat '") || !strings.Contains(err.Error(), "restic-password.txt") {
		t.Errorf("view of a credential file: %v", err)
	}
}
