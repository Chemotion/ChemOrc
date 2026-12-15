package cli

import (
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

const statsRailsOutput = `Deleting all reccuring jobs
[{"email":"recent@example.org","abbr":"RR","current":"2999-01-01T00:00:00Z","last":null,"has_space":true,"used":1024,"allocated":0},{"email":"stale@example.org","abbr":null,"current":"2020-01-01T00:00:00Z","last":null,"has_space":true,"used":0,"allocated":0},{"email":"never@example.org","abbr":"NN","current":null,"last":null,"has_space":false,"used":null,"allocated":null}]
`

func stubRailsUsers(t *testing.T) {
	t.Helper()
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	core.ExecCommandDir = func(dir string, in io.Reader, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "rails runner") {
			return []byte(statsRailsOutput), nil
		}
		return orig(dir, in, name, args...)
	}
}

// `users list` prints an aligned table with the statistics, and --inactive
// keeps the users who did not sign in for N days (never-signed-in included).
func TestUsersListStatsAndInactive(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	stubRailsUsers(t)

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "list"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("users list: %v", err)
		}
	})
	for _, want := range []string{"EMAIL", "DAYS SINCE LOGIN", "recent@example.org", "stale@example.org", "never@example.org", "never", "not set", "1.0 KiB", "n/a"} {
		if !strings.Contains(output, want) {
			t.Errorf("table lacks %q:\n%s", want, output)
		}
	}

	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "list", "--inactive", "365"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("users list --inactive: %v", err)
		}
	})
	if strings.Contains(output, "recent@example.org") || !strings.Contains(output, "stale@example.org") || !strings.Contains(output, "never@example.org") {
		t.Errorf("--inactive 365 kept the wrong users:\n%s", output)
	}
}

// Quiet mode prints nothing, not even the table.
func TestUsersListQuietPrintsNothing(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	stubRailsUsers(t)

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "instance", "users", "list"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("users list: %v", err)
		}
	})
	if strings.Contains(output, "x.org") || strings.Contains(output, "EMAIL") {
		t.Errorf("quiet mode printed the table: %q", output)
	}
}
