package core

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// useCrontabLockDir makes dir the folder of the crontab lock.
func useCrontabLockDir(t *testing.T, dir string) {
	t.Helper()
	orig := crontabLockDir
	t.Cleanup(func() { crontabLockDir = orig })
	crontabLockDir = func() (string, error) { return dir, nil }
}

// slowCrontab is a crontab in memory whose reader takes its time, so that
// changes made at once overlap.
func slowCrontab(t *testing.T, initial string) func() string {
	t.Helper()
	var mu sync.Mutex
	content := initial
	t.Cleanup(SetCrontabMocksForTest(
		func() (string, error) {
			mu.Lock()
			read := content
			mu.Unlock()
			time.Sleep(20 * time.Millisecond)
			return read, nil
		},
		func(updated string) error {
			mu.Lock()
			defer mu.Unlock()
			content = updated
			return nil
		}))
	return func() string {
		mu.Lock()
		defer mu.Unlock()
		return content
	}
}

// Changes to the crontab made at once, of different work folders, all
// survive: each is a read and a write under one lock.
func TestCrontabChangesMadeAtOnceAllSurvive(t *testing.T) {
	coreTestFixture(t)
	useCrontabLockDir(t, filepath.Join(t.TempDir(), UserCacheFolderName))
	old := t.TempDir()
	current := slowCrontab(t, BuildCronBlock("gone", "SNAPSHOT", "0 1 * * *", "cd "+ShellQuoteArg(old)+" && x")+
		BuildCronBlock("moved", "SNAPSHOT", "0 1 * * *", "cd "+ShellQuoteArg(old+"-moved")+" && x"))

	owners := []string{"a-1", "b-2", "c-3", "d-4", "e-5"}
	var wg sync.WaitGroup
	run := func(change func() error) {
		wg.Go(func() {
			if err := change(); err != nil {
				t.Error(err)
			}
		})
	}
	for _, owner := range owners {
		spec := &ScheduledJob{Cron: "0 2 * * *", Dir: t.TempDir(), Commands: [][]string{{"instance", "backup", "snapshot"}}}
		run(func() error { return crontabScheduler{}.Set(owner, "SNAPSHOT", spec) })
	}
	run(func() error { return crontabScheduler{}.RemoveOwner("gone") })
	run(func() error { _, err := crontabScheduler{}.RemoveFolder(old + "-moved"); return err })
	wg.Wait()

	content := current()
	for _, owner := range owners {
		if _, found := ParseCronFromCrontab(content, owner, "SNAPSHOT"); !found {
			t.Errorf("the job of %s was lost:\n%s", owner, content)
		}
	}
	for _, owner := range []string{"gone", "moved"} {
		if _, found := ParseCronFromCrontab(content, owner, "SNAPSHOT"); found {
			t.Errorf("the job of %s is back:\n%s", owner, content)
		}
	}
}

// A lock that another process keeps is waited for, then reported; the
// crontab is left as it was.
func TestCrontabLockHeldElsewhereIsAnError(t *testing.T) {
	coreTestFixture(t)
	dir := t.TempDir()
	useCrontabLockDir(t, dir)
	orig := crontabLockWait
	t.Cleanup(func() { crontabLockWait = orig })
	crontabLockWait = 200 * time.Millisecond
	current := slowCrontab(t, "# mine\n")

	held, err := OpenLockFile(filepath.Join(dir, CrontabLockFilename), os.O_WRONLY)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := LockFileNonBlock(held); err != nil {
		t.Fatal(err)
	}
	spec := &ScheduledJob{Cron: "0 2 * * *", Dir: dir, Commands: [][]string{{"x"}}}
	err = crontabScheduler{}.Set("a-1", "SNAPSHOT", spec)
	if err == nil || !strings.Contains(err.Error(), "crontab") {
		t.Fatalf("Set with the lock held elsewhere: %v", err)
	}
	if got := current(); got != "# mine\n" {
		t.Errorf("the crontab changed: %q", got)
	}
}

// Without a cache folder (no home under cron) or one that can't be made,
// scheduling goes on without the lock; a dry run takes none.
func TestCrontabIsChangedWhereNoLockCanBe(t *testing.T) {
	coreTestFixture(t)
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	spec := &ScheduledJob{Cron: "0 2 * * *", Dir: t.TempDir(), Commands: [][]string{{"x"}}}
	for name, dir := range map[string]string{"no folder": "", "not makeable": filepath.Join(file, "sub")} {
		useCrontabLockDir(t, dir)
		current := slowCrontab(t, "")
		if err := (crontabScheduler{}).Set("a-1", "SNAPSHOT", spec); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, found := ParseCronFromCrontab(current(), "a-1", "SNAPSHOT"); !found {
			t.Errorf("%s: the job was not written", name)
		}
	}
	dir := filepath.Join(t.TempDir(), UserCacheFolderName)
	useCrontabLockDir(t, dir)
	slowCrontab(t, "")
	RunDry(func() {
		if err := (crontabScheduler{}).Set("a-1", "SNAPSHOT", spec); err != nil {
			t.Error(err)
		}
	})
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("a dry run made the lock folder: %v", err)
	}
}

// A test never reaches the developer's own cache folder by default.
func TestCrontabLockHasNoFolderUnderTestByDefault(t *testing.T) {
	if dir, err := crontabLockDir(); dir != "" || err != nil {
		t.Errorf("crontabLockDir() = %q, %v under test", dir, err)
	}
}
