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

// A restore from an encrypted set whose data file was cut short is refused
// naming the file, before any container is started or instance is made.
func TestInstanceRestore_RefusesDamagedEncryptedSetBeforeChanging(t *testing.T) {
	coretest.DuplicateTestSetup(t, "main")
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
	calls := 0
	origVirt, origVirtDir := core.CallVirtualizer, core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizer, core.CallVirtualizerDir = origVirt, origVirtDir })
	core.CallVirtualizer = func(args []string) error { calls++; return origVirt(args) }
	core.CallVirtualizerDir = func(dir string, args []string) error { calls++; return origVirtDir(dir, args) }

	details := map[string]string{"givenName": "copy", "name": "copy-1", "accessAddress": "http://localhost:4011"}
	err = InstanceRestore(details, set.DB, set.Data, set.Folder)
	if err == nil || !strings.Contains(err.Error(), "damaged or cut short") || !strings.Contains(err.Error(), filepath.Base(set.Data)) {
		t.Fatalf("want a damaged-file refusal naming %s, got %v", filepath.Base(set.Data), err)
	}
	if calls != 0 {
		t.Errorf("%d virtualizer calls before the set was checked", calls)
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.InstancesWord, "copy-1")); exists {
		t.Error("the new instance folder was made")
	}
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "copy")) {
		t.Error("the new instance was configured")
	}
}
