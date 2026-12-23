package cli

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// Every command that takes --type for the kind of backup refuses another
// kind with the same sentence, and hands on the core constants.
func TestBackupTypeFlag(t *testing.T) {
	cmd := &cobra.Command{Use: "x"}
	cmd.Flags().String("type", "", "")
	for value, want := range map[string]string{"": "", "snapshot": core.BackupKindSnapshot, "archive": core.BackupKindArchive} {
		_ = cmd.Flags().Set("type", value)
		if got, err := backupTypeFlag(cmd); err != nil || got != want {
			t.Errorf("--type %q: %q, %v", value, got, err)
		}
	}
	_ = cmd.Flags().Set("type", "other")
	if _, err := backupTypeFlag(cmd); err == nil || err.Error() != `invalid --type "other": must be 'snapshot' or 'archive'` {
		t.Errorf("--type other: %v", err)
	}
}
