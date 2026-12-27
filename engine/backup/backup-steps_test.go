package backup

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// The commands around the dump, as backupSteps records them.
const (
	stepAskRunning = "compose ps"
	stepStartDB    = "compose up -d db"
	stepReady      = "pg_isready"
	stepDump       = "chemotion backup"
	stepRemoveDump = "rm dump"
	stepArchive    = "restic backup"
	stepCheck      = "restic check"
	stepStopDB     = "compose stop db"
)

// backupSteps records which steps of a backup Docker is asked for. The step
// fails names fails; after a step, the function of its name runs.
type backupSteps struct {
	steps []string
	fails string
	after map[string]func()
}

// stepOf is the step a command belongs to, "" for one that only asks.
func stepOf(line string) string {
	switch {
	case strings.Contains(line, "ps --status running"):
		return stepAskRunning
	case strings.Contains(line, "up -d "+core.ServiceDB):
		return stepStartDB
	case strings.Contains(line, "pg_isready"):
		return stepReady
	case strings.Contains(line, "eln chemotion backup"):
		return stepDump
	case strings.Contains(line, `rm -f "/backup/$1"`):
		return stepRemoveDump
	case strings.HasSuffix(line, " "+core.ResticArchiveRoot):
		return stepArchive
	case strings.Contains(line, core.ImageRestic) && strings.HasSuffix(line, " check"):
		return stepCheck
	case strings.HasPrefix(line, "compose stop") && strings.HasSuffix(line, " "+core.ServiceDB):
		return stepStopDB
	}
	return ""
}

func (b *backupSteps) run(line string) error {
	step := stepOf(line)
	if step == "" {
		return nil
	}
	if len(b.steps) == 0 || b.steps[len(b.steps)-1] != step { // a repeated question once
		b.steps = append(b.steps, step)
	}
	if do := b.after[step]; do != nil {
		do()
	}
	if step == b.fails {
		return coretest.ErrStubFailed
	}
	return nil
}

// install puts b in place of Docker; dump writes what the dump step makes.
func (b *backupSteps) install(t *testing.T, dump func(dir string, args []string)) {
	t.Helper()
	origCall, origExec, origPause := core.CallVirtualizerDir, core.ExecCommandDir, dbReadyPause
	origBypass := BypassBackupVerificationInTests
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.ExecCommandDir, dbReadyPause = origCall, origExec, origPause
		BypassBackupVerificationInTests = origBypass
	})
	BypassBackupVerificationInTests = false
	dbReadyPause = time.Millisecond
	core.CallVirtualizerDir = func(dir string, args []string) error {
		line := strings.Join(args, " ")
		if stepOf(line) == stepDump && b.fails != stepDump {
			dump(dir, args)
		}
		return b.run(line)
	}
	core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		return nil, b.run(strings.Join(args, " "))
	}
}

// inTheWay puts a folder where a file is, so that reading it fails.
func inTheWay(t *testing.T, path string) {
	t.Helper()
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
}

// Each step of an archive fails in turn: what was begun before it is taken
// back, the private files first, then the dump, the database last.
func TestResticBackupFailsAtEveryStep(t *testing.T) {
	const dump = "backup-x.sql.gz"
	toDump := []string{stepAskRunning, stepStartDB, stepReady, stepDump}
	then := func(steps ...string) []string { return append(slices.Clone(toDump), steps...) }
	for _, tc := range []struct {
		name  string
		fails string
		after func(t *testing.T, b *backupSteps, instanceDir string)
		err   string
		steps []string
	}{
		{name: "asking what runs", fails: stepAskRunning, err: "could not list the running services: ", steps: toDump[:1]},
		{name: "starting the database", fails: stepStartDB, err: "failed to start the database container: ", steps: []string{stepAskRunning, stepStartDB, stepStopDB}},
		{name: "waiting for the database", fails: stepReady, err: "Database was not ready in time.", steps: []string{stepAskRunning, stepStartDB, stepReady, stepStopDB}},
		{name: "dump", fails: stepDump, err: "failed to create database dump for archive: ", steps: then(stepStopDB)},
		{
			name: "damaged dump",
			after: func(t *testing.T, b *backupSteps, instanceDir string) {
				b.after[stepDump] = func() { mustWrite(t, filepath.Join(instanceDir, "backup", dump), "x") }
			},
			err: "is damaged, nothing archived: ", steps: then(stepRemoveDump, stepStopDB),
		},
		{
			name: "compose files",
			after: func(t *testing.T, b *backupSteps, instanceDir string) {
				b.after[stepDump] = func() { inTheWay(t, filepath.Join(instanceDir, core.ComposeFilename)) }
			},
			err: "could not prepare the compose files for the archive: ", steps: then(stepRemoveDump, stepStopDB),
		},
		{
			name: "keys",
			after: func(t *testing.T, b *backupSteps, instanceDir string) {
				b.after[stepDump] = func() { mustWrite(t, filepath.Join(instanceDir, core.OrcComposeFilename), "services: [") }
			},
			err: "could not read the keys of inst1 for the archive: ", steps: then(stepRemoveDump, stepStopDB),
		},
		{name: "archive", fails: stepArchive, err: "restic backup failed: ", steps: then(stepArchive, stepRemoveDump, stepStopDB)},
		{name: "check", fails: stepCheck, err: "archive was created but its integrity check FAILED", steps: then(stepArchive, stepCheck, stepRemoveDump, stepStopDB)},
		{name: "removing the dump, a warning at most", fails: stepRemoveDump, steps: then(stepArchive, stepCheck, stepRemoveDump, stepStopDB)},
		{name: "stopping the database, a warning", fails: stepStopDB, steps: then(stepArchive, stepCheck, stepRemoveDump, stepStopDB)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resticTestSetup(t)
			resticTestMarkRepoInitialized(t, "inst1")
			instanceDir := resticTestInstance(t)
			private := func() []string {
				found, _ := filepath.Glob(filepath.Join(core.InstanceBackupDir("inst1-123"), core.ArchiveComposeScratchPrefix+"*"))
				return found
			}
			b := &backupSteps{fails: tc.fails, after: map[string]func(){}}
			b.after[stepArchive] = func() {
				if len(private()) != 1 {
					t.Errorf("private files while archiving: %v", private())
				}
			}
			b.after[stepRemoveDump] = func() {
				if len(private()) != 0 {
					t.Errorf("private files when the dump is removed: %v", private())
				}
			}
			if tc.after != nil {
				tc.after(t, b, instanceDir)
			}
			b.install(t, func(string, []string) {
				if err := os.WriteFile(filepath.Join(instanceDir, "backup", dump), gzipBytes(t, coretest.RestoreActiveTestDump), 0o600); err != nil {
					t.Error(err)
				}
			})
			err := ResticBackup("inst1")
			if (err == nil) != (tc.err == "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Errorf("error %v, want %q", err, tc.err)
			}
			if !slices.Equal(b.steps, tc.steps) {
				t.Errorf("steps %q\nwant  %q", b.steps, tc.steps)
			}
			if left := private(); len(left) != 0 {
				t.Errorf("left: %v", left)
			}
			if recorded := readArchiveStamp(core.InstanceArchiveDir("inst1-123")) != nil; recorded != (tc.err == "") {
				t.Errorf("its time is recorded: %v", recorded)
			}
		})
	}
}

// Each step of a snapshot fails in turn: the database is stopped again when
// the snapshot started it, and nothing of the set stays.
func TestTakeSnapshotFailsAtEveryStep(t *testing.T) {
	begun := []string{stepAskRunning, stepStartDB, stepReady, stepDump}
	stopped := append(slices.Clone(begun), stepStopDB)
	for _, tc := range []struct {
		name    string
		fails   string
		portion string
		dump    func(t *testing.T, backups string) // after the container wrote its files
		err     string
		steps   []string
	}{
		{name: "asking what runs", fails: stepAskRunning, err: "could not list the running services: ", steps: begun[:1]},
		{name: "starting the database", fails: stepStartDB, err: "failed to start the database container: ", steps: []string{stepAskRunning, stepStartDB, stepStopDB}},
		{name: "waiting for the database", fails: stepReady, err: "Database was not ready in time.", steps: []string{stepAskRunning, stepStartDB, stepReady, stepStopDB}},
		{name: "container", fails: stepDump, err: "container snapshot failed: ", steps: stopped},
		{
			name: "no data archive",
			dump: func(t *testing.T, backups string) { removeFiles(t, backups, core.SnapshotDataSuffix) },
			err:  "the container backup wrote no new data archive file to ", steps: stopped,
		},
		{
			name: "damaged data archive",
			dump: func(t *testing.T, backups string) { overwriteFiles(t, backups, core.SnapshotDataSuffix) },
			err:  "Data backup integrity check failed (the file is left at ", steps: stopped,
		},
		{
			name: "damaged dump",
			dump: func(t *testing.T, backups string) { overwriteFiles(t, backups, core.SnapshotDBSuffix) },
			err:  "Database backup integrity check failed (the file is left at ", steps: stopped,
		},
		{name: "stopping the database, a warning", fails: stepStopDB, steps: stopped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			internal := coretest.DuplicateTestSetup(t, "steps")
			backups := core.WorkPath(core.InstancesWord, internal, "backup")
			b := &backupSteps{fails: tc.fails}
			b.install(t, func(dir string, args []string) {
				_ = coretest.FakeSnapshotContainers(dir, args)
				// the links of the image's script
				for _, suffix := range []string{core.SnapshotDBSuffix, core.SnapshotDataSuffix} {
					if err := os.Symlink("moved-away", filepath.Join(backups, "backup"+suffix)); err != nil {
						t.Error(err)
					}
				}
				if tc.dump != nil {
					tc.dump(t, backups)
				}
			})
			set, err := TakeSnapshot("steps", core.PortionFull)
			if (err == nil) != (tc.err == "") || err != nil && !strings.Contains(err.Error(), tc.err) {
				t.Errorf("error %v, want %q", err, tc.err)
			}
			if !slices.Equal(b.steps, tc.steps) {
				t.Errorf("steps %q\nwant  %q", b.steps, tc.steps)
			}
			links, _ := filepath.Glob(filepath.Join(backups, "backup.*"))
			var ofTheSet []string
			entries, _ := os.ReadDir(core.InstanceBackupDir(internal))
			for _, e := range entries {
				if SnapshotFileRegexp(internal).MatchString(e.Name()) {
					ofTheSet = append(ofTheSet, e.Name())
				}
			}
			if tc.err == "" {
				if set.DB == "" || set.Data == "" || len(links) != 0 {
					t.Errorf("the set %+v, links left %v", set, links)
				}
			} else if len(ofTheSet) != 0 {
				t.Errorf("a failed snapshot left %v", ofTheSet)
			}
		})
	}
}

// removeFiles removes the container's files with this suffix.
func removeFiles(t *testing.T, dir, suffix string) {
	t.Helper()
	eachContainerFile(t, dir, suffix, os.Remove)
}

// overwriteFiles damages the container's files with this suffix.
func overwriteFiles(t *testing.T, dir, suffix string) {
	t.Helper()
	eachContainerFile(t, dir, suffix, func(path string) error { return os.WriteFile(path, []byte("x"), 0o600) })
}

func eachContainerFile(t *testing.T, dir, suffix string, do func(path string) error) {
	t.Helper()
	found, _ := filepath.Glob(filepath.Join(dir, "backup-*"+suffix))
	if len(found) == 0 {
		t.Errorf("no file with %s in %s", suffix, dir)
	}
	for _, path := range found {
		if err := do(path); err != nil {
			t.Error(err)
		}
	}
}
