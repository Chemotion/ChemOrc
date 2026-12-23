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

// Encryption switched on after the snapshot, backups left with the retired
// instance: the new instance encrypts to the same key, so it holds a copy
// of that key in its own entry, and removing the retired instance with its
// backups leaves the key the new instance needs.
func TestInstanceReplace_SharesTheKeyItEncryptsTo(t *testing.T) {
	stamp, _, _ := replaceFixture(t)
	t.Cleanup(backup.ResetKeyringForTest)
	status, made, err := backup.EncryptionOn("main", false)
	if err != nil || !made {
		t.Fatalf("EncryptionOn: made %v, %v", made, err)
	}
	res, err := InstanceReplace("main", ReplaceOptions{TakeName: true, Stamp: stamp})
	if err != nil {
		t.Fatal(err)
	}
	newInternal := res.Internal.New
	c, err := core.ReadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := c.Of(newInternal).BackupKeys[status.KeyID]; !ok {
		t.Fatalf("the new instance %s does not hold the key %s it encrypts to", newInternal, status.KeyID)
	}
	if _, err := RemoveInstance(res.RetiredName, true, true); err != nil {
		t.Fatal(err)
	}
	if c, _ = core.ReadCredentials(); c.Of(newInternal).BackupKeys[status.KeyID] == "" {
		t.Error("removing the retired instance took the key of the new one")
	}
}

// When the key the retired instance encrypts to is nowhere here, the
// replacement is undone rather than encrypting to a key nobody holds.
func TestInstanceReplace_UndoesWhenTheKeyIsMissing(t *testing.T) {
	stamp, _, _ := replaceFixture(t)
	t.Cleanup(backup.ResetKeyringForTest)
	status, _, err := backup.EncryptionOn("main", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.UpdateInstanceCredentials("main-123", "drop the key", func(e *core.InstanceCredentials) error {
		delete(e.BackupKeys, status.KeyID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	backup.ResetKeyringForTest()
	if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true, Stamp: stamp}); err == nil || !strings.Contains(err.Error(), status.KeyID) {
		t.Fatalf("want a refusal naming the key, got %v", err)
	}
	if core.GetInternalName("main") != "main-123" {
		t.Errorf("not undone: main is %s", core.GetInternalName("main"))
	}
}

// With encryption off, the key it would encrypt to is not needed: the
// replacement goes ahead without it, and keeps the record.
func TestInstanceReplace_EncryptionOffNeedsNoKey(t *testing.T) {
	stamp, _, _ := replaceFixture(t)
	t.Cleanup(backup.ResetKeyringForTest)
	status, _, err := backup.EncryptionOn("main", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := backup.EncryptionOff("main"); err != nil {
		t.Fatal(err)
	}
	if err := core.UpdateInstanceCredentials("main-123", "drop the key", func(e *core.InstanceCredentials) error {
		delete(e.BackupKeys, status.KeyID)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	backup.ResetKeyringForTest()
	if _, err := InstanceReplace("main", ReplaceOptions{TakeName: true, Stamp: stamp}); err != nil {
		t.Fatalf("a replacement with encryption off needed the key: %v", err)
	}
	if enc := backup.EncryptionOf("main"); enc.Enabled || enc.KeyID != status.KeyID {
		t.Errorf("the record: %+v", enc)
	}
}
