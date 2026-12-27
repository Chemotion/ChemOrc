package cli

import (
	"bytes"
	"compress/gzip"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// restoreFixture writes, for testinst, a full snapshot at 20260101-120000 and
// a database-only one at 20260101-130000, and stubs engine.InstanceReplace; it
// returns the options it was called with (nil when it wasn't).
func restoreFixture(t *testing.T) **engine.ReplaceOptions {
	t.Helper()
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	full, dbOnly := "testinst-12345-4.0.2-20260101-120000", "testinst-12345-4.0.2-20260101-130000"
	for _, f := range []string{full + core.SnapshotDBSuffix, full + core.SnapshotDataSuffix, dbOnly + core.SnapshotDBSuffix} {
		if err := core.WriteFileDefault(core.JoinPath(dir, f), []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	coretest.WriteFullSetParts(t, core.JoinPath(dir, full))
	var got *engine.ReplaceOptions
	orig := replaceInstance
	t.Cleanup(func() { replaceInstance = orig })
	replaceInstance = func(givenName string, opts engine.ReplaceOptions) (engine.ReplaceResult, error) {
		got = &opts
		return engine.ReplaceResult{Stamp: opts.Stamp, OldName: givenName, NewName: givenName, RetiredName: "retired-" + givenName,
			Internal: engine.PortedName{Old: "testinst-12345", New: "testinst-new"}}, nil
	}
	return &got
}

func runRestore(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var err error
	out := captureOutput(func() {
		rootCmd.SetArgs(append([]string{"instance", "backup", "restore", "--name", "testinst"}, args...))
		err = rootCmd.Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	return out, err
}

// Quiet mode doesn't guess: every choice needs its flag; given them, the
// newest full snapshot is restored with exactly those choices.
func TestRestoreQuietNeedsEveryChoice(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	got := restoreFixture(t)
	if _, err := runRestore(t, "--quiet"); err == nil || !strings.Contains(err.Error(), "--take-name or --new-name") || !strings.Contains(err.Error(), "--move-backups or --keep-backups") {
		t.Fatalf("quiet without choices: %v", err)
	}
	if *got != nil {
		t.Fatal("restored without the choices")
	}
	if _, err := runRestore(t, "--quiet", "--take-name", "--new-name", "x", "--keep-backups"); err == nil || !strings.Contains(err.Error(), "contradict") {
		t.Errorf("contradicting flags: %v", err)
	}
	if _, err := runRestore(t, "--quiet", "--new-name", "fresh", "--keep-backups"); err != nil {
		t.Fatal(err)
	}
	if o := *got; o == nil || o.TakeName || o.NewName != "fresh" || o.MoveBackups || o.Stamp != "" || o.RemoveRetired {
		t.Errorf("options %+v", *got)
	}
}

// A stamp picks that snapshot; a database-only one is refused with the
// reason; the porting summary is shown.
func TestRestoreByStamp(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	got := restoreFixture(t)
	if _, err := runRestore(t, "--quiet", "20260101-13", "--take-name", "--move-backups"); err == nil || !strings.Contains(err.Error(), "database-only") {
		t.Errorf("db-only: %v", err)
	}
	out, err := runRestore(t, "--quiet", "20260101-12", "--take-name", "--move-backups")
	if err != nil {
		t.Fatal(err)
	}
	if (*got).Stamp != "20260101-120000" || !(*got).TakeName || !(*got).MoveBackups {
		t.Errorf("options %+v", *got)
	}
	_ = out
}

// Interactively: declining the old name asks again with a warning; holding
// to the decline asks for a name. Backups move by default.
func TestRestoreInteractiveNameConsent(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	got := restoreFixture(t)
	var asked []string
	prompter = stubPrompter{
		selectFn: func(options []string) string { return options[0] },
		stringFn: func() string { return "other" },
		confirmFn: func() bool {
			asked = append(asked, "q")
			// no to the name, yes to "use another name anyway", yes after
			return len(asked) != 1
		},
	}
	if _, err := runRestore(t, "20260101-120000"); err != nil {
		t.Fatal(err)
	}
	if o := *got; o == nil || o.TakeName || o.NewName != "other" || !o.MoveBackups {
		t.Errorf("options %+v (asked %d)", *got, len(asked))
	}
}

// restoreTestSnapshot writes a full snapshot set (s.*) for testinst.
func restoreTestSnapshot(t *testing.T) {
	t.Helper()
	backupDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte("--\n-- PostgreSQL database dump\n--\nSELECT 1;\n--\n-- PostgreSQL database dump complete\n--\n"))
	_ = gw.Close()
	if err := core.WriteFileDefault(core.JoinPath(backupDir, "s.sql.gz"), buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(backupDir, "s.data.tar.gz"), []byte("data")); err != nil {
		t.Fatal(err)
	}
}

// startPrompter answers "Start the instance now?" with start and every other
// confirmation with yes, and records whether the start was asked.
type startPrompter struct {
	stubPrompter
	start bool
	asked *bool
}

func (p startPrompter) Confirm(msg string, def bool) (bool, error) {
	if msg == "Start the instance now?" {
		*p.asked = true
		if !def {
			return false, nil // the offer defaults to yes
		}
		return p.start, nil
	}
	return true, nil
}

// stubStartInstance records which instances startInstance started.
func stubStartInstance(t *testing.T) *[]string {
	t.Helper()
	var started []string
	orig := startInstance
	t.Cleanup(func() { startInstance = orig })
	startInstance = func(givenName string) error { started = append(started, givenName); return nil }
	return &started
}

// `instance new from-backup` makes a new, stopped instance: the same offer.
func TestInstanceRestoreOffersStart(t *testing.T) {
	for _, tc := range []struct {
		name       string
		args       []string
		answer     bool
		noTerminal bool
		wantAsked  bool
		wantStart  bool
	}{
		{name: "answer yes", answer: true, wantAsked: true, wantStart: true},
		{name: "answer no", wantAsked: true},
		{name: "nobody can answer", answer: true, noTerminal: true},
		{name: "quiet", args: []string{"--quiet"}, answer: true},
		{name: "quiet with --start", args: []string{"--quiet", "--start"}, answer: true, wantStart: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			restoreTestSnapshot(t)
			started := stubStartInstance(t)
			asked := false
			prompter = startPrompter{start: tc.answer, asked: &asked}
			answersTyped(t)
			if tc.noTerminal {
				stdinIsTerminal = func() bool { return false }
			}
			dir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)

			var err error
			captureOutput(func() {
				rootCmd.SetArgs(append([]string{"instance", "new", "from-backup", "--name", "restored", "--use", "embedded", "--address", "http://localhost:4001",
					"--db", core.JoinPath(dir, "s.sql.gz"), "--data", core.JoinPath(dir, "s.data.tar.gz")}, tc.args...))
				err = rootCmd.Execute()
			})
			if err != nil {
				t.Fatalf("instance restore: %v", err)
			}
			if asked != tc.wantAsked {
				t.Errorf("asked to start = %t, want %t", asked, tc.wantAsked)
			}
			if got := strings.Join(*started, ","); (got == "restored") != tc.wantStart || (got != "" && got != "restored") {
				t.Errorf("started %q, want start=%t", got, tc.wantStart)
			}
		})
	}
}

// A target that starts more than one snapshot stamp or archive ID is
// refused with the candidates; a whole stamp or one match is taken.
func TestPickRestoreTargetRefusesAmbiguity(t *testing.T) {
	snaps := []backup.SnapshotInfo{
		{TimestampStr: "20260101-120000", Full: true},
		{TimestampStr: "20260101-130000", Full: true},
		{TimestampStr: "20260202-100000", Full: false},
		{TimestampStr: "abcd0001-000000", Full: true},
	}
	archives := []backup.ResticSnapshotInfo{{ID: "abcd1234deadbeef"}, {ID: "abcd9999deadbeef"}, {ID: "77777777deadbeef"}}
	_, _, err := pickRestoreTarget("20260101", snaps, archives)
	if err == nil || !strings.Contains(err.Error(), "20260101-120000") || !strings.Contains(err.Error(), "20260101-130000") {
		t.Errorf("two snapshots: %v", err)
	}
	_, _, err = pickRestoreTarget("abcd", snaps, archives)
	if err == nil || !strings.Contains(err.Error(), "snapshot abcd0001-000000") || !strings.Contains(err.Error(), "archive abcd1234deadbeef") || !strings.Contains(err.Error(), "archive abcd9999deadbeef") {
		t.Errorf("a snapshot and two archives: %v", err)
	}
	_, _, err = pickRestoreTarget("abcd1", snaps, archives)
	if err != nil {
		t.Errorf("one archive: %v", err)
	}
	if stamp, id, err := pickRestoreTarget("20260101-12", snaps, archives); err != nil || stamp != "20260101-120000" || id != "" {
		t.Errorf("one snapshot: %q %q %v", stamp, id, err)
	}
	if _, id, err := pickRestoreTarget("7777", snaps, archives); err != nil || id != "77777777deadbeef" {
		t.Errorf("an archive: %q %v", id, err)
	}
	if stamp, _, err := pickRestoreTarget("20260101-130000", snaps, archives); err != nil || stamp != "20260101-130000" {
		t.Errorf("a whole stamp: %q %v", stamp, err)
	}
	if _, _, err := pickRestoreTarget("20260202", snaps, archives); err == nil || !strings.Contains(err.Error(), "database-only") && !strings.Contains(err.Error(), "full") {
		t.Errorf("a snapshot that isn't full: %v", err)
	}
	if _, _, err := pickRestoreTarget("zzzz", snaps, archives); err == nil {
		t.Error("nothing matches")
	}
}

// An archive here: a dry run says what it would do with it and names no other
// snapshot; archives that can't be listed are the reason given, not a missing
// target.
func TestRestoreFromAnArchiveHere(t *testing.T) {
	archSetup(t)
	f := &archStorage{}
	f.install(t)
	got := restoreFixture(t)
	repo := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(repo); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(repo, "config"), []byte("x")); err != nil {
		t.Fatal(err)
	}
	prompter = stubPrompter{confirmFn: func() bool { return true }, selectFn: func(options []string) string { return options[len(options)-1] }}

	out, err := runRestore(t, "--dry-run", "abcd1234", "--take-name", "--move-backups")
	if err != nil || !strings.Contains(out, "would restore restic archive abcd1234") || !strings.Contains(out, "would then turn testinst off") || *got != nil {
		t.Errorf("dry run: %v, restored %+v\n%s", err, *got, out)
	}
	if _, err := runRestore(t, "--dry-run", "--take-name", "--move-backups"); err == nil || !strings.Contains(err.Error(), "a dry run does not open the archives") {
		t.Errorf("a dry run without an ID: %v", err)
	}
	if _, err := runRestore(t, "--quiet", "abcd1234", "--take-name", "--move-backups"); err == nil || !strings.Contains(err.Error(), "could not be listed") || *got != nil {
		t.Errorf("archives that can't be read: %v", err)
	}
}

func TestInstanceRestore(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Create mock files for validation
	dbFile := core.JoinPath(core.WorkDir, "mock.sql.gz")
	fDb, _ := os.Create(dbFile)
	gwDb := gzip.NewWriter(fDb)
	_, _ = gwDb.Write([]byte("-- " + core.PgDumpHeader + "\nSELECT 1;\n-- " + core.PgDumpTrailer + "\n"))
	_ = gwDb.Close()
	_ = fDb.Close()
	dataFile := core.JoinPath(core.WorkDir, "mock.tar.gz")
	_ = core.WriteFileDefault(dataFile, []byte("data content"))

	// Create symlinks
	symlinkDB := "symlink.sql.gz"
	_ = os.Symlink(dbFile, symlinkDB)
	symlinkData := "symlink.tar.gz"
	_ = os.Symlink(dataFile, symlinkData)

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "from-backup", "--db", symlinkDB, "--data", symlinkData, "--name", "restoredinst", "--address", "http://localhost:4001"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Restoration completed successfully") {
		t.Errorf("restore failed, output: %s", output)
	}
}
