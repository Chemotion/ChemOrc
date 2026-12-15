package backup

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

const resticLockedOutput = "unable to create lock in backend: repository is already locked by PID 7 on host by user (UID 0, GID 0)\nthe `unlock` command can be used to remove stale locks"

// lockedRestic fakes restic: every command fails as locked until an `unlock`
// has run, unless stillLocked.
func lockedRestic(t *testing.T, stillLocked bool) *[]string {
	t.Helper()
	var calls []string
	unlocked := false
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		calls = append(calls, joined)
		if strings.HasSuffix(joined, " unlock") {
			unlocked = !stillLocked
			return nil, nil
		}
		if !unlocked {
			return []byte(resticLockedOutput), core.ToError("exit status 1")
		}
		return []byte("ok"), nil
	}
	return &calls
}

func holdOpsLock(t *testing.T) {
	t.Helper()
	if err := core.AcquireOpsLock(time.Second); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(core.ReleaseOpsLock)
}

// A stale lock doesn't block a command: the plain `unlock` (never
// --remove-all) runs once and the command is repeated.
func TestResticUnlocksAStaleLockAndRepeats(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	holdOpsLock(t)
	calls := lockedRestic(t, false)
	if _, err := RunResticCommand("inst1", []string{"check"}, nil); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 3 || !strings.HasSuffix((*calls)[0], " check") || !strings.HasSuffix((*calls)[1], " unlock") || !strings.HasSuffix((*calls)[2], " check") {
		t.Errorf("restic calls %v, want check, unlock, check", *calls)
	}
	for _, c := range *calls {
		if strings.Contains(c, "--remove-all") {
			t.Errorf("unlock removes every lock: %s", c)
		}
	}
}

// A lock that stays says another restic may be working on it.
func TestResticStillLockedSaysSo(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	holdOpsLock(t)
	calls := lockedRestic(t, true)
	_, err := RunResticCommand("inst1", []string{"check"}, nil)
	if err == nil || !strings.Contains(err.Error(), "another restic may be working on it") {
		t.Fatalf("err = %v", err)
	}
	unlocks := 0
	for _, c := range *calls {
		if strings.HasSuffix(c, " unlock") {
			unlocks++
		}
	}
	if unlocks != 1 {
		t.Errorf("unlock ran %d times: %v", unlocks, *calls)
	}
}

// Without the operation lock, another chemOrc operation may be the one that
// holds the repository: nothing is unlocked.
func TestResticDoesNotUnlockWithoutTheOperationLock(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	calls := lockedRestic(t, false)
	if _, err := RunResticCommand("inst1", []string{"check"}, nil); err == nil {
		t.Fatal("expected the locked error")
	}
	if len(*calls) != 1 {
		t.Errorf("restic calls %v, want only the failed one", *calls)
	}
}
