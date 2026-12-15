package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An intact encrypted set passes the full check; a cut-short file and an
// altered one are each refused with the file named.
func TestVerifyEncryptedFiles(t *testing.T) {
	set, _ := encryptedSnapshot(t, "encverify")
	all := []string{set.DB, set.Data, set.Folder, set.Settings, "", "plain.txt"}
	if err := VerifyEncryptedFiles(all...); err != nil {
		t.Fatalf("intact set refused: %v", err)
	}
	orig, err := os.ReadFile(set.Data)
	if err != nil {
		t.Fatal(err)
	}
	if len(orig) < 200 {
		t.Fatalf("data file too small to damage: %d", len(orig))
	}
	if err := os.WriteFile(set.Data, orig[:len(orig)-40], 0o600); err != nil {
		t.Fatal(err)
	}
	err = VerifyEncryptedFiles(all...)
	if err == nil || !strings.Contains(err.Error(), filepath.Base(set.Data)) {
		t.Fatalf("truncated file: want an error naming %s, got %v", filepath.Base(set.Data), err)
	}
	tampered := append([]byte{}, orig...)
	tampered[len(tampered)-5] ^= 0xff
	if err := os.WriteFile(set.Data, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	err = VerifyEncryptedFiles(all...)
	if err == nil || !strings.Contains(err.Error(), filepath.Base(set.Data)) {
		t.Fatalf("tampered file: want an error naming %s, got %v", filepath.Base(set.Data), err)
	}
}
