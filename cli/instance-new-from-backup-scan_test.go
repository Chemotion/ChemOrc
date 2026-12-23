package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// scanStubs replaces the recovery's engine with fakes: the scan finds main
// (with a set and a schedule), bench (an archive) and old (retired); bench
// fails to rebuild. It returns the options each rebuilt instance got.
func scanStubs(t *testing.T) map[string]engine.RecoverOptions {
	t.Helper()
	origScan, origPrepare, origRecover := scanForRecovery, prepareRecovery, recoverInstance
	t.Cleanup(func() { scanForRecovery, prepareRecovery, recoverInstance = origScan, origPrepare, origRecover })
	sources := []engine.RecoverySource{
		{GivenName: "bench", Internal: "bench-0f0f0f0f", LooseDB: "/x/backup.sql.gz", ArchiveDir: "/x/archive"},
		{GivenName: "main", Internal: "main-1a2b3c4d", SetsDir: "/x/backup", Sets: []backup.SnapshotInfo{{TimestampStr: "20261201-020000", Full: true}},
			Schedule: backup.BackupSchedule{Supported: true, SnapshotEnabled: true, SnapshotCron: "0 2 * * *"}},
		{GivenName: "old", Internal: "old-11111111", LooseDB: "/x/old.sql.gz", Retired: true},
	}
	scanForRecovery = func(string) ([]engine.RecoverySource, error) { return sources, nil }
	prepareRecovery = func(s engine.RecoverySource, stamp string) (engine.PreparedRecovery, error) {
		return engine.PreparedRecovery{Source: s, From: "snapshot " + stamp}, nil
	}
	got := map[string]engine.RecoverOptions{}
	recoverInstance = func(p engine.PreparedRecovery, opts engine.RecoverOptions) (engine.RecoverResult, error) {
		got[p.Source.GivenName] = opts
		if p.Source.GivenName == "bench" {
			return engine.RecoverResult{}, errors.New("the image could not be pulled")
		}
		return engine.RecoverResult{GivenName: p.Source.GivenName, From: p.From, Address: "http://localhost:4000", Started: true, BackupsCopied: opts.CopyBackups}, nil
	}
	return got
}

func TestRecoverFromScan(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	scan := t.TempDir()
	run := func(quiet bool, args ...string) (string, error) {
		t.Helper()
		resetCommandFlagsRecursively(rootCmd)
		core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), quiet)
		var err error
		out := captureOutput(func() {
			rootCmd.SetArgs(append([]string{"instance", "new", "from-backup", "--scan", scan}, args...))
			err = Execute()
		})
		return out, err
	}

	t.Run("quiet mode needs the names and the answers", func(t *testing.T) {
		got := scanStubs(t)
		if _, err := run(true); err == nil || !strings.Contains(err.Error(), "--instances bench,main,old") {
			t.Errorf("without --instances: %v", err)
		}
		if _, err := run(true, "--instances", "main"); err == nil || !strings.Contains(err.Error(), "--recreate-schedules or --skip-schedules") || !strings.Contains(err.Error(), "--copy-backups or --leave-backups") {
			t.Errorf("without the answers: %v", err)
		}
		if _, err := run(true, "--instances", "nope", "--skip-schedules", "--leave-backups"); err == nil || !strings.Contains(err.Error(), `"nope"`) {
			t.Errorf("an unknown name: %v", err)
		}
		if len(got) != 0 {
			t.Errorf("rebuilt without consent: %v", got)
		}
	})

	t.Run("quiet: a failure doesn't stop the rest, and fails the run", func(t *testing.T) {
		got := scanStubs(t)
		prompter = stubPrompter{confirmFn: func() bool { t.Error("prompted"); return true }, multiFn: func([]string, []bool) []int { t.Error("prompted"); return nil }}
		out, err := run(true, "--instances", "bench,main", "--recreate-schedules", "--copy-backups")
		if err == nil || !strings.Contains(err.Error(), "1 of 2") {
			t.Errorf("err = %v", err)
		}
		if !got["main"].RecreateSchedule || !got["main"].CopyBackups || len(got) != 2 {
			t.Errorf("options: %+v", got)
		}
		// the logger's quiet is fixed at start from os.Args (a test run
		// prints anyway); what matters: nothing was asked
		_ = out
	})

	t.Run("interactive: retired ones not preselected, answers default yes, one summary", func(t *testing.T) {
		got := scanStubs(t)
		var offered []string
		prompter = stubPrompter{confirmFn: func() bool { return true }, multiFn: func(options []string, selected []bool) []int {
			offered = options
			var picked []int
			for i, on := range selected {
				if on {
					picked = append(picked, i)
				}
			}
			return picked
		}}
		out, err := run(false)
		if err == nil {
			t.Error("bench failed: the run must fail")
		}
		if len(offered) != 3 || len(got) != 2 || got["old"] != (engine.RecoverOptions{}) || !got["main"].CopyBackups || !got["main"].RecreateSchedule {
			t.Errorf("offered %v, rebuilt %+v", offered, got)
		}
		for _, want := range []string{"Found the backups of 3 instance(s)", "Recovery summary:", "main: rebuilt from snapshot", "its backups copied in", "bench: FAILED: the image could not be pulled"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in:\n%s", want, out)
			}
		}
	})

	t.Run("refuses the flags of a single restore", func(t *testing.T) {
		scanStubs(t)
		if _, err := run(false, "--db", "/x/a.sql.gz"); err == nil || !strings.Contains(err.Error(), "takes none of") {
			t.Errorf("--db with --scan: %v", err)
		}
		resetCommandFlagsRecursively(rootCmd)
		var err error
		captureOutput(func() {
			rootCmd.SetArgs([]string{"instance", "new", "from-backup", "--instances", "main"})
			err = Execute()
		})
		if err == nil || !strings.Contains(err.Error(), "goes with --scan") {
			t.Errorf("--instances without --scan: %v", err)
		}
	})
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
}

// The archive of a newer instance of the name is offered before the
// snapshots of the older one, and picking it chooses no snapshot.
func TestChooseRecoveryStampsOffersTheNewerArchiveFirst(t *testing.T) {
	defer testSetup(t)()
	t.Cleanup(backup.ResetKeyringForTest)
	sources, err := engine.ScanForRecovery(coretest.ReplacedInstanceFolder(t))
	if err != nil || len(sources) != 1 {
		t.Fatalf("%v, %+v", err, sources)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	for pick, want := range map[int]string{0: "", 1: "20261202-120000", 2: "20261201-120000"} {
		prompter = stubPrompter{selectFn: func(options []string) string {
			if len(options) != 3 || options[0] != newestArchiveChoice || strings.Contains(strings.Join(options, " "), "(newest)") {
				t.Fatalf("offered %v", options)
			}
			return options[pick]
		}}
		stamps, err := chooseRecoveryStamps(sources)
		if err != nil || stamps["main"] != want {
			t.Errorf("choice %d: %v, %v", pick, stamps, err)
		}
	}
}
