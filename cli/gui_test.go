package cli

import (
	"testing"
)

// A mistyped subcommand must be an error, not a reason to start the
// dashboard: `gui` accepted any arguments, so `gui conect` started a server.
func TestGuiRejectsUnknownSubcommand(t *testing.T) {
	cmd := findCommand(t, "gui")
	if err := cmd.ValidateArgs([]string{"conect"}); err == nil {
		t.Error("`gui conect` was accepted; it would start the GUI server")
	}
}
