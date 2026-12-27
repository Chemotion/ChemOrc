//go:build !windows

package api

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A dashboard action must not start while a chemOrc command outside the
// dashboard (a scheduled backup) holds the operation lock, and must hold the
// lock itself while it runs.
func TestBeginOperationRespectsTheOperationLock(t *testing.T) {
	dir := t.TempDir()
	oldCfg := core.Conf.ConfigFileUsed()
	core.Conf.SetConfigFile(filepath.Join(dir, "chem_orc.yml"))
	t.Cleanup(func() { core.Conf.SetConfigFile(oldCfg) })
	core.ReleaseOpsLock()
	t.Cleanup(core.ReleaseOpsLock)

	other, err := os.OpenFile(filepath.Join(dir, core.OpsLockFilename), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	if release, ok := beginOperation("POST /api/test", "POST /api/test"); ok {
		release()
		t.Fatal("an operation started while a scheduled backup held the operation lock")
	}
	if _, _, active := currentOperation(); active {
		t.Error("a refused operation was recorded as running")
	}

	_ = syscall.Flock(int(other.Fd()), syscall.LOCK_UN)
	release, ok := beginOperation("POST /api/test", "POST /api/test")
	if !ok {
		t.Fatal("operation refused with the lock free")
	}
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err == nil {
		t.Error("the running operation doesn't hold the operation lock")
	}
	release()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Errorf("the operation lock wasn't released: %v", err)
	}
}
