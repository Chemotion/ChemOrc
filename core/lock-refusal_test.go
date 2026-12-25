package core

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// failLocks makes every attempt to take a lock fail with err, as on a network
// folder whose server knows no file locks.
func failLocks(t *testing.T, err error) {
	t.Helper()
	before := lockNonBlock
	lockNonBlock = func(*os.File) error { return err }
	t.Cleanup(func() { lockNonBlock = before })
}

// A folder whose files can't be locked is not one where another chemOrc
// runs: the message must not send anybody looking for a dashboard.
func TestFolderWithoutLocksIsNotReportedAsInUse(t *testing.T) {
	coreTestFixture(t)
	Conf.SetConfigFile(WorkPath(DefaultConfigFilepath))
	ReleaseConfigLock()
	cause := errors.New("incorrect function")
	failLocks(t, cause)

	check := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, ErrNoLock) || !errors.Is(err, cause) {
			t.Errorf("%s: err = %v, want ErrNoLock with its cause", what, err)
			return
		}
		if errors.Is(err, ErrConfigLocked) || errors.Is(err, ErrOpsLocked) || strings.Contains(err.Error(), "running") {
			t.Errorf("%s speaks of another process: %v", what, err)
		}
	}
	check("the configuration lock", AcquireConfigLock())
	_, err := guardConfigWrite()
	check("a write", err)

	started := time.Now()
	check("the operation lock", AcquireOpsLock(time.Minute))
	if waited := time.Since(started); waited > 10*time.Second {
		t.Errorf("waited %s for a lock that can never be taken", waited)
	}
}

// A lock file that can't be opened is no sign of another process either.
func TestLockFileThatCannotBeOpenedIsNotReportedAsInUse(t *testing.T) {
	coreTestFixture(t)
	Conf.SetConfigFile(WorkPath(DefaultConfigFilepath))
	ReleaseConfigLock()
	if err := os.MkdirAll(WorkPath(ConfigLockFilename), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := AcquireConfigLock(); !errors.Is(err, ErrNoLock) || errors.Is(err, ErrConfigLocked) {
		t.Errorf("err = %v, want ErrNoLock only", err)
	}
}
