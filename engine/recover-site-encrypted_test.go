package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// A recovery from an encrypted set whose data file was cut short is refused
// naming the file, before any instance or staging folder is made.
func TestPrepareRecovery_RefusesDamagedEncryptedSet(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
	t.Cleanup(backup.ResetKeyringForTest)
	if _, made, err := backup.EncryptionOn("main", false); err != nil || !made {
		t.Fatalf("EncryptionOn: made %v, %v", made, err)
	}
	set, err := backup.TakeSnapshot("main", core.PortionFull)
	if err != nil {
		t.Fatal(err)
	}
	scan := t.TempDir()
	sets := filepath.Join(scan, core.InstancesWord, "main-1a2b3c4d", core.InstanceBackupFolder)
	copySetsAs(t, set.Dir, "main-123", sets, "main-1a2b3c4d")
	data, _ := filepath.Glob(filepath.Join(sets, "*"+core.SnapshotDataSuffix+"*"))
	if len(data) != 1 {
		t.Fatalf("want one data file in the copied set, got %v", data)
	}
	orig, err := os.ReadFile(data[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data[0], orig[:len(orig)-40], 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(core.AllInstances())

	sources, err := ScanForRecovery(scan)
	if err != nil {
		t.Fatal(err)
	}
	p, err := PrepareRecovery(sourceNamed(t, sources, "main"), "")
	defer p.Cleanup()
	if err == nil || !strings.Contains(err.Error(), "damaged or cut short") || !strings.Contains(err.Error(), filepath.Base(data[0])) {
		t.Fatalf("want a damaged-file refusal naming %s, got %v", filepath.Base(data[0]), err)
	}
	if got := len(core.AllInstances()); got != before {
		t.Errorf("instances: %d before, %d after the refusal", before, got)
	}
	if staged, _ := filepath.Glob(core.WorkDir.Join(core.InstancesWord, ".recover-*").String()); len(staged) != 0 {
		t.Errorf("staging left: %v", staged)
	}
}
