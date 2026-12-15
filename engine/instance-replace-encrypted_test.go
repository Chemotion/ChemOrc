package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// A replacement from an encrypted set whose data file was cut short is
// refused naming the file, before the old instance is stopped.
func TestInstanceReplace_RefusesDamagedEncryptedSetBeforeStopping(t *testing.T) {
	replaceFixture(t)
	t.Cleanup(backup.ResetKeyringForTest)
	if _, made, err := backup.EncryptionOn("main", false); err != nil || !made {
		t.Fatalf("EncryptionOn: made %v, %v", made, err)
	}
	set, err := backup.TakeSnapshot("main", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	orig, err := os.ReadFile(set.Data)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(set.Data, orig[:len(orig)-40], 0o600); err != nil {
		t.Fatal(err)
	}
	stopped := false
	replaceStop = func(string) error { stopped = true; return nil }

	_, err = InstanceReplace("main", ReplaceOptions{TakeName: true, Stamp: set.Stamp})
	if err == nil || !strings.Contains(err.Error(), "damaged or cut short") {
		t.Fatalf("want a damaged-file refusal, got %v", err)
	}
	if stopped {
		t.Error("the old instance was stopped before the set was checked")
	}
}
