package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// parityMatrix is the "CLI, dashboard and API parity" section of the
// developer guide.
func parityMatrix(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../docs/developer-guide.md")
	if err != nil {
		t.Fatal(err)
	}
	const heading = "## CLI, dashboard and API parity"
	text := string(raw)
	start := strings.Index(text, heading)
	if start < 0 {
		t.Fatalf("the developer guide has no %q section", heading)
	}
	section := text[start:]
	if end := strings.Index(section, "\n---\n"); end > 0 {
		section = section[:end]
	}
	return section
}

// Every command of the tree appears in the parity matrix, by its own path or
// the path of a command above it (the rows name `system plugins proxy ...`
// once for its subcommands), so that a new command is placed in the matrix
// (a row, or a reason in the one-sided list) when it is added.
func TestParityMatrixNamesEveryCommand(t *testing.T) {
	section := parityMatrix(t)
	walkTree(rootCmd, func(path string, c *cobra.Command) {
		if len(subcommandsOf(c)) > 0 {
			return // a menu: its subcommands are named
		}
		if strings.Contains(section, "`"+path) || strings.Contains(section, "`"+strings.Join(strings.Fields(path)[:max(1, len(strings.Fields(path))-1)], " ")+" ...") {
			return
		}
		t.Errorf("command %q is not in the parity matrix of docs/developer-guide.md", path)
	})
}
