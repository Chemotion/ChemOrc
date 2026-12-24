package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// commandTraits names what holds for c, in a fixed order.
func commandTraits(path string, c *cobra.Command) []string {
	var out []string
	for _, trait := range []struct {
		name string
		set  bool
	}{
		{"readOnly", isReadOnly(c)},
		{"selfLocking", isSelfLocking(c)},
		{"backup", isBackupJob(c)},
		{"elnGuarded", elnGuarded(path)},
		{"belowMinimumAllowed", runsBelowMinimum(c)},
		{"startupFree", isStartupFree(c)},
		{"usesInstance", readsInstance(c)},
	} {
		if trait.set {
			out = append(out, trait.name)
		}
	}
	return out
}

// Every command, hidden ones too, with what chemOrc does around it: the
// locks, the history, the ELN minimum and the normal start. A change here is
// a change of behaviour. Regenerate after an intentional one:
// UPDATE_GOLDEN=1 go test ./cli -run CommandTraits
func TestCommandTraitsSnapshot(t *testing.T) {
	lines := []string{fmt.Sprintf("(root) [%s]", strings.Join(commandTraits("", rootCmd), ","))}
	walkTree(rootCmd, func(path string, c *cobra.Command) {
		lines = append(lines, fmt.Sprintf("%s [%s]", path, strings.Join(commandTraits(path, c), ",")))
	})
	slices.Sort(lines)
	got := strings.Join(lines, "\n") + "\n"
	golden := filepath.Join("testdata", "command_traits.txt")

	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.WriteFile(golden, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
		t.Logf("wrote golden %s", golden)
		return
	}

	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("missing golden %s (regenerate with UPDATE_GOLDEN=1 go test ./cli -run CommandTraits): %v", golden, err)
	}
	if string(want) != got {
		t.Errorf("command traits changed.\n--- want ---\n%s\n--- got ---\n%s", want, got)
	}
}
