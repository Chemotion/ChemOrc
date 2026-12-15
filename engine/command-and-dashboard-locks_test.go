package engine

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// The operation lock: one holder per folder across processes, reentrant
// within a process, and a waiter gives up with ErrOpsLocked after its wait.
func TestOpsLockWaitsThenGivesUp(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	core.ReleaseOpsLock()
	t.Cleanup(core.ReleaseOpsLock)
	oldPoll := core.OpsLockPollInterval
	core.OpsLockPollInterval = 10 * time.Millisecond
	t.Cleanup(func() { core.OpsLockPollInterval = oldPoll })

	// Another process: its own open file description on the same file.
	other, err := os.OpenFile(core.OpsLockPath(), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	if err := core.LockFileNonBlock(other); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := core.AcquireOpsLock(50 * time.Millisecond); !errors.Is(err, core.ErrOpsLocked) {
		t.Fatalf("AcquireOpsLock while held elsewhere: err = %v, want ErrOpsLocked", err)
	}
	if waited := time.Since(start); waited < 50*time.Millisecond {
		t.Errorf("gave up after %s, before its wait", waited)
	}

	// Released while waiting: the waiter gets it.
	go func() {
		time.Sleep(30 * time.Millisecond)
		_ = core.UnlockFile(other)
		_ = other.Close()
	}()
	if err := core.AcquireOpsLock(5 * time.Second); err != nil {
		t.Fatalf("AcquireOpsLock after the other holder let go: %v", err)
	}
	if err := core.AcquireOpsLock(0); err != nil {
		t.Fatalf("taking it again in the same process: %v", err)
	}
	core.ReleaseOpsLock()
	if err := core.AcquireOpsLock(0); err != nil {
		t.Fatalf("after ReleaseOpsLock: %v", err)
	}
}

// The dashboard takes chem_orc.lock when it starts; while a config-changing
// command holds it, starting the dashboard must fail.
func TestDashboardCannotStartWhileCommandHoldsConfigLock(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	core.ReleaseConfigLock()
	t.Cleanup(core.ReleaseConfigLock)

	if err := core.AcquireConfigLock(); err != nil {
		t.Fatalf("AcquireConfigLock: %v", err)
	}
	if lock, err := core.AcquireGUILock(); err == nil {
		lock.Unlock()
		t.Fatal("the dashboard's lock succeeded while a command held chem_orc.lock")
	}
	core.ReleaseConfigLock()
	lock, err := core.AcquireGUILock()
	if err != nil {
		t.Fatalf("lock still taken after ReleaseConfigLock: %v", err)
	}
	lock.Unlock()
}

// Bookkeeping that runs in every command (the update-check time) must not
// write chem_orc.yml while another process holds the lock — that would undo
// the dashboard's changes — and must write when the lock is free.
func TestWriteConfigIfUnlockedRespectsTheLock(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	core.ReleaseConfigLock()
	cfgPath := core.Conf.ConfigFileUsed()

	dashboard, err := core.AcquireGUILock()
	if err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "9.9.9")
	core.WriteConfigIfUnlocked("a test value")
	if data, _ := os.ReadFile(cfgPath); strings.Contains(string(data), "9.9.9") {
		t.Errorf("wrote chem_orc.yml while another process held the lock:\n%s", data)
	}

	dashboard.Unlock()
	core.WriteConfigIfUnlocked("a test value")
	if data, _ := os.ReadFile(cfgPath); !strings.Contains(string(data), "9.9.9") {
		t.Errorf("didn't write chem_orc.yml with the lock free:\n%s", data)
	}
}

// WriteConfig itself refuses while another process holds chem_orc.lock, so
// no code path (a scheduled backup running beside the dashboard, say) can
// undo the dashboard's changes or have its own undone; with the lock free it
// writes, and a process that holds the lock writes as usual.
func TestWriteConfigRefusesWhileAnotherProcessHoldsTheLock(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	core.ReleaseConfigLock()
	t.Cleanup(core.ReleaseConfigLock)
	cfgPath := core.Conf.ConfigFileUsed()

	dashboard, err := core.AcquireGUILock()
	if err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "8.8.8")
	if err := core.WriteConfig(false); !errors.Is(err, core.ErrConfigLocked) {
		t.Fatalf("WriteConfig with the lock held elsewhere: err = %v, want ErrConfigLocked", err)
	}
	if data, _ := os.ReadFile(cfgPath); strings.Contains(string(data), "8.8.8") {
		t.Fatalf("wrote chem_orc.yml while another process held the lock:\n%s", data)
	}
	dashboard.Unlock()

	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("WriteConfig with the lock free: %v", err)
	}
	if err := core.AcquireConfigLock(); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "7.7.7")
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("WriteConfig while this process holds the lock: %v", err)
	}
	if data, _ := os.ReadFile(cfgPath); !strings.Contains(string(data), "7.7.7") {
		t.Errorf("didn't write chem_orc.yml while holding the lock:\n%s", data)
	}
}
