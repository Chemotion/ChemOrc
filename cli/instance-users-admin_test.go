package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// createdUserType creates a user with the given extra flags (quiet mode, so
// nothing prompts) and returns the "type" the ELN was sent.
func createdUserType(t *testing.T, extra ...string) string {
	t.Helper()
	defer testSetup(t)()
	testRunningState = true
	sent := ""
	inner := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if stdin != nil && len(args) > 1 && args[len(args)-2] == "runner" && strings.Contains(args[len(args)-1], "User.new(data)") {
			raw, _ := io.ReadAll(stdin)
			var payload map[string]string
			_ = json.Unmarshal(raw, &payload)
			sent = payload["type"]
			stdin = bytes.NewReader(raw)
		}
		return inner(dir, stdin, name, args...)
	}
	args := append([]string{"--quiet", "instance", "users", "create", "--email", "adm@example.com", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab", "--password=Secret123!"}, extra...)
	rootCmd.SetArgs(args)
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	return sent
}

// --admin makes the new user an Admin without a prompt; without it a user is
// a Person, as before.
func TestUserCreateAdminFlag(t *testing.T) {
	if got := createdUserType(t); got != "Person" {
		t.Errorf("without --admin the user type is %q, want Person", got)
	}
	if got := createdUserType(t, "--admin"); got != "Admin" {
		t.Errorf("with --admin the user type is %q, want Admin", got)
	}
}
