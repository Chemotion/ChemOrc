package core

import (
	"errors"
	"os"
	"sync"
	"time"

	"github.com/chigopher/pathlib"
)

// The operation lock (OpsLockFilename, next to chem_orc.yml) is held while
// chemOrc changes Docker state or instance files: by a CLI command that
// changes something, for as long as it runs, and by the dashboard for each
// operation. It's separate from chem_orc.lock (the configuration lock, held
// by the dashboard for its whole run) so a scheduled backup can run while the
// dashboard is open — it waits for the operation lock instead of being
// refused — and still never runs at the same time as a restore, an upgrade
// or another backup.
var (
	opsLockMu sync.Mutex
	opsLock   *LockFile
)

// ErrOpsLocked is returned by AcquireOpsLock when another chemOrc process
// kept the operation lock for longer than the caller would wait.
var ErrOpsLocked = errors.New("another chemOrc operation is running in this folder")

// OpsLockPollInterval is how often AcquireOpsLock retries; a variable for tests.
var OpsLockPollInterval = 2 * time.Second

// OpsLockPath is the operation lock file, next to the config file.
func OpsLockPath() string {
	return pathlib.NewPath(Conf.ConfigFileUsed()).Parent().Join(OpsLockFilename).String()
}

// AcquireOpsLock takes the operation lock for this process, waiting up to
// wait for another process to release it (0: try once). It logs once when it
// has to wait. Taking it again while this process holds it is a no-op.
func AcquireOpsLock(wait time.Duration) error {
	opsLockMu.Lock()
	defer opsLockMu.Unlock()
	if opsLock != nil {
		return nil
	}
	file, err := os.OpenFile(OpsLockPath(), os.O_CREATE|os.O_WRONLY, PrivateFileMode)
	if err != nil {
		return ToError("failed to open the operation lock file: %w", err)
	}
	deadline := time.Now().Add(wait)
	for logged := false; ; {
		if errLock := LockFileNonBlock(file); errLock == nil {
			opsLock = &LockFile{file: file}
			return nil
		}
		if !time.Now().Before(deadline) {
			_ = file.Close()
			return ToError("%w (waited %s)", ErrOpsLocked, wait.Round(time.Second))
		}
		if !logged {
			LogInfo("Waiting for another chemOrc operation in this folder (a command, a dashboard action or a scheduled backup) to finish...")
			logged = true
		}
		time.Sleep(OpsLockPollInterval)
	}
}

// ReleaseOpsLock releases what AcquireOpsLock took; a no-op otherwise.
func ReleaseOpsLock() {
	opsLockMu.Lock()
	defer opsLockMu.Unlock()
	if opsLock != nil {
		opsLock.Unlock()
		opsLock = nil
	}
}

// OpsLockHeld reports whether this process holds the operation lock: then no
// other chemOrc operation runs in this folder.
func OpsLockHeld() bool {
	opsLockMu.Lock()
	defer opsLockMu.Unlock()
	return opsLock != nil
}
