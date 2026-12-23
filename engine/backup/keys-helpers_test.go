package backup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// haveStored reports whether the key of keyID is in the credentials file.
func haveStored(keyID string) bool {
	_, ok := StoredKey(keyID)
	return ok
}

// takeKeyAway removes the key of keyID from the credentials file, as if it
// were lost here, and returns a key file elsewhere that holds it.
func takeKeyAway(t *testing.T, keyID string) string {
	t.Helper()
	content, ok := StoredKey(keyID)
	if !ok {
		t.Fatalf("the key %s is not stored", keyID)
	}
	away := filepath.Join(t.TempDir(), "kept-elsewhere.txt")
	if err := os.WriteFile(away, content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := core.UpdateCredentials("test", func(c *core.Credentials) error {
		for folder, entry := range c.Instances {
			delete(entry.BackupKeys, keyID)
			c.Instances[folder] = entry
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if haveStored(keyID) {
		t.Fatal("the key is still stored")
	}
	return away
}
