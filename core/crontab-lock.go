package core

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The crontab is one per user, and a change to it is a read followed by a
// write of the whole text: two chemOrc processes, of the same work folder or
// of different ones, would lose each other's change. lockCrontab holds a lock
// file of the user's (not of a work folder) across both.

// crontabLockDir is the folder of the crontab lock; a variable for tests.
// Under test there is none, so no test reaches the user's own cache folder.
var crontabLockDir = func() (string, error) {
	if testing.Testing() {
		return "", nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, UserCacheFolderName), nil
}

// crontabLockWait bounds the wait for the lock; a variable for tests.
var crontabLockWait = CrontabLockWait

// lockCrontab takes the crontab lock and returns what releases it. Where no
// lock can be had (no cache folder, as under a cron without HOME, or one that
// can't be written or locked) scheduling goes on without it. It fails only
// when another process kept the lock for crontabLockWait. A dry run writes
// nothing and takes none.
func lockCrontab() (func(), error) {
	none := func() {}
	if DryRun() {
		return none, nil
	}
	without := func(reason string, err error) (func(), error) {
		coreLog(err).Debug().Err(err).Str("decision", "crontab-lock").Str("choice", "unlocked").Str("reason", reason).Msg("Changing the crontab without its lock")
		return none, nil
	}
	dir, err := crontabLockDir()
	if err != nil || dir == "" {
		return without("no cache folder", err)
	}
	if err := os.MkdirAll(dir, CrontabLockDirMode); err != nil {
		return without("cache folder not created", err)
	}
	file, err := OpenLockFile(filepath.Join(dir, CrontabLockFilename), os.O_CREATE|os.O_WRONLY)
	if err != nil {
		return without("lock file not opened", err)
	}
	deadline := time.Now().Add(crontabLockWait)
	for {
		err := LockFileNonBlock(file)
		if err == nil {
			return func() {
				_ = UnlockFile(file)
				_ = file.Close()
			}, nil
		}
		if !isLockHeld(err) {
			_ = file.Close()
			return without("lock file not locked", err)
		}
		if !time.Now().Before(deadline) {
			_ = file.Close()
			return nil, ToError("another %s process is changing the crontab (waited %s for %s); try again", NameCLI, crontabLockWait, file.Name())
		}
		time.Sleep(CrontabLockPoll)
	}
}
