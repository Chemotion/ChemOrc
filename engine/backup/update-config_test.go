package backup

import (
	"os"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A chosen folder that can't be recorded is not kept in the settings.
func TestLocalFolderThatCannotBeRecorded(t *testing.T) {
	localFolderFixture(t)
	if err := os.WriteFile(core.Conf.ConfigFileUsed(), []byte("a: [\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	key := core.BackupFolderKey("main", core.BackupKindSnapshot)
	err := recordLocalFolder("main", core.BackupKindSnapshot, LocalFolderChange{To: t.TempDir()})
	if err == nil || core.Conf.GetString(key) != "" {
		t.Errorf("error %v, folder %q", err, core.Conf.GetString(key))
	}
}
