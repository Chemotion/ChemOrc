package backup

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// resticTestSetup wires up a temp WorkDir + fresh SafeViper config with a
// single registered instance ("inst1" -> "inst1-123"); restored automatically
// via t.Cleanup.
func resticTestSetup(t *testing.T) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")
	_ = core.WriteConfig(false)
}

// resticTestStubExec installs a stub ExecCommandDir and returns a restorer.
func resticTestStubExec(fn func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error)) (restore func()) {
	orig := core.ExecCommandDir
	core.ExecCommandDir = fn
	return func() { core.ExecCommandDir = orig }
}

// resticTestStubExecContext installs a stub ExecCommandContext and returns
// a restorer.
func resticTestStubExecContext(fn func(ctx context.Context, stdin io.Reader, name string, args ...string) ([]byte, error)) (restore func()) {
	orig := core.ExecCommandContext
	core.ExecCommandContext = fn
	return func() { core.ExecCommandContext = orig }
}

// resticTestStubVirtualizer installs a stub CallVirtualizerDir and returns a restorer.
func resticTestStubVirtualizer(fn func(dir string, args []string) error) (restore func()) {
	orig := core.CallVirtualizerDir
	core.CallVirtualizerDir = fn
	return func() { core.CallVirtualizerDir = orig }
}

// resticTestMarkRepoInitialized creates the restic "config" file so that
// ensureResticRepoInitialized short-circuits without invoking `restic init`.
func resticTestMarkRepoInitialized(t *testing.T, givenName string) {
	t.Helper()
	name := core.GetInternalName(givenName)
	repoDir := core.WorkPath(core.InstancesWord, name, core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(repoDir); err != nil {
		t.Fatalf("failed to create repo dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(repoDir, "config"), []byte("{}")); err != nil {
		t.Fatalf("failed to write repo config marker: %v", err)
	}
	// a real repository's password is in the config
	coretest.SetArchivePassword(t, name, "test-password")
}

// --- getResticPassword ---

func TestGetResticPassword_GeneratesAndPersists(t *testing.T) {
	resticTestSetup(t)

	if got := coretest.ArchivePasswordOf(t, "inst1-123"); got != "" {
		t.Fatalf("expected no restic password set initially, got %q", got)
	}

	if _, err := GetResticPassword("inst1", false); err == nil {
		t.Fatalf("expected no password to be generated without create")
	}
	if got := coretest.ArchivePasswordOf(t, "inst1-123"); got != "" {
		t.Fatalf("a lookup without create generated a password: %q", got)
	}

	first, err := GetResticPassword("inst1", true)
	if err != nil || first == "" {
		t.Fatalf("expected getResticPassword to generate a non-empty password, got %q, %v", first, err)
	}
	if got := coretest.ArchivePasswordOf(t, "inst1-123"); got != first {
		t.Fatalf("expected password to be persisted in the credentials file, got %q vs %q", got, first)
	}

	second, err := GetResticPassword("inst1", false)
	if err != nil || second != first {
		t.Errorf("expected the stored password on the second call, got %q (%v) vs %q", second, err, first)
	}
}

// An existing repository whose password is missing from the credentials file must
// never get a new one: it could not open the repository, and the next
// `restic init` would fail or the archives would be orphaned.
func TestGetResticPassword_NeverRegeneratesForExistingRepo(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	coretest.SetArchivePassword(t, "inst1-123", "")

	_, err := GetResticPassword("inst1", true)
	if err == nil {
		t.Fatalf("expected an error for an existing repository without a password")
	}
	if !strings.Contains(err.Error(), "cannot open the existing archives") {
		t.Errorf("error should explain why no new password is made, got: %v", err)
	}
	if got := coretest.ArchivePasswordOf(t, "inst1-123"); got != "" {
		t.Errorf("a password was generated for an existing repository: %q", got)
	}
}

// --- ResticSnapshots ---

func TestResticSnapshots_SortsByTimeDescending(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")

	const canned = `[
		{"id":"aaa1","time":"2026-01-01T10:00:00Z","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"ccc3","time":"2026-03-01T10:00:00Z","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"bbb2","time":"2026-02-01T10:00:00Z","paths":["/data"],"hostname":"h","username":"u"}
	]`

	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(canned), nil
	})()

	snaps, err := ResticSnapshots("inst1")
	if err != nil {
		t.Fatalf("ResticSnapshots returned unexpected error: %v", err)
	}
	if len(snaps) != 3 {
		t.Fatalf("expected 3 snapshots, got %d", len(snaps))
	}
	wantOrder := []string{"ccc3", "bbb2", "aaa1"}
	for i, id := range wantOrder {
		if snaps[i].ID != id {
			t.Errorf("expected snapshot[%d].ID = %q (newest first), got %q", i, id, snaps[i].ID)
		}
	}
}

// The archives' copies of the installation key are read newest first until
// one is accepted; an archive without a copy is skipped, and so is a copy
// holding an Ed25519-only key (one without `alg`).
func TestResticInstallationKeys(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	newer, _, _ := core.NewInstallationKey()
	older, olderID, _ := core.NewInstallationKey()
	ed25519Only := core.InstallationKey{Alg: core.SignatureAlgEd25519, Seed: newer.Seed[:40] + "AAA="} // another seed of 32 bytes
	copies := map[string]core.InstallationKey{"ccc3": newer, "bbb2": ed25519Only, "aaa1": older}       // ddd4 has none
	var dumped []string
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if i := slices.Index(args, "dump"); i >= 0 {
			dumped = append(dumped, args[i+1])
			if args[i+2] != core.ResticArchiveInstallation {
				t.Errorf("dumped %s", args[i+2])
			}
			key, ok := copies[args[i+1]]
			if !ok {
				return []byte("path not found"), coretest.ErrStubFailed
			}
			content, _ := core.InstallationFileContent(key)
			if key.Alg == core.SignatureAlgEd25519 {
				content = []byte("id: x\nkey: " + key.Seed + "\n") // a key that names no algorithm
			}
			return append([]byte("Unable to find image 'restic' locally\n"), content...), nil
		}
		return []byte(`[{"id":"aaa1","time":"2026-01-01T10:00:00Z","paths":["/archive"]},{"id":"ccc3","time":"2026-03-01T10:00:00Z","paths":["/archive"]},{"id":"bbb2","time":"2026-02-01T10:00:00Z","paths":["/archive"]},{"id":"ddd4","time":"2026-02-15T10:00:00Z","paths":["/archive"]}]`), nil
	})()

	seeds := ResticInstallationKeys("inst1", func(id string) bool { return id == olderID })
	if !slices.Equal(seeds, []core.InstallationKey{newer, older}) || !slices.Equal(dumped, []string{"ccc3", "ddd4", "bbb2", "aaa1"}) {
		t.Errorf("seeds %v (dumped %v)", len(seeds), dumped)
	}
	dumped = nil
	if seeds := ResticInstallationKeys("inst1", func(string) bool { return true }); len(seeds) != 1 || seeds[0] != newer || len(dumped) != 1 {
		t.Errorf("an accepted copy should end the search: %d seeds, dumped %v", len(seeds), dumped)
	}
}

// Docker's own messages (here: an on-demand image pull) share the combined
// output with restic's JSON.
func TestResticSnapshots_JSONAfterDockerMessages(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")

	out := "Unable to find image 'restic/restic:0.19.1' locally\n0.19.1: Pulling from restic/restic\nStatus: Downloaded newer image\n" +
		`[{"id":"aaa1","time":"2026-01-01T10:00:00Z","paths":["/archive"]}]` + "\n"
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(out), nil
	})()

	snaps, err := ResticSnapshots("inst1")
	if err != nil || len(snaps) != 1 || snaps[0].ID != "aaa1" {
		t.Fatalf("expected the one snapshot behind docker's messages, got %#v, %v", snaps, err)
	}
}

// Output that is not a snapshot list is restic's message: show it, never
// report "no archives".
func TestResticSnapshots_MalformedJSONIsAnError(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")

	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("Fatal: something restic says"), nil
	})()

	_, err := ResticSnapshots("inst1")
	if err == nil || !strings.Contains(err.Error(), "Fatal: something restic says") {
		t.Fatalf("expected an error carrying restic's output, got %v", err)
	}
}

func TestResticSnapshots_ExecFailurePropagates(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")

	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("boom"), core.ToError("exec failed")
	})()

	_, err := ResticSnapshots("inst1")
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected the error and restic's output to propagate, got %v", err)
	}
}

// Listing (and pruning) an instance that has no repository returns nothing
// and creates nothing: no container, no repository folder, no password.
func TestResticSnapshotsAndPrune_NoRepoCreatesNothing(t *testing.T) {
	resticTestSetup(t)

	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		t.Errorf("no command may run without a repository, got %s %v", name, args)
		return nil, nil
	})()

	snaps, err := ResticSnapshots("inst1")
	if err != nil || snaps == nil || len(snaps) != 0 {
		t.Fatalf("expected an empty list, got %#v, %v", snaps, err)
	}
	if _, err := ResticPrune("inst1"); err != nil {
		t.Fatalf("expected pruning without a repository to be a no-op, got %v", err)
	}
	if exists, _ := core.PathExists(core.WorkPath(core.InstancesWord, "inst1-123", core.InstanceArchiveFolder)); exists {
		t.Errorf("listing created the repository folder")
	}
	if got := coretest.ArchivePasswordOf(t, "inst1-123"); got != "" {
		t.Errorf("listing generated a password: %q", got)
	}
}

// --- ResticBackup ---

const resticTestCompose = `services:
  eln:
    image: complat/chemotion:eln-4.0.2
    volumes:
      - ./shared/pullin:/shared
      - ./backup:/backup
      - chemotion_data:/chemotion/data/
      - chemotion:/chemotion/app
volumes:
  chemotion:
    name: chemotion_app
  chemotion_data:
    name: chemotion_data
`

const resticTestOverride = `name: inst1-123
volumes:
  chemotion:
    name: inst1-123_chemotion_app
  chemotion_data:
    name: inst1-123_chemotion_data
`

// resticTestInstance writes the instance's compose files and returns its folder.
func resticTestInstance(t *testing.T) string {
	t.Helper()
	dir := core.WorkPath(core.InstancesWord, "inst1-123")
	if err := os.MkdirAll(filepath.Join(dir, "backup"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.ComposeFilename), []byte(resticTestCompose), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.OrcComposeFilename), []byte(resticTestOverride), 0644); err != nil {
		t.Fatal(err)
	}
	return dir
}

// resticTestDumpingVirtualizer stubs CallVirtualizerDir: the one-off eln's
// `chemotion backup` writes dumpName into the backup folder (unless dumpName is
// empty); every call is recorded.
func resticTestDumpingVirtualizer(t *testing.T, instanceDir, dumpName string, calls *[][]string) func() {
	return resticTestStubVirtualizer(func(dir string, args []string) error {
		*calls = append(*calls, args)
		if strings.Contains(strings.Join(args, " "), "chemotion backup") && dumpName != "" {
			if err := os.WriteFile(filepath.Join(instanceDir, "backup", dumpName), gzipBytes(t, coretest.RestoreActiveTestDump), 0644); err != nil {
				t.Errorf("stub dump: %v", err)
			}
		}
		return nil
	})
}

func TestResticBackup_Success(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	instanceDir := resticTestInstance(t)
	// a leftover dump of an earlier run must not be the one archived
	leftover := filepath.Join(instanceDir, "backup", "backup-2026-01-01T00-00.sql.gz")
	if err := os.WriteFile(leftover, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	const dump = "backup-2026-12-03T10-00.sql.gz"
	// the installation's key goes into every archive
	seed, _, _ := core.NewInstallationKey()
	if err := core.WriteInstallationFile(core.InstallationFilePath(), seed, true); err != nil {
		t.Fatal(err)
	}

	var virtualizerArgs [][]string
	defer resticTestDumpingVirtualizer(t, instanceDir, dump, &virtualizerArgs)()

	var execArgs [][]string
	var composeSource string
	var composeMembers map[string][]byte
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		execArgs = append(execArgs, args)
		if strings.Contains(strings.Join(args, " "), "ps --status running") {
			return []byte("db\neln\n"), nil // a running instance: db stays up
		}
		if i := slices.Index(args, "--output"); i > 0 && args[i-1] == "config" {
			return nil, os.WriteFile(args[i+1], []byte("name: inst1-123\n"), 0600)
		}
		// the compose archive, as restic sees it while it archives
		for _, a := range args {
			if src, ok := strings.CutSuffix(a, ":"+core.ResticArchiveCompose+":ro"); ok {
				composeSource = src
				members, err := ReadComposeArchive(src)
				if err != nil {
					t.Errorf("the compose archive restic gets: %v", err)
				}
				composeMembers = members
			}
		}
		return []byte("ok"), nil
	})()

	if err := ResticBackup("inst1"); err != nil {
		t.Fatalf("expected ResticBackup to succeed, got error: %v", err)
	}
	// its time is recorded for the freshness check
	if at := readArchiveStamp(core.InstanceArchiveDir("inst1-123")); at == nil || time.Since(*at) > time.Minute {
		t.Errorf("the archive's time was not recorded: %v", at)
	}
	// the compose files and Compose's view of them go into every archive,
	// from a private file that is removed afterwards
	if composeMembers[core.ComposeFilename] == nil || composeMembers[core.OrcComposeFilename] == nil || string(composeMembers[core.ComposeConfigFilename]) != "name: inst1-123\n" {
		t.Errorf("the archive's compose files: %v", slices.Collect(maps.Keys(composeMembers)))
	}
	if composeSource == "" || core.ExistingFile(composeSource) {
		t.Errorf("the compose archive %q was not mounted, or not removed afterwards", composeSource)
	}

	// the database runs: it is not started again
	if len(virtualizerArgs) != 2 {
		t.Fatalf("expected 2 CallVirtualizerDir invocations (db dump, cleanup), got %v", virtualizerArgs)
	}
	if got := strings.Join(virtualizerArgs[0], " "); got != "compose run --rm --no-deps --cap-add DAC_OVERRIDE -e BACKUP_WHAT=db eln chemotion backup" {
		t.Errorf("dump argv = %q", got)
	}
	cleanup := virtualizerArgs[1]
	if cleanup[len(cleanup)-1] != dump || strings.Contains(strings.Join(cleanup, " "), "backup-*") {
		t.Errorf("cleanup must remove exactly the new dump, got %q", cleanup)
	}

	var backupArgs []string
	foundCheck := false
	for _, args := range execArgs {
		if slices.Contains(args, "backup") && slices.Contains(args, core.ImageRestic) {
			backupArgs = args
		}
		if slices.Contains(args, "check") {
			foundCheck = true
		}
	}
	if backupArgs == nil {
		t.Fatalf("expected a restic backup invocation, got calls: %v", execArgs)
	}
	for _, want := range []string{
		instanceDir + ":" + core.ResticArchiveInstance + ":ro",
		filepath.Join(instanceDir, "backup", dump) + ":" + core.ResticArchiveDBDump + ":ro",
		"inst1-123_chemotion_data:" + core.ResticArchiveData + ":ro",
		resticAbs(core.InstallationFilePath()) + ":" + core.ResticArchiveInstallation + ":ro",
	} {
		if !slices.Contains(backupArgs, want) {
			t.Errorf("restic backup lacks mount %q: %q", want, backupArgs)
		}
	}
	// what a full snapshot holds besides: the settings (and the keys, when
	// the instance has any)
	settingsMounted := false
	for _, a := range backupArgs {
		if strings.HasSuffix(a, ":"+core.ResticArchiveSettings+":ro") {
			settingsMounted = true
		}
	}
	if !settingsMounted {
		t.Errorf("restic backup lacks the settings: %q", backupArgs)
	}
	tail := strings.Join(backupArgs[slices.Index(backupArgs, core.ImageRestic):], " ")
	for _, want := range []string{
		"backup --host chemorc-inst1-123",
		"--exclude " + core.ResticArchiveInstance + "/shared/log",
		"--exclude " + core.ResticArchiveInstance + "/" + core.InstanceBackupFolder,
		"--exclude " + core.ResticArchiveInstance + "/" + core.InstanceArchiveFolder,
	} {
		if !strings.Contains(tail, want) {
			t.Errorf("restic backup argv lacks %q: %s", want, tail)
		}
	}
	if backupArgs[len(backupArgs)-1] != core.ResticArchiveRoot {
		t.Errorf("restic must back up %s, got %q", core.ResticArchiveRoot, backupArgs)
	}
	if !foundCheck {
		t.Errorf("expected a restic 'check' invocation, got calls: %v", execArgs)
	}
}

func TestResticDataSource(t *testing.T) {
	resticTestSetup(t)
	instanceDir := resticTestInstance(t)

	src, isVolume, err := resticDataSource(instanceDir, "inst1-123")
	if err != nil || src != "inst1-123_chemotion_data" || !isVolume {
		t.Errorf("override's volume name: got %q, %v, %v", src, isVolume, err)
	}

	// no override: compose's default name <project>_<key>
	_ = os.Remove(filepath.Join(instanceDir, core.OrcComposeFilename))
	_ = os.WriteFile(filepath.Join(instanceDir, core.ComposeFilename), []byte("services:\n  eln:\n    volumes:\n      - userdata:/chemotion/data\n"), 0644)
	if src, isVolume, err = resticDataSource(instanceDir, "inst1-123"); err != nil || src != "inst1-123_userdata" || !isVolume {
		t.Errorf("default volume name: got %q, %v, %v", src, isVolume, err)
	}

	// a bind mount, relative to the instance folder
	_ = os.WriteFile(filepath.Join(instanceDir, core.ComposeFilename), []byte("services:\n  eln:\n    volumes:\n      - ./userdata:/chemotion/data/\n"), 0644)
	if src, isVolume, err = resticDataSource(instanceDir, "inst1-123"); err != nil || src != filepath.Join(instanceDir, "userdata") || isVolume {
		t.Errorf("bind mount: got %q, %v, %v", src, isVolume, err)
	}

	// nothing at /chemotion/data: an error, never an archive without user data
	_ = os.WriteFile(filepath.Join(instanceDir, core.ComposeFilename), []byte("services:\n  eln:\n    volumes:\n      - x:/elsewhere\n"), 0644)
	if _, _, err = resticDataSource(instanceDir, "inst1-123"); err == nil {
		t.Errorf("expected an error when no data volume is mounted")
	}
}

func TestResticBackup_FailsWithoutDataVolume(t *testing.T) {
	resticTestSetup(t)
	resticTestInstance(t)
	var calls [][]string
	defer resticTestStubVirtualizer(func(dir string, args []string) error {
		calls = append(calls, args)
		return nil
	})()
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, "inspect") {
			return []byte("no such volume"), core.ToError("exit status 1")
		}
		t.Errorf("nothing may run after the data volume check failed: %q", args)
		return nil, nil
	})()

	err := ResticBackup("inst1")
	if err == nil || !strings.Contains(err.Error(), "inst1-123_chemotion_data") {
		t.Fatalf("expected an error naming the missing data volume, got %v", err)
	}
	if len(calls) != 0 {
		t.Errorf("no dump may be taken: %v", calls)
	}
	if resticRepoExists("inst1-123") || coretest.ArchivePasswordOf(t, "inst1-123") != "" {
		t.Errorf("no repository or password may be created")
	}
}

func TestResticBackup_FailsWhenDbDumpFails(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	resticTestInstance(t)

	defer resticTestStubVirtualizer(func(dir string, args []string) error {
		// Simulate a pg_dump failure: the one-off run fails, db starts.
		if strings.Contains(strings.Join(args, " "), "chemotion backup") {
			return coretest.ErrStubFailed
		}
		return nil
	})()
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("ok"), nil
	})()

	err := ResticBackup("inst1")
	if err == nil {
		t.Fatalf("expected ResticBackup to fail when database dump creation fails")
	}
	if !strings.Contains(err.Error(), "database dump") {
		t.Errorf("expected error to mention database dump failure, got: %v", err)
	}
}

// The executor reporting success without writing a dump must not produce an
// archive without a database.
func TestResticBackup_FailsWhenNoDumpWritten(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	instanceDir := resticTestInstance(t)
	var calls [][]string
	defer resticTestDumpingVirtualizer(t, instanceDir, "", &calls)()
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, "backup") {
			t.Errorf("restic backup must not run without a dump: %q", args)
		}
		return []byte("ok"), nil
	})()

	err := ResticBackup("inst1")
	if err == nil || !strings.Contains(err.Error(), "was not written") {
		t.Fatalf("expected an error for a missing dump, got %v", err)
	}
}

func TestResticBackup_FailsWhenResticBackupCommandFails(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	instanceDir := resticTestInstance(t)

	var calls [][]string
	defer resticTestDumpingVirtualizer(t, instanceDir, "backup-x.sql.gz", &calls)()
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, core.ResticArchiveRoot) {
			return []byte("restic backup exploded"), core.ToError("restic backup exploded")
		}
		if strings.Contains(strings.Join(args, " "), "ps --status running") {
			return []byte("db\n"), nil
		}
		return []byte("ok"), nil
	})()

	err := ResticBackup("inst1")
	if err == nil {
		t.Fatalf("expected ResticBackup to fail when the restic backup command fails")
	}
	if !strings.Contains(err.Error(), "restic backup failed") {
		t.Errorf("expected error to mention restic backup failure, got: %v", err)
	}
	if last := calls[len(calls)-1]; last[len(last)-1] != "backup-x.sql.gz" {
		t.Errorf("the dump must be removed after a failed archive too, calls: %v", calls)
	}
}

// --- restoring from an archive ---

const resticTestSnapID = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// resticRestoreFake plays Docker for a restore from an archive: `restic snapshots`
// answers with one snapshot of the given paths; `restic restore` writes the
// staged archive (unless failRestore); the swap helper runs its script
// for real with the host's sh, /w mapped to WorkDir and /vol to volDir; psql
// fails when failDB. Every call's argv is recorded in order.
type resticRestoreFake struct {
	t            *testing.T
	volDir       string
	paths        string
	stagedImage  string
	noDump       bool
	dump         string // content of the archived dump (before gzip)
	failRestore  bool
	failDB       bool
	calls        []string
	virtualizer  []string
	psqlStdinLen int
}

func (f *resticRestoreFake) install() func() {
	restoreExec := resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		f.calls = append(f.calls, joined)
		switch {
		case slices.Contains(args, "snapshots"):
			return []byte(`[{"id":"` + resticTestSnapID + `","time":"2026-12-03T10:00:00Z","paths":` + f.paths + `}]`), nil
		case slices.Contains(args, "restore") && slices.Contains(args, core.ImageRestic):
			if f.failRestore {
				return []byte("Fatal: restore exploded"), core.ToError("exit status 1")
			}
			var stage string
			for i, a := range args {
				if a == "-v" && strings.HasSuffix(args[i+1], ":/restore") {
					stage = strings.TrimSuffix(args[i+1], ":/restore")
				}
			}
			root := filepath.Join(stage, "archive")
			mustWrite(f.t, filepath.Join(root, "instance", core.ComposeFilename), strings.Replace(resticTestCompose, "eln-4.0.2", f.stagedImage, 1))
			mustWrite(f.t, filepath.Join(root, "instance", core.OrcComposeFilename), resticTestOverride)
			mustWrite(f.t, filepath.Join(root, "instance", "archived.txt"), "from the archive")
			mustWrite(f.t, filepath.Join(root, "settings.yml"), "settings: true\n")
			mustWrite(f.t, filepath.Join(root, "data", "attachments", "archived-attachment"), "archived")
			if !f.noDump {
				mustWrite(f.t, filepath.Join(root, "db", "chemotion.sql.gz"), string(gzipBytes(f.t, f.dump)))
			}
			return []byte("restored"), nil
		case slices.Contains(args, "--entrypoint"):
			return f.runSwap(args)
		case slices.Contains(args, "psql") && stdin != nil:
			b, _ := io.ReadAll(stdin)
			f.psqlStdinLen = len(b)
			if f.failDB {
				return []byte("ERROR: boom"), core.ToError("exit status 3")
			}
		}
		return []byte("ok"), nil
	})
	restoreVirt := resticTestStubVirtualizer(func(dir string, args []string) error {
		f.virtualizer = append(f.virtualizer, strings.Join(args, " "))
		f.calls = append(f.calls, "compose "+strings.Join(args, " "))
		return nil
	})
	return func() { restoreVirt(); restoreExec() }
}

func (f *resticRestoreFake) runSwap(args []string) ([]byte, error) {
	i := slices.Index(args, "-c")
	script := strings.ReplaceAll(args[i+1], "/vol", f.volDir)
	rest := slices.Clone(args[i+2:])
	for j, a := range rest {
		if after, ok := strings.CutPrefix(a, "/w/"); ok {
			rest[j] = filepath.Join(core.WorkDir, after)
		}
	}
	out, err := exec.Command("sh", append([]string{"-c", script}, rest...)...).CombinedOutput()
	return out, err
}

func mustWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func gzipBytes(t *testing.T, s string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte(s))
	_ = w.Close()
	return b.Bytes()
}

// resticRestoreSetup gives inst1 a repository, a live instance folder with a
// marker file and a live data volume (a temp folder) with one attachment.
func resticRestoreSetup(t *testing.T) (*resticRestoreFake, string) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("needs sh to run the swap script")
	}
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	instanceDir := resticTestInstance(t)
	mustWrite(t, filepath.Join(instanceDir, "live.txt"), "live")
	volDir := t.TempDir()
	mustWrite(t, filepath.Join(volDir, "attachments", "live-attachment"), "live")
	return &resticRestoreFake{t: t, volDir: volDir, paths: `["` + core.ResticArchiveRoot + `"]`, stagedImage: "eln-4.0.2", dump: coretest.RestoreActiveTestDump}, instanceDir
}

// TestResticBackup_StoppedInstanceStaysStopped: the archive starts db for the
// dump; on a stopped instance (a scheduled archive) it was left running. It
// is stopped again as the very last step, also when the dump or restic
// fails. A db that was running stays running.
func TestResticBackup_StoppedInstanceStaysStopped(t *testing.T) {
	stopDB := "compose stop --timeout " + core.StopTimeoutSeconds + " " + core.ServiceDB
	for label, tc := range map[string]struct {
		running          string
		dumpOK, resticOK bool
	}{
		"success":        {"", true, true},
		"dump fails":     {"", false, true},
		"restic fails":   {"", true, false},
		"db was running": {"db\n", true, true},
	} {
		t.Run(label, func(t *testing.T) {
			resticTestSetup(t)
			resticTestMarkRepoInitialized(t, "inst1")
			instanceDir := resticTestInstance(t)
			var calls []string
			defer resticTestStubVirtualizer(func(dir string, args []string) error {
				cmd := strings.Join(args, " ")
				calls = append(calls, cmd)
				if strings.Contains(cmd, "chemotion backup") {
					if !tc.dumpOK {
						return coretest.ErrStubFailed
					}
					if err := os.WriteFile(filepath.Join(instanceDir, "backup", "backup-x.sql.gz"), gzipBytes(t, coretest.RestoreActiveTestDump), 0644); err != nil {
						t.Errorf("stub dump: %v", err)
					}
				}
				return nil
			})()
			defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
				switch {
				case strings.Contains(strings.Join(args, " "), "ps --status running"):
					return []byte(tc.running), nil
				case slices.Contains(args, core.ResticArchiveRoot) && !tc.resticOK:
					return []byte("restic backup exploded"), core.ToError("restic backup exploded")
				}
				return []byte("ok"), nil
			})()

			err := ResticBackup("inst1")
			if (err == nil) != (tc.dumpOK && tc.resticOK) {
				t.Fatalf("unexpected result: %v", err)
			}
			stopped := len(calls) > 0 && calls[len(calls)-1] == stopDB
			if tc.running == "" && !stopped {
				t.Errorf("db must be stopped again as the last step, calls:\n%s", strings.Join(calls, "\n"))
			}
			if tc.running != "" && slices.Contains(calls, stopDB) {
				t.Errorf("db was running before and must stay running, calls:\n%s", strings.Join(calls, "\n"))
			}
		})
	}
}

// --- dry run ---

// In dry-run mode archiving and restoring write nothing: no repository
// folder, password, password file, dump folder or staging folder.
func TestResticDryRunWritesNothing(t *testing.T) {
	resticTestSetup(t)
	instanceDir := resticTestInstance(t)
	if err := os.RemoveAll(filepath.Join(instanceDir, "shared")); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	defer resticTestStubVirtualizer(func(dir string, args []string) error { return nil })()

	if err := ResticBackup("inst1"); err != nil {
		t.Fatalf("dry-run archive: %v", err)
	}
	for _, p := range []string{
		core.WorkPath("backups"),
		filepath.Join(instanceDir, "shared"),
	} {
		if exists, _ := existsAt(p); exists {
			t.Errorf("dry-run archive wrote %s", p)
		}
	}

	resticTestMarkRepoInitialized(t, "inst1")
	if _, err := ArchiveToSnapshotSet("inst1", resticTestSnapID); err != nil {
		t.Fatalf("dry-run archive to snapshot: %v", err)
	}
	if resticIsDir(core.WorkPath(core.InstancesWord, ".inst1-123.restic-stage")) {
		t.Errorf("dry-run restore created the staging folder")
	}
}

func existsAt(p string) (bool, error) {
	_, err := os.Stat(p)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil, err
}

// --- ResticPrune ---

// resticPruneStub answers `restic snapshots --json` with the archives and
// records every other restic argv (forget, ...).
func resticPruneStub(archives string, others *[]string) func() {
	return resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, "snapshots") {
			return []byte(archives), nil
		}
		*others = append(*others, strings.Join(args, " "))
		return []byte("ok"), nil
	})
}

func daysAgo(days int) string {
	return time.Now().Add(-time.Duration(days) * 24 * time.Hour).UTC().Format(time.RFC3339)
}

// tenDaysAgo is a time of the day ten days ago: two of them lie in one
// calendar week.
func tenDaysAgo(hour int) string {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day()-10, hour, 0, 0, 0, time.Local).UTC().Format(time.RFC3339)
}

// The prune forgets the archives marked PRUNE by the snapshot rules, by id,
// in one `restic forget ... --prune`; the newest is never among them.
func TestResticPrune_Success(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	archives := `[
		{"id":"new1","time":"` + daysAgo(1) + `","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"wk01","time":"` + tenDaysAgo(14) + `","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"wk02","time":"` + tenDaysAgo(13) + `","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"wk03","time":"` + tenDaysAgo(12) + `","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"ancient","time":"` + daysAgo(900) + `","paths":["/data"],"hostname":"h","username":"u"}
	]`
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepMonthlyKey), 0)
	var others []string
	defer resticPruneStub(archives, &others)()

	if _, err := ResticPrune("inst1"); err != nil {
		t.Fatalf("ResticPrune: %v", err)
	}
	if len(others) != 1 || !strings.HasSuffix(others[0], "forget wk03 ancient --prune") && !strings.HasSuffix(others[0], "forget ancient wk03 --prune") {
		t.Fatalf("restic calls %v, want one forget of the archives past the retention", others)
	}
	if strings.Contains(others[0], "new1") || strings.Contains(others[0], "--keep-last") {
		t.Errorf("forget %q names a kept archive or still counts", others[0])
	}
}

// The prune follows the instance's retention; with nothing marked PRUNE it
// asks restic to forget nothing.
func TestResticPruneFollowsTheRetention(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	archives := `[
		{"id":"aaa1","time":"` + daysAgo(1) + `","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"bbb2","time":"` + daysAgo(3) + `","paths":["/data"],"hostname":"h","username":"u"}
	]`
	var others []string
	defer resticPruneStub(archives, &others)()
	if _, err := ResticPrune("inst1"); err != nil {
		t.Fatal(err)
	}
	if len(others) != 0 {
		t.Errorf("both archives are within 7 days, yet restic was asked: %v", others)
	}

	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepDaysKey), 2)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepWeeklyKey), 0)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepMonthlyKey), 0)
	if _, err := ResticPrune("inst1"); err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 || !strings.HasSuffix(others[0], "forget bbb2 --prune") {
		t.Errorf("restic calls %v, want the forget of bbb2 alone", others)
	}
}

// ResticSnapshots marks every archive KEEP or PRUNE for the listing.
func TestResticSnapshotsAreMarked(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, core.RetentionKeepMonthlyKey), 0)
	var others []string
	defer resticPruneStub(`[{"id":"new1","time":"`+daysAgo(1)+`","paths":[],"hostname":"h","username":"u"},{"id":"old1","time":"`+daysAgo(800)+`","paths":[],"hostname":"h","username":"u"}]`, &others)()
	list, err := ResticSnapshots("inst1")
	if err != nil || len(list) != 2 {
		t.Fatalf("%v, %v", list, err)
	}
	if !list[0].Keep || list[1].Keep || list[0].Reason == "" || list[1].Reason == "" {
		t.Errorf("marks: %+v", list)
	}
}

func TestResticPrune_FailurePropagates(t *testing.T) {
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")

	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte("prune exploded"), core.ToError("prune exploded")
	})()

	if _, err := ResticPrune("inst1"); err == nil {
		t.Fatalf("expected ResticPrune to propagate the underlying restic error")
	}
}

// The mounts and volume names are read from every compose file of the
// instance in merge order, a later file's value winning: a /backup bind
// mount or a data mount the admin moved in compose.override.yml counts, and
// so does a volume name set there. compose.override.yml may be absent.
func TestComposeLookupsReadEveryComposeFile(t *testing.T) {
	resticTestSetup(t)
	instanceDir := resticTestInstance(t)
	write := func(file, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(instanceDir, file), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(core.ComposeFilename, "services:\n  eln:\n    volumes:\n      - ./backup:/backup\n      - chemotion_data:/chemotion/data\n")
	write(core.OrcComposeFilename, "services: {}\nvolumes:\n  chemotion_data:\n    name: inst1-123_chemotion_data\n")
	_ = os.Remove(filepath.Join(instanceDir, core.AdminComposeFilename))
	if got := GetBackupMountPath(instanceDir); got != "./backup" {
		t.Errorf("without the admin's file: backup mount %q", got)
	}
	if src, isVolume, err := resticDataSource(instanceDir, "inst1-123"); err != nil || src != "inst1-123_chemotion_data" || !isVolume {
		t.Errorf("without the admin's file: data %q, %v, %v", src, isVolume, err)
	}

	write(core.AdminComposeFilename, "services:\n  eln:\n    volumes:\n      - type: bind\n        source: /srv/eln-backup\n        target: /backup\n")
	if got := GetBackupMountPath(instanceDir); got != "/srv/eln-backup" {
		t.Errorf("backup mount moved in the admin's file (long form): %q", got)
	}
	write(core.AdminComposeFilename, "services:\n  eln:\n    volumes:\n      - /srv/eln-backup:/backup\nvolumes:\n  chemotion_data:\n    name: my-data\n")
	if got := GetBackupMountPath(instanceDir); got != "/srv/eln-backup" {
		t.Errorf("backup mount moved in the admin's file: %q", got)
	}
	if src, isVolume, err := resticDataSource(instanceDir, "inst1-123"); err != nil || src != "my-data" || !isVolume {
		t.Errorf("volume renamed in the admin's file: %q, %v, %v", src, isVolume, err)
	}
	write(core.AdminComposeFilename, "services:\n  eln:\n    volumes:\n      - /srv/eln-data:/chemotion/data\n")
	if src, isVolume, err := resticDataSource(instanceDir, "inst1-123"); err != nil || src != "/srv/eln-data" || isVolume {
		t.Errorf("data mount moved in the admin's file: %q, %v, %v", src, isVolume, err)
	}
}

// An archive becomes a full snapshot set, which a restore by replacement
// then restores: the dump, the data and the folder (packed by busybox, run
// here with the host's sh and tar), the settings (the current ones, for an
// archive from before archived settings), the compose archive; the staging
// folder goes again.
func TestStagedLinksAreRefused(t *testing.T) {
	stage, outside := t.TempDir(), t.TempDir()
	if err := os.Symlink(outside, filepath.Join(stage, "instance")); err != nil {
		t.Skip(err)
	}
	mustWrite(t, filepath.Join(outside, core.ComposeFilename), "x")
	if err := refuseStagedLinks(stage, filepath.Join(stage, "instance", core.ComposeFilename)); err == nil {
		t.Error("a file behind a linked folder was taken")
	}
	mustWrite(t, filepath.Join(stage, "data", "a"), "x")
	if err := refuseStagedLinks(stage, filepath.Join(stage, "data")); err != nil {
		t.Error(err)
	}
}

func TestArchiveToSnapshotSet(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("needs tar")
	}
	f, _ := resticRestoreSetup(t)
	defer f.install()()
	origCall := core.CallVirtualizer
	t.Cleanup(func() { core.CallVirtualizer = origCall })
	core.CallVirtualizer = func(args []string) error {
		mounts := map[string]string{}
		for i, a := range args {
			if a == "-v" {
				parts := strings.Split(args[i+1], ":")
				mounts[parts[1]] = parts[0]
			}
		}
		if i := slices.Index(args, "-c"); i > 0 {
			script := strings.ReplaceAll(strings.ReplaceAll(args[i+1], "/stage", mounts["/stage"]), "/out/", mounts["/out"]+"/")
			out, err := exec.Command("sh", append([]string{"-c", script}, args[i+2:]...)...).CombinedOutput()
			if err != nil {
				t.Logf("%s", out)
			}
			return err
		}
		if slices.Contains(args, "rm") {
			return os.RemoveAll(filepath.Join(mounts["/w"], strings.TrimPrefix(args[len(args)-1], "/w/")))
		}
		return nil
	}
	stamp, err := ArchiveToSnapshotSet("inst1", resticTestSnapID[:12])
	if err != nil {
		t.Fatal(err)
	}
	list, _ := RestorableSnapshots("inst1")
	if len(list) != 1 || list[0].TimestampStr != stamp {
		t.Fatalf("restorable: %+v", list)
	}
	set := SnapshotSetOf("inst1", list[0])
	if err := VerifyPgDump(set.DB); err != nil {
		t.Error(err)
	}
	if !strings.HasSuffix(list[0].ELNVersion, "4.0.2") {
		t.Errorf("version %q", list[0].ELNVersion)
	}
	if resticIsDir(core.WorkPath(core.InstancesWord, ".inst1-123.restic-stage")) {
		t.Error("the staging folder was left")
	}
}

// A read-only repository (one a recovery found in a copied folder) is
// mounted read-only and opened without restic's lock; an instance's own is
// neither.
func TestResticRepoReadOnly(t *testing.T) {
	resticTestSetup(t)
	var calls [][]string
	defer resticTestStubExec(func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, args)
		return []byte("[]"), nil
	})()
	dir := t.TempDir()
	for _, readOnly := range []bool{true, false} {
		calls = nil
		if _, err := (ResticRepo{Label: "copied", Dir: dir, Password: "pw", ReadOnly: readOnly}).Snapshots(); err != nil {
			t.Fatal(err)
		}
		if len(calls) != 1 {
			t.Fatalf("calls %v", calls)
		}
		args := strings.Join(calls[0], " ")
		if strings.Contains(args, ":/repo:ro") != readOnly {
			t.Errorf("readOnly %v: %s", readOnly, args)
		}
		// any other command takes restic's lock but on a read-only one
		calls = nil
		if _, err := (ResticRepo{Label: "copied", Dir: dir, Password: "pw", ReadOnly: readOnly}).Run([]string{"check"}, nil); err != nil {
			t.Fatal(err)
		}
		if len(calls) != 1 || slices.Contains(calls[0], "--no-lock") != readOnly {
			t.Errorf("readOnly %v: %v", readOnly, calls)
		}
	}
}

// twentyDaysAgo is one time for an archive here and its copy there.
var twentyDaysAgo = daysAgo(20)

// archivesBothPlacesSetup is inst1 with archives here and at a remote place:
// here, the retention keeps two days; the remote place keeps 30 days.
// remote answers the listing of the remote place; the calls that are not
// listings go to others.
func archivesBothPlacesSetup(t *testing.T, remote func() ([]byte, error), others *[]string) {
	t.Helper()
	resticTestSetup(t)
	resticTestMarkRepoInitialized(t, "inst1")
	l := s3Location()
	l.Local = true
	remotePlaceSetup(t, core.BackupKindArchive, l)
	for key, v := range map[string]int{core.RetentionKeepDaysKey: 2, core.RetentionKeepWeeklyKey: 0, core.RetentionKeepMonthlyKey: 0} {
		core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", core.BackupRetentionKey, key), v)
	}
	if err := SetPlaceRetention("inst1", core.PlaceName(core.BackupKindArchive, core.BackupPlaceRemote), Retention{KeepDays: 30}); err != nil {
		t.Fatal(err)
	}
	here := `[
		{"id":"new1","time":"` + daysAgo(1) + `","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"old1","time":"` + twentyDaysAgo + `","paths":["/data"],"hostname":"h","username":"u"},
		{"id":"old2","time":"` + daysAgo(800) + `","paths":["/data"],"hostname":"h","username":"u"}
	]`
	t.Cleanup(resticTestStubExec(func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "snapshots") {
			if slices.Contains(args, l.Location) {
				return remote()
			}
			return []byte(here), nil
		}
		*others = append(*others, strings.Join(args, " "))
		return []byte("ok"), nil
	}))
}

// An archive past the retention here that has not reached the remote place
// is kept, as long as the place's retention would take it; one the place
// would never take follows the retention here.
func TestResticPruneKeepsArchivesNotYetCopied(t *testing.T) {
	var others []string
	archivesBothPlacesSetup(t, func() ([]byte, error) {
		return []byte(`[{"id":"r1","time":"` + daysAgo(1) + `","paths":["/data"],"hostname":"h","username":"u"}]`), nil
	}, &others)
	unsent, err := ResticPrune("inst1")
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 || !strings.HasSuffix(others[0], "forget old2 --prune") {
		t.Errorf("restic calls %v, want the forget of old2 alone", others)
	}
	if len(unsent) != 1 || unsent[0] != "old1" {
		t.Errorf("kept as not yet copied: %v", unsent)
	}
}

// When the remote place can't be read, every archive its retention would
// take stays here.
func TestResticPruneKeepsArchivesWhenThePlaceCantBeRead(t *testing.T) {
	var others []string
	archivesBothPlacesSetup(t, func() ([]byte, error) {
		return []byte("Fatal: unable to open repository"), errors.New("exit status 1")
	}, &others)
	unsent, err := ResticPrune("inst1")
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 || !strings.HasSuffix(others[0], "forget old2 --prune") || len(unsent) != 1 {
		t.Errorf("restic calls %v, unsent %v; want old1 kept, old2 forgotten", others, unsent)
	}
}

// Every archive copied there follows the retention here.
func TestResticPruneForgetsCopiedArchives(t *testing.T) {
	var others []string
	archivesBothPlacesSetup(t, func() ([]byte, error) {
		return []byte(`[{"id":"r1","time":"` + twentyDaysAgo + `","paths":["/data"],"hostname":"h","username":"u"}]`), nil
	}, &others)
	unsent, err := ResticPrune("inst1")
	if err != nil {
		t.Fatal(err)
	}
	if len(others) != 1 || !strings.Contains(others[0], "old1") || !strings.Contains(others[0], "old2") || len(unsent) != 0 {
		t.Errorf("restic calls %v, unsent %v; want both old ones forgotten", others, unsent)
	}
}

// Listing the archives takes no lock, here or at a remote place: it only
// reads, and works while another host prunes a shared repository.
func TestResticSnapshotsTakeNoLock(t *testing.T) {
	resticTestSetup(t)
	var calls [][]string
	t.Cleanup(resticTestStubExec(func(_ string, _ io.Reader, _ string, a ...string) ([]byte, error) {
		calls = append(calls, a)
		return []byte("[]"), nil
	}))
	for _, repo := range []ResticRepo{{Label: "here", Dir: t.TempDir(), Password: "p"}, {Label: "read-only", Dir: t.TempDir(), Password: "p", ReadOnly: true}} {
		calls = nil
		if _, err := repo.Snapshots(); err != nil {
			t.Fatal(err)
		}
		if len(calls) != 1 {
			t.Fatalf("%s: %v", repo.Label, calls)
		}
		n := 0
		for _, a := range calls[0] {
			if a == "--no-lock" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s: --no-lock given %d times: %v", repo.Label, n, calls[0])
		}
	}
}

// An archive and its copy at another place have their own IDs and one Key.
func TestListedArchivesCarryTheKeyOfTheirCopies(t *testing.T) {
	list, err := parseResticSnapshots(`[{"id":"aaaa","time":"2026-12-01T10:00:00.5Z","hostname":"h"},` +
		`{"id":"bbbb","time":"2026-12-01T11:00:00.5+01:00","hostname":"h"},{"id":"cccc","time":"2026-12-01T10:00:00.5Z","hostname":"other"}]`)
	if err != nil || len(list) != 3 {
		t.Fatalf("parse: %v %v", list, err)
	}
	if list[0].Key == "" || list[0].Key != list[1].Key || list[0].Key == list[2].Key {
		t.Errorf("keys: %q %q %q", list[0].Key, list[1].Key, list[2].Key)
	}
}

// An archive cut short leaves neither its database dump, which is not
// encrypted, nor the folder with the keys; an earlier dump is not its own.
func TestRemoveArchiveLeftovers(t *testing.T) {
	resticTestSetup(t)
	dir := filepath.Join(resticTestInstance(t), "backup")
	write := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("data"), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	earlier := write("backup-2026-01-01T00-00.sql.gz")
	before := resticListDumps(dir)
	dump := write("backup-2026-12-03T10-00.sql.gz")
	scratch := filepath.Join(core.InstanceBackupDir("inst1-123"), core.ArchiveComposeScratchPrefix+"1")
	if err := os.MkdirAll(scratch, 0700); err != nil {
		t.Fatal(err)
	}
	removeArchiveLeftovers("inst1-123", dir, before)
	if !core.ExistingFile(earlier) || core.ExistingFile(dump) || core.ExistingDir(scratch) {
		t.Errorf("earlier dump there %v, own dump there %v, keys there %v", core.ExistingFile(earlier), core.ExistingFile(dump), core.ExistingDir(scratch))
	}
}
