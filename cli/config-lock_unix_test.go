//go:build !windows

package cli

import (
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A command that changes something waits for the operation lock, and gives
// up (non-zero) when another chemOrc operation keeps it too long.
func TestWriterGivesUpWhenAnotherOperationRuns(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	core.ReleaseConfigLock()
	core.ReleaseOpsLock()
	core.Conf.SetConfigFile(core.DefaultConfigFilepath)
	t.Cleanup(core.ReleaseConfigLock)
	t.Cleanup(core.ReleaseOpsLock)
	oldWait := core.OpsLockWait
	core.OpsLockWait = 0
	t.Cleanup(func() { core.OpsLockWait = oldWait })

	other, err := os.OpenFile(core.OpsLockFilename, os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	err = lockConfigFor(findCommand(t, "instance backup snapshot"))
	if err == nil || !strings.Contains(err.Error(), "another chemOrc operation") {
		t.Fatalf("manage snapshot while another operation runs: err = %v, want it to give up", err)
	}
}
