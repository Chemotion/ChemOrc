package engine

import (
	"archive/tar"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// restoreSteps is the installation of createSteps with the files of a
// snapshot set beside it. Docker answers every question of a database restore
// too; those with "psql" and "pg_isready" in them can be made to fail.
func restoreSteps(t *testing.T) (s *stepTrace, db, data, folder string) {
	t.Helper()
	s = createSteps(t)
	origBypass := backup.BypassBackupVerificationInTests
	backup.BypassBackupVerificationInTests = false
	t.Cleanup(func() { backup.BypassBackupVerificationInTests = origBypass })
	answer := func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		line := strings.Join(args, " ")
		if strings.Contains(line, "ps --status running") {
			return nil, nil
		}
		if !strings.Contains(line, "psql") && !strings.Contains(line, "pg_isready") {
			return s.query(args)
		}
		if err := s.outcome(line); err != nil {
			return nil, err
		}
		return []byte("accepting connections"), nil
	}
	core.ExecCommand = answer
	core.ExecCommandDir = func(_ string, in io.Reader, name string, args ...string) ([]byte, error) {
		return answer(in, name, args...)
	}
	prefix := core.WorkPath("set", "old-1-4.0.2-20260101-000000")
	writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotDBSuffix, string(coretest.FakeDumpGz()))
	writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotDataSuffix, string(coretest.FakeTarGz("data.txt")))
	writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotSettingsSuffix, "name: old-1\nconfig:\n  a: b\n")
	folder = prefix + core.SnapshotFolderSuffix
	writeFolderArchive(t, folder, tar.Header{Name: "./.env", Typeflag: tar.TypeReg})
	return s, prefix + core.SnapshotDBSuffix, prefix + core.SnapshotDataSuffix, folder
}

// restoreLeft says which files of a restore on its way are there now: the
// staged data archive and the folder with the prepared compose files.
func restoreLeft() string {
	var left []string
	if core.ExistingFile(filepath.Join(core.InstanceBackupDir("gamma-0a0b0c"), restoreStagingName)) {
		left = append(left, "staged data")
	}
	if found, _ := filepath.Glob(core.WorkPath(".restore-compose-*")); len(found) > 0 {
		left = append(left, "compose files")
	}
	return strings.Join(left, ", ")
}

// Each step of a restore into a new instance fails in turn: the error says
// which, and the new instance goes again, after the staged data and before the
// prepared compose files.
func TestInstanceRestoreFailsAtEveryStep(t *testing.T) {
	const removal = "compose down"
	fails := func(command string) func(*testing.T, *stepTrace) {
		return func(_ *testing.T, s *stepTrace) { s.fail[command] = coretest.ErrStubFailed }
	}
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, s *stepTrace)
		err   string
		made  bool // the instance was made before the failure
		last  string
	}{
		{
			name: "damaged dump",
			setup: func(t *testing.T, _ *stepTrace) {
				writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotDBSuffix, "x")
			},
			err: "cannot be restored: ",
		},
		{
			name: "damaged data archive",
			setup: func(t *testing.T, _ *stepTrace) {
				writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotDataSuffix, "x")
			},
			err: "the archive <work>/set/old-1-4.0.2-20260101-000000.data.tar.gz cannot be restored: ",
		},
		{
			name: "unreadable settings",
			setup: func(t *testing.T, _ *stepTrace) {
				writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotSettingsSuffix, "{")
			},
			err: "could not read the settings stored with the backup: ",
		},
		{
			name: "unreadable keys",
			setup: func(t *testing.T, _ *stepTrace) {
				writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotSecretsSuffix, "nonsense\n")
			},
			err: "could not read the backup's keys from <work>/set/old-1-4.0.2-20260101-000000.secrets.env: ",
		},
		{
			name: "unreadable compose files",
			setup: func(t *testing.T, _ *stepTrace) {
				writeInWork(t, "set/old-1-4.0.2-20260101-000000"+core.SnapshotComposeSuffix, "x")
			},
			err: "cannot read the compose files of the backup: ",
		},
		{name: "making the instance", setup: fails("compose up --no-start"), err: "Failed to create an instance to restore the files into: ", last: "compose up --no-start"},
		{name: "folder", setup: fails(":/archive:ro"), err: "Restoration process failed: ", made: true, last: ":/archive:ro"},
		{name: "database", setup: fails("psql"), err: "Restoration process failed: ", made: true},
		{
			name: "staging the data",
			setup: func(t *testing.T, s *stepTrace) {
				s.during["psql"] = func() { replaceByFolder(t, filepath.Join(core.InstanceBackupDir("gamma-0a0b0c"), restoreStagingName)) }
			},
			err: "Restoration process failed: could not stage <work>/set/old-1-4.0.2-20260101-000000.data.tar.gz: ", made: true,
		},
		{name: "data", setup: fails("tar xz"), err: "Restoration process failed: user data restoration failed: ", made: true, last: "tar xz"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, data, folder := restoreSteps(t)
			tc.setup(t, s)
			config, selected := instancesInMemory(t), selectedInMemory()
			atRemoval := "never removed"
			s.during[removal] = func() { atRemoval = restoreLeft() }
			var extracting string
			s.during["tar xz"] = func() { extracting = restoreLeft() }
			r := runTraced(t, s, func() error { return InstanceRestore(createDetails(nil), db, data, folder) })
			r.wantError(t, false, tc.err)
			var changes []string
			if tc.made {
				changes = []string{"modified: chem_orc.yml"} // written with the instance and again without it
			}
			wantLines(t, "changed files", r.changes, changes)
			if r.config != config || r.selected != selected {
				t.Errorf("in memory %s, selected %s; was %s, %s", r.config, r.selected, config, selected)
			}
			if tc.made && atRemoval != "compose files" {
				t.Errorf("there when the instance is removed: %s; want the compose files only", atRemoval)
			}
			if tc.last == "tar xz" && extracting != "staged data, compose files" {
				t.Errorf("there during the extraction: %s", extracting)
			}
			warned := slices.ContainsFunc(r.events, func(e string) bool {
				return strings.HasPrefix(e, "warn: Restoration process failed; removing the partially-created instance gamma. ")
			})
			if warned != tc.made {
				t.Errorf("said that the instance is removed: %v, want %v", warned, tc.made)
			}
			if tc.last == "" {
				return
			}
			at := slices.IndexFunc(r.commands, func(c string) bool {
				return strings.HasPrefix(c, "compose kill") || strings.HasPrefix(c, removal)
			})
			if at < 1 || !strings.Contains(r.commands[at-1], tc.last) {
				t.Errorf("ran\n%s\nwant %q as the last one before the removal", strings.Join(r.commands, "\n"), tc.last)
			}
		})
	}
}

// When the removal fails too, the error names both, and what the restore
// staged is gone all the same.
func TestInstanceRestoreReportsAFailedRemoval(t *testing.T) {
	s, db, data, _ := restoreSteps(t)
	s.fail["tar xz"], s.fail["compose down"] = coretest.ErrStubFailed, os.ErrPermission
	r := runTraced(t, s, func() error { return InstanceRestore(createDetails(nil), db, data, "") })
	r.wantError(t, false, "Restoration process failed: user data restoration failed: ", "; removing the partially-created instance gamma also failed: ")
	if left := restoreLeft(); left != "" {
		t.Errorf("left: %s", left)
	}
}

// A restore that works: the instance is off again at the end, the staged data
// is there until then, and what a caller set is not taken from the set.
func TestInstanceRestoreEndsWithTheInstanceOff(t *testing.T) {
	s, db, data, folder := restoreSteps(t)
	var atStop string
	s.during["compose stop"] = func() { atStop = restoreLeft() }
	s.fail["compose stop --timeout "+core.StopTimeoutSeconds+" [instances/gamma"] = coretest.ErrStubFailed // only a warning
	r := runTraced(t, s, func() error { return InstanceRestore(createDetails(nil), db, data, folder) })
	if r.err != nil {
		t.Fatal(r.err)
	}
	if atStop != "staged data, compose files" || restoreLeft() != "" {
		t.Errorf("there at the stop: %q, at the end: %q", atStop, restoreLeft())
	}
	if len(r.commands) < 1 || !strings.HasPrefix(r.commands[len(r.commands)-1], "compose stop ") {
		t.Errorf("ran\n%s\nwant a stop at the end", strings.Join(r.commands, "\n"))
	}
	if !strings.Contains(r.config, `"config":{"a":"b"}`) {
		t.Errorf("the settings of the set are not carried: %s", r.config)
	}
	stop := slices.IndexFunc(r.events, func(e string) bool { return strings.HasPrefix(e, "warn: Could not stop gamma after the restore") })
	if stop < 0 || stop > len(r.events)-2 {
		t.Errorf("events:\n%s", strings.Join(r.events, "\n"))
	}
	if secrets, err := backup.InstanceSecrets("gamma"); err != nil || len(secrets) == 0 {
		t.Errorf("the keys of the new instance: %d, %v", len(secrets), err)
	}
}
