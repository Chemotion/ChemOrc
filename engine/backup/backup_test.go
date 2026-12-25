package backup

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// A snapshot starts the database if it has to and stops it again
// afterwards; a database that was already running is left running.
func TestTakeSnapshot_LeavesDBAsFound(t *testing.T) {
	for _, dbRunning := range []bool{false, true} {
		t.Run(core.ToSprintf("dbRunning=%v", dbRunning), func(t *testing.T) {
			coretest.DuplicateTestSetup(t, "snapdbstate")
			core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
				if strings.Contains(strings.Join(args, " "), "ps --status running --services") {
					if dbRunning {
						return []byte("db\neln\n"), nil
					}
					return []byte(""), nil
				}
				return []byte("ok"), nil
			}
			var calls []string
			core.CallVirtualizerDir = func(dir string, args []string) error {
				calls = append(calls, strings.Join(args, " "))
				coretest.FakeSnapshotContainers(dir, args)
				return nil
			}
			if _, err := TakeSnapshot("snapdbstate", core.PortionDB); err != nil {
				t.Fatalf("TakeSnapshot failed: %v", err)
			}
			stopped := false
			for _, c := range calls {
				if c == "compose stop --timeout "+core.StopTimeoutSeconds+" "+core.ServiceDB {
					stopped = true
				}
			}
			if stopped == dbRunning {
				t.Errorf("db running before: %v, stopped after: %v (calls %v)", dbRunning, stopped, calls)
			}
		})
	}
}

func TestTakeSnapshot_OneToolOwnedStamp(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "snap")
	sharedBackup := core.WorkPath(core.InstancesWord, internal, "backup")
	// A leftover of an earlier, failed run must be left alone, not taken
	// for this run's dump.
	leftover := filepath.Join(sharedBackup, "backup-000101-000000.sql.gz")
	if err := os.WriteFile(leftover, coretest.FakeDumpGz(), 0644); err != nil {
		t.Fatal(err)
	}

	seed, id, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}

	set, err := TakeSnapshot("snap", core.PortionFull)
	if err != nil {
		t.Fatalf("TakeSnapshot failed: %v", err)
	}
	want := core.ToSprintf("%s-%s-%s", internal, "4.0", set.Stamp)
	// every set carries a copy of the installation's key
	if _, got, err := core.ReadInstallationFile(set.Installation); err != nil || got != id {
		t.Errorf("the set's copy of the installation key: id %q, %v; want %s", got, err, id)
	}
	for path, suffix := range map[string]string{set.DB: core.SnapshotDBSuffix, set.Data: core.SnapshotDataSuffix, set.Folder: core.SnapshotFolderSuffix, set.Installation: core.SnapshotInstallationSuffix, set.Compose: core.SnapshotComposeSuffix} {
		if filepath.Base(path) != want+suffix {
			t.Errorf("snapshot file %q, want %q (chemOrc's stamp, not the container's)", filepath.Base(path), want+suffix)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("snapshot file missing: %v", err)
		}
		if info.Mode().Perm() != core.SnapshotFileMode {
			t.Errorf("%s has mode %o, want %o", filepath.Base(path), info.Mode().Perm(), core.SnapshotFileMode)
		}
	}
	if !core.ExistingFile(leftover) {
		t.Errorf("the leftover dump of an earlier run was moved or removed")
	}
}

func TestTakeSnapshot_PortionDBOnly(t *testing.T) {
	coretest.DuplicateTestSetup(t, "snapdb")
	set, err := TakeSnapshot("snapdb", core.PortionDB)
	if err != nil {
		t.Fatalf("TakeSnapshot failed: %v", err)
	}
	if set.DB == "" || set.Data != "" || set.Folder != "" {
		t.Errorf("a db snapshot should hold only the dump, got %+v", set)
	}
	if _, err := TakeSnapshot("snapdb", "everything"); err == nil {
		t.Error("an unknown portion must be refused")
	}
}

// A dump that can't be moved into the snapshot folder fails the snapshot —
// it must not warn, delete the source anyway and report success — and the
// dump stays where the container wrote it.
func TestTakeSnapshot_FailedMoveKeepsTheOnlyCopy(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root ignores the read-only folder this test relies on")
	}
	internal := coretest.DuplicateTestSetup(t, "snapro")
	// The container writes its dump, and then the folder can't be written
	// any more (as on a disk that went read-only): the dump can't be
	// renamed into the set, nor copied beside it.
	dest := core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "chemotion backup") {
			if err := os.WriteFile(filepath.Join(dest, "backup-010101-000001.sql.gz"), coretest.FakeDumpGz(), 0644); err != nil {
				return err
			}
			return os.Chmod(dest, 0500)
		}
		return nil
	}
	t.Cleanup(func() { _ = os.Chmod(dest, 0700) })

	_, err := TakeSnapshot("snapro", core.PortionDB)
	if err == nil || !strings.Contains(err.Error(), "left at") {
		t.Fatalf("expected the snapshot to fail and name where the dump is, got %v", err)
	}
	left, _ := ContainerBackupFiles(dest)
	if len(left) != 1 {
		t.Errorf("expected the container's dump to stay where it was written, found %v", left)
	}
}

// Two new dumps after one run can't be told apart: refuse rather than guess.
func TestTakeSnapshot_AmbiguousContainerOutput(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "snapamb")
	sharedBackup := core.WorkPath(core.InstancesWord, internal, "backup")
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if coretest.FakeSnapshotContainers(dir, args) == nil && strings.Contains(strings.Join(args, " "), "chemotion backup") {
			_ = os.WriteFile(filepath.Join(sharedBackup, "backup-991231-235959.sql.gz"), coretest.FakeDumpGz(), 0644)
		}
		return nil
	}
	if _, err := TakeSnapshot("snapamb", core.PortionDB); err == nil || !strings.Contains(err.Error(), "expected one") {
		t.Fatalf("expected an error about two new dumps, got %v", err)
	}
	entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder))
	for _, e := range entries {
		if SnapshotFileRegexp(internal).MatchString(e.Name()) {
			t.Errorf("a failed snapshot left a file of its set: %s", e.Name())
		}
	}
}

func TestTakeSnapshot_DryRunWritesNothing(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "snapdry")
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	set, err := TakeSnapshot("snapdry", core.PortionFull)
	if err != nil {
		t.Fatalf("dry-run snapshot failed: %v", err)
	}
	if set.DB != "" || core.ExistingFile(core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)) {
		t.Errorf("a dry-run snapshot wrote files: %+v", set)
	}
}

func TestMoveIntoSnapshot_CopyFallback(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.sql.gz")
	if err := os.WriteFile(src, []byte("dump"), 0644); err != nil {
		t.Fatal(err)
	}
	// dest exists: refused, source untouched
	dest := filepath.Join(dir, "dest.sql.gz")
	if err := os.WriteFile(dest, []byte("other"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := moveIntoSnapshot(src, dest); err == nil {
		t.Error("moving onto an existing file must fail")
	}
	if !core.ExistingFile(src) {
		t.Fatal("the source was removed after a failed move")
	}
	// copy path: the copy is complete, private, and the source is gone
	other := filepath.Join(dir, "copy.sql.gz")
	if err := core.CopyFileMode(src, other, core.SnapshotFileMode); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(other)
	info, _ := os.Stat(other)
	if string(b) != "dump" || info.Mode().Perm() != core.SnapshotFileMode {
		t.Errorf("copy = %q mode %o", b, info.Mode().Perm())
	}
	if err := core.CopyFileMode(src, other, core.SnapshotFileMode); err == nil {
		t.Error("copyFileMode must not overwrite an existing file")
	}
}

// Files the container wrote as root are handed to the user (busybox chown
// + chmod 600) before they are moved; where that fails they are copied into
// new files of the user's instead, and the root-owned originals removed.
func TestTakeSnapshot_ClaimsRootOwnedFiles(t *testing.T) {
	for _, claimWorks := range []bool{true, false} {
		t.Run(core.ToSprintf("claimWorks=%v", claimWorks), func(t *testing.T) {
			internal := coretest.DuplicateTestSetup(t, "snaproot")
			origOwned := core.OwnedByCurrentUser
			t.Cleanup(func() { core.OwnedByCurrentUser = origOwned })
			claimed := map[string]bool{}
			// Every file in shared/backup and every .partial- archive starts
			// out as root's; a successful chown makes it the user's.
			core.OwnedByCurrentUser = func(path string) (bool, error) {
				if _, err := os.Lstat(path); err != nil {
					return false, err
				}
				base := filepath.Base(path)
				if containerBackupRegexp.MatchString(base) || strings.HasPrefix(base, ".partial-") {
					return claimed[base], nil
				}
				return true, nil
			}
			var chowns []string
			core.CallVirtualizer = func(args []string) error {
				joined := strings.Join(args, " ")
				if strings.Contains(joined, ":/claim") {
					chowns = append(chowns, joined)
					if !claimWorks {
						return coretest.ErrStubFailed
					}
					for a := range strings.FieldsSeq(joined) {
						claimed[strings.Trim(a, "'")] = true
					}
					return nil
				}
				coretest.FakeSnapshotContainers("", args)
				return nil
			}

			set, err := TakeSnapshot("snaproot", core.PortionFull)
			if err != nil {
				t.Fatalf("TakeSnapshot failed: %v", err)
			}
			if len(chowns) != 2 { // the dump + data archive, the external archive
				t.Fatalf("expected two busybox chown runs, got %d: %v", len(chowns), chowns)
			}
			want := core.ToSprintf("chown -h %d:%d -- ", os.Getuid(), os.Getgid())
			for _, c := range chowns {
				if !strings.Contains(c, want) || !strings.Contains(c, "chmod 600") {
					t.Errorf("claim command %q lacks %q / chmod 600", c, want)
				}
			}
			for _, p := range []string{set.DB, set.Data, set.Folder} {
				info, err := os.Stat(p)
				if err != nil {
					t.Fatalf("snapshot file missing: %v", err)
				}
				if info.Mode().Perm() != core.SnapshotFileMode {
					t.Errorf("%s has mode %o, want %o", filepath.Base(p), info.Mode().Perm(), core.SnapshotFileMode)
				}
			}
			left, _ := ContainerBackupFiles(core.WorkPath(core.InstancesWord, internal, "backup"))
			if len(left) != 0 {
				t.Errorf("originals left in shared/backup: %v", left)
			}
			entries, _ := os.ReadDir(set.Dir)
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") {
					t.Errorf("temporary file left in the snapshot folder: %s", e.Name())
				}
			}
		})
	}
}

// A running database is left alone: `up` would start dbupgrade, which works
// on its files, beside it.
func TestStartDB(t *testing.T) {
	coretest.CoreTestFixture(t)
	orig := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = orig }()
	for running, want := range map[bool]string{true: "", false: "compose up -d db"} {
		var calls []string
		core.CallVirtualizerDir = func(_ string, args []string) error {
			calls = append(calls, strings.Join(args, " "))
			return nil
		}
		if err := startDB("x", running); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(calls, ", "); got != want {
			t.Errorf("database running %v: ran %q, want %q", running, got, want)
		}
	}
}

// The snapshot runs `chemotion backup` in a one-off eln container,
// after db is up and answering (the one-off has --no-deps).
func TestTakeSnapshot_OneOffElnArgv(t *testing.T) {
	for portion, want := range map[string]string{
		core.PortionDB:   "compose run --rm --no-deps --cap-add DAC_OVERRIDE -e BACKUP_WHAT=db eln chemotion backup",
		core.PortionFull: "compose run --rm --no-deps --cap-add DAC_OVERRIDE eln chemotion backup",
	} {
		t.Run(portion, func(t *testing.T) {
			coretest.DuplicateTestSetup(t, "snapargv")
			var calls []string
			core.CallVirtualizerDir = func(dir string, args []string) error {
				calls = append(calls, strings.Join(args, " "))
				_ = coretest.FakeSnapshotContainers(dir, args)
				return nil
			}
			if _, err := TakeSnapshot("snapargv", portion); err != nil {
				t.Fatalf("TakeSnapshot failed: %v", err)
			}
			up, run := -1, -1
			for i, c := range calls {
				if c == "compose up -d db" && up < 0 {
					up = i
				}
				if c == want {
					run = i
				}
			}
			if run < 0 {
				t.Fatalf("no %q in %v", want, calls)
			}
			if up < 0 || up > run {
				t.Errorf("db must be started before the one-off: %v", calls)
			}
		})
	}
}

// An instance taken over from chemCLI has chemCLI's /backup mount
// (./shared/backup) in compose.orc.yml until chemOrc writes that file again,
// which the snapshot does before the container runs. The container writes
// where the files say at that moment, so that is where the snapshot must
// look for the dump, not where the old file said.
func TestTakeSnapshot_FindsTheDumpAfterTheMountChanged(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "takenover")
	instanceDir := core.WorkPath(core.InstancesWord, internal)
	orc := filepath.Join(instanceDir, core.OrcComposeFilename)
	old := "services:\n  eln:\n    volumes:\n      - ./shared/backup:/backup\n"
	if err := os.WriteFile(orc, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	if got := GetBackupMountPath(instanceDir); got != "./shared/backup" {
		t.Fatalf("set-up: the mount is %q, want chemCLI's ./shared/backup", got)
	}
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "eln chemotion backup") {
			// Docker mounts what the compose files say when the container starts.
			target := filepath.Join(dir, GetBackupMountPath(dir))
			_ = os.MkdirAll(target, 0755)
			_ = os.WriteFile(filepath.Join(target, "backup-010101-000001"+core.SnapshotDBSuffix), coretest.FakeDumpGz(), 0644)
			_ = os.WriteFile(filepath.Join(target, "backup-010101-000001"+core.SnapshotDataSuffix), coretest.FakeTarGz("data.txt"), 0644)
			return nil
		}
		if err := coretest.FakeSnapshotContainers(dir, args); err != coretest.ErrStubFailed {
			return err
		}
		return nil // starting and stopping the database
	}
	if _, err := TakeSnapshot("takenover", core.PortionFull); err != nil {
		t.Fatalf("the first snapshot after the takeover failed: %v", err)
	}
	if got := GetBackupMountPath(instanceDir); got != core.BackupMountSource {
		t.Errorf("after the snapshot the mount is %q, want chemOrc's %s", got, core.BackupMountSource)
	}
}
