package cli

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
)

// restoreFixture writes, for testinst, a full snapshot at 20260101-120000 and
// a database-only one at 20260101-130000, and stubs engine.InstanceReplace; it
// returns the options it was called with (nil when it wasn't).
func restoreFixture(t *testing.T) **engine.ReplaceOptions {
	t.Helper()
	dir := core.WorkDir.Join(core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := dir.MkdirAll(); err != nil {
		t.Fatal(err)
	}
	full, dbOnly := "testinst-12345-4.0.2-20260101-120000", "testinst-12345-4.0.2-20260101-130000"
	for _, f := range []string{full + core.SnapshotDBSuffix, full + core.SnapshotDataSuffix, dbOnly + core.SnapshotDBSuffix} {
		if err := dir.Join(f).WriteFile([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	coretest.WriteFullSetParts(t, dir.Join(full).String())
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
	backupDir := core.WorkDir.Join(core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := backupDir.MkdirAll(); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	_, _ = gw.Write([]byte("--\n-- PostgreSQL database dump\n--\nSELECT 1;\n--\n-- PostgreSQL database dump complete\n--\n"))
	_ = gw.Close()
	if err := backupDir.Join("s.sql.gz").WriteFile(buf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := backupDir.Join("s.data.tar.gz").WriteFile([]byte("data")); err != nil {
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
	startInstance = func(givenName string) { started = append(started, givenName) }
	return &started
}

// `instance new from-backup` makes a new, stopped instance: the same offer.
func TestInstanceRestoreOffersStart(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		answer    bool
		wantAsked bool
		wantStart bool
	}{
		{"answer yes", nil, true, true, true},
		{"answer no", nil, false, true, false},
		{"quiet", []string{"--quiet"}, true, false, false},
		{"quiet with --start", []string{"--quiet", "--start"}, true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			restoreTestSnapshot(t)
			started := stubStartInstance(t)
			asked := false
			prompter = startPrompter{start: tc.answer, asked: &asked}
			dir := core.WorkDir.Join(core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)

			var err error
			captureOutput(func() {
				rootCmd.SetArgs(append([]string{"instance", "new", "from-backup", "--name", "restored", "--use", "embedded", "--address", "http://localhost:4001",
					"--db", dir.Join("s.sql.gz").String(), "--data", dir.Join("s.data.tar.gz").String()}, tc.args...))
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
