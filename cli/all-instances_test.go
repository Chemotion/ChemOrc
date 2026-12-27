package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// --all-instances runs the job for every instance whatever the others'
// outcome, and fails, naming each failure, when one failed.
func TestForEachInstance_GoesOnAndSummarises(t *testing.T) {
	orig := backupTargets
	t.Cleanup(func() { backupTargets = orig })
	backupTargets = func() []string { return []string{"a", "b", "c"} }
	var ran []string
	err := forEachInstance("snapshot", func(givenName string) error {
		ran = append(ran, givenName)
		if givenName == "b" {
			return errors.New("disk full")
		}
		return nil
	})
	if strings.Join(ran, ",") != "a,b,c" {
		t.Errorf("ran %v", ran)
	}
	if err == nil || !strings.Contains(err.Error(), "1 of 3") || !strings.Contains(err.Error(), "b (disk full)") {
		t.Errorf("summary error: %v", err)
	}
	if err := forEachInstance("snapshot", func(string) error { return nil }); err != nil {
		t.Errorf("all done: %v", err)
	}
}

// The "all instances" schedule is one set of crontab blocks of this
// installation, running the jobs with --all-instances.
func TestAllInstancesSchedule(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	teardown := testSetup(t)
	defer teardown()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()
	rootCmd.SetArgs([]string{"--quiet", "instance", "backup", "schedule", "--" + core.AllInstancesFlag, "--snapshot", "daily", "--prune-snapshot-local", "weekly", "--prune-archive-remote", "weekly"})
	err := rootCmd.Execute()
	resetCommandFlagsRecursively(rootCmd)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(crontab, "'snapshot' '-q' '--"+core.AllInstancesFlag+"'") || !strings.Contains(crontab, "'--"+core.AllInstancesFlag+"' '--type' 'snapshot' '--force'") {
		t.Errorf("crontab:\n%s", crontab)
	}
	// the remote places are pruned for every instance that has one
	if !strings.Contains(crontab, "# BEGIN CHEMORC PRUNE-ARCHIVE-REMOTE FOR") || !strings.Contains(crontab, "'--"+core.AllInstancesFlag+"' '--type' 'archive' '--remote' '--force'") {
		t.Errorf("no prune of the remote places of the archives:\n%s", crontab)
	}
	if strings.Contains(crontab, "'-i'") {
		t.Errorf("the schedule of one instance was written:\n%s", crontab)
	}
	sched, err := backup.GetAllInstancesSchedule()
	if err != nil || !sched.SnapshotEnabled || !sched.Prunes.SnapshotLocal.Enabled || !sched.Prunes.ArchiveRemote.Enabled || sched.Prunes.ArchiveLocal.Enabled || sched.ArchiveEnabled {
		t.Errorf("read back: %+v, %v", sched, err)
	}
}

// A prune of the remote places of every instance passes over those without
// one.
func TestPruneTheRemotePlacesOfAllInstances(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	teardown := testSetup(t)
	defer teardown()
	if err := runSchedule(t, "--quiet", "instance", "backup", "prune", "--"+core.AllInstancesFlag, "--"+core.RemoteFlag, "--type", "snapshot", "--force"); err != nil {
		t.Errorf("no instance has a remote place: %v", err)
	}
}

// Retired instances get no backups.
func TestBackupTargetsLeaveRetiredOut(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	all := core.AllInstances()
	if len(all) == 0 {
		t.Skip("no instances in the fixture")
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, all[0], "retired"), map[string]any{"since": "2026-12-07", "replaced_by": "x"})
	for _, n := range backupTargets() {
		if n == all[0] {
			t.Errorf("the retired %s is a backup target", n)
		}
	}
}

// The schedule command sets the retention of one instance with the
// --keep-* flags, leaving the crontab alone, and refuses them for all
// instances: the retention is per instance.
func TestScheduleSetsTheRetention(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()

	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--keep-monthly", "24"); err != nil {
		t.Fatal(err)
	}
	got := backup.RetentionOf("testinst")
	want := backup.DefaultRetention()
	want.KeepMonthly = 24
	if got != want {
		t.Errorf("retention %+v, want %+v", got, want)
	}
	if strings.Contains(crontab, "'backup'") {
		t.Errorf("setting the retention scheduled a backup job: %q", crontab)
	}
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--default-retention"); err != nil {
		t.Fatal(err)
	}
	if got := backup.RetentionOf("testinst"); got != backup.DefaultRetention() {
		t.Errorf("after --default-retention: %+v", got)
	}
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--keep-weekly", "9"); err == nil {
		t.Error("--keep-weekly 9 accepted")
	}
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--keep-archives", "5"); err == nil {
		t.Error("--keep-archives is gone: archives follow the other numbers")
	}
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--keep-days", "x"); err == nil {
		t.Error("--keep-days x accepted")
	}
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--"+core.AllInstancesFlag, "--keep-days", "3"); err == nil || !strings.Contains(err.Error(), "per instance") {
		t.Errorf("--keep-days with --%s: %v", core.AllInstancesFlag, err)
	}
}

// runSchedule runs the CLI and resets its flags for the next run.
func runSchedule(t *testing.T, args ...string) error {
	t.Helper()
	defer resetCommandFlagsRecursively(rootCmd)
	return runCLI(t, args...)
}

// `instance check backups` reads a backup through (it is under check, so
// the backup menu stays within 7 items); an instance with nothing to verify
// says so, and the snapshot command takes --verify.
func TestBackupVerifyCommand(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	if cmd := findCommand(t, "instance check backups"); cmd == nil || !cmd.Runnable() {
		t.Fatal("instance check backups is missing")
	}
	if cmd := findCommand(t, "instance backup snapshot"); cmd == nil || cmd.Flags().Lookup("verify") == nil {
		t.Error("instance backup snapshot lacks --verify")
	}
	if !runsBelowMinimum(findCommand(t, "instance check backups")) {
		t.Error("verifying a backup must stay possible on an instance below the ELN minimum")
	}
	err := runSchedule(t, "-q", "instance", "check", "backups")
	if err == nil || !strings.Contains(err.Error(), "no archive to verify") {
		t.Errorf("nothing to verify: %v", err)
	}
}

// A backup found damaged is reported once: the reason shows in one line
// of the output, and the command fails.
func TestBackupVerifyDamageIsReportedOnce(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	bypass := backup.BypassBackupVerificationInTests
	backup.BypassBackupVerificationInTests = false
	t.Cleanup(func() { backup.BypassBackupVerificationInTests = bypass })
	dir := core.InstanceBackupDir("testinst-12345")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	// a database dump that is no gzip file, the only part of its set
	if err := os.WriteFile(filepath.Join(dir, "testinst-12345-4.0.2-20261201-000000.sql.gz"), []byte("not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "backups", "-i", "testinst"})
		err = Execute()
	})
	if err == nil {
		t.Fatalf("a damaged backup passed:\n%s", out)
	}
	if n := strings.Count(out, "invalid gzip format"); n != 1 {
		t.Errorf("the damage is in %d places of the output, want 1:\n%s", n, out)
	}
}

// A schedule or a prune of every instance at once is not offered: the flag
// is not shown, a prune and a new schedule are refused, and a schedule that
// is still there is read and turned off, job by job.
func TestAllInstancesUpkeepIsNotOffered(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	for _, path := range []string{"instance backup prune", "instance backup schedule"} {
		if f := findCommand(t, path).Flags().Lookup(core.AllInstancesFlag); f == nil || !f.Hidden {
			t.Errorf("%s shows --%s", path, core.AllInstancesFlag)
		}
	}
	for _, path := range []string{"instance backup snapshot", "instance backup archive"} {
		if findCommand(t, path).Flags().Lookup(core.AllInstancesFlag).Hidden {
			t.Errorf("%s hides --%s", path, core.AllInstancesFlag)
		}
	}
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()
	all := "--" + core.AllInstancesFlag
	refused := func(args ...string) {
		t.Helper()
		before := strings.Count(crontab, "'"+all+"'") // the first run adds the daily self-check
		if err := runSchedule(t, append([]string{"-q", "instance", "backup"}, args...)...); !errors.Is(err, backup.ErrAllInstancesUpkeep) || strings.Count(crontab, "'"+all+"'") != before {
			t.Errorf("%v: %v, crontab %q", args, err, crontab)
		}
	}
	refused("prune", all, "--type", "snapshot", "--force")
	refused("schedule", all, "--snapshot", "daily")

	core.AllInstancesUpkeep = true
	err := runSchedule(t, "-q", "instance", "backup", "schedule", all, "--snapshot", "daily", "--archive", "weekly", "--prune-snapshot-local", "daily")
	core.AllInstancesUpkeep = false
	if err != nil {
		t.Fatal(err)
	}
	refused("schedule", all, "--snapshot", "weekly")
	refused("schedule", all, "--prune-archive-local", "weekly")
	origPrompter := prompter
	offered := &offeredOptions{orderedPrompter: orderedPrompter{t: t, answers: []string{"archive:", "disabled", "done"}}}
	prompter = offered
	err = runSchedule(t, "instance", "backup", "schedule", all)
	prompter = origPrompter
	if err != nil || !slices.Equal(offered.lists[1], []string{"disabled"}) {
		t.Errorf("the menu: %v, offered %v", err, offered.lists)
	}
	for _, job := range []string{"--snapshot", "--prune-snapshot-local", "--archive"} {
		if err := runSchedule(t, "-q", "instance", "backup", "schedule", all, job, "disabled"); err != nil {
			t.Errorf("%s disabled: %v", job, err)
		}
	}
	if strings.Contains(crontab, all) {
		t.Errorf("still scheduled:\n%s", crontab)
	}
}

// offeredOptions notes the options of each choice.
type offeredOptions struct {
	orderedPrompter
	lists [][]string
}

func (p *offeredOptions) Select(msg string, options []string) (string, error) {
	p.lists = append(p.lists, options)
	return p.orderedPrompter.Select(msg, options)
}
