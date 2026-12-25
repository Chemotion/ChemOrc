package backup

import (
	"errors"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestBackupSchedule(t *testing.T) {
	instName := "testschedule"
	coretest.SpectraConfigTestFixture(t, instName, "testschedule-123", "")

	// Mock crontab state
	var mockCrontab string

	origRead := core.ReadCrontab
	origWrite := core.WriteCrontab
	defer func() {
		core.ReadCrontab = origRead
		core.WriteCrontab = origWrite
	}()

	core.ReadCrontab = func() (string, error) {
		return mockCrontab, nil
	}

	core.WriteCrontab = func(content string) error {
		mockCrontab = content
		return nil
	}

	// 1. Initial schedule query should be empty / disabled
	sched, err := GetBackupSchedule(instName)
	if err != nil {
		t.Fatalf("GetBackupSchedule failed: %v", err)
	}
	if sched.SnapshotEnabled || sched.Prunes.SnapshotLocal.Enabled {
		t.Errorf("expected schedule to be disabled initially")
	}

	// 2. Set schedule
	newSched := BackupSchedule{
		SnapshotEnabled: true,
		SnapshotCron:    "0 2 * * *",
		Prunes:          PruneSchedule{SnapshotLocal: JobTime{Enabled: true, Cron: "0 4 * * *"}},
	}

	err = SetBackupSchedule(instName, newSched)
	if err != nil {
		t.Fatalf("SetBackupSchedule failed: %v", err)
	}

	// Check mockCrontab has the marked blocks
	if !strings.Contains(mockCrontab, "# BEGIN CHEMORC SNAPSHOT FOR testschedule-123") {
		t.Errorf("expected snapshot start tag in crontab")
	}
	if !strings.Contains(mockCrontab, "# END CHEMORC SNAPSHOT FOR testschedule-123") {
		t.Errorf("expected snapshot end tag in crontab")
	}
	if !strings.Contains(mockCrontab, "# BEGIN CHEMORC PRUNE FOR testschedule-123") {
		t.Errorf("expected prune start tag in crontab")
	}

	// 3. Query again
	sched, err = GetBackupSchedule(instName)
	if err != nil {
		t.Fatalf("GetBackupSchedule failed: %v", err)
	}
	if !sched.SnapshotEnabled || sched.SnapshotCron != "0 2 * * *" {
		t.Errorf("expected snapshot to be enabled with 0 2 * * *, got enabled=%t cron=%q", sched.SnapshotEnabled, sched.SnapshotCron)
	}
	if !sched.Prunes.SnapshotLocal.Enabled || sched.Prunes.SnapshotLocal.Cron != "0 4 * * *" {
		t.Errorf("expected prune to be enabled with 0 4 * * *, got enabled=%t cron=%q", sched.Prunes.SnapshotLocal.Enabled, sched.Prunes.SnapshotLocal.Cron)
	}

	// 4. Disable schedules
	disabledSched := BackupSchedule{
		SnapshotEnabled: false,
	}
	err = SetBackupSchedule(instName, disabledSched)
	if err != nil {
		t.Fatalf("SetBackupSchedule (disable) failed: %v", err)
	}

	// Verify that the chemOrc blocks are completely gone
	if strings.Contains(mockCrontab, "CHEMORC") {
		t.Errorf("expected crontab to have no chemOrc entries, got:\n%s", mockCrontab)
	}

	// Test validation of invalid cron
	invalidSched := BackupSchedule{
		SnapshotEnabled: true,
		SnapshotCron:    "invalid cron",
	}
	err = SetBackupSchedule(instName, invalidSched)
	if err == nil {
		t.Errorf("expected error when setting invalid cron expression")
	}

	// 5. Set Restic Archive schedule
	resticSched := BackupSchedule{
		ArchiveEnabled: true,
		ArchiveCron:    "0 3 * * *",
		Prunes:         PruneSchedule{SnapshotLocal: JobTime{Enabled: true, Cron: "0 4 * * *"}},
	}
	err = SetBackupSchedule(instName, resticSched)
	if err != nil {
		t.Fatalf("SetBackupSchedule with restic failed: %v", err)
	}

	if !strings.Contains(mockCrontab, "# BEGIN CHEMORC ARCHIVE FOR testschedule-123") {
		t.Errorf("expected archive start tag in crontab")
	}

	sched, err = GetBackupSchedule(instName)
	if err != nil {
		t.Fatalf("GetBackupSchedule failed: %v", err)
	}
	if !sched.ArchiveEnabled || sched.ArchiveCron != "0 3 * * *" {
		t.Errorf("expected archive to be enabled with 0 3 * * *, got enabled=%t cron=%q", sched.ArchiveEnabled, sched.ArchiveCron)
	}
}

// TestBackupScheduleQuotesGeneratedCommand is a golden check that the
// generated crontab line single-quotes the instance name (and the
// executable/working-directory paths) before interpolating it into a string
// cron always runs via `/bin/sh -c` - defense in depth alongside
// TextValidate's shell-metacharacter denylist, in case a name was set before
// that denylist was tightened.
func TestBackupScheduleQuotesGeneratedCommand(t *testing.T) {
	instName := "quotetest"
	coretest.SpectraConfigTestFixture(t, instName, "quotetest-123", "")

	var mockCrontab string
	origRead := core.ReadCrontab
	origWrite := core.WriteCrontab
	defer func() {
		core.ReadCrontab = origRead
		core.WriteCrontab = origWrite
	}()
	core.ReadCrontab = func() (string, error) { return mockCrontab, nil }
	core.WriteCrontab = func(content string) error { mockCrontab = content; return nil }

	sched := BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *"}
	if err := SetBackupSchedule(instName, sched); err != nil {
		t.Fatalf("SetBackupSchedule failed: %v", err)
	}

	if !strings.Contains(mockCrontab, "'quotetest'") {
		t.Errorf("expected the instance name to be single-quoted in the generated crontab line, got:\n%s", mockCrontab)
	}
}

// TestWriteCrontabRespectsDryRun proves --dry-run never reaches the real
// `crontab -` exec.Command call - it calls the actual (unmocked) writeCrontab
// var under DryRun()=true; if the dry-run gate weren't checked first, this
// would instead try to exec a real "crontab" binary (which may not even
// exist in this test environment) and fail or hang on stdin.
func TestWriteCrontabRespectsDryRun(t *testing.T) {
	origConf := core.Conf
	defer func() { core.Conf = origConf }()
	core.Conf = core.NewSafeViper()
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)

	if err := core.WriteCrontab("# BEGIN CHEMORC TEST\n"); err != nil {
		t.Fatalf("writeCrontab under dry-run should not error, got: %v", err)
	}
}

// cron turns an unescaped "%" into a newline and feeds the rest of the line
// to the command's stdin, so a "%" in the work dir or instance name truncated
// the job. Every "%" in the command part must be escaped.
func TestCronCommandEscapesPercent(t *testing.T) {
	got := core.CronCommand("/opt/chem%Orc/chemOrc", []string{"manage", "snapshot", "-q", "-i", "lab%1"})
	want := `CHEMORC_INVOKED_BY=cron '/opt/chem\%Orc/chemOrc' 'manage' 'snapshot' '-q' '-i' 'lab\%1'`
	if got != want {
		t.Errorf("cronCommand = %s\n                want %s", got, want)
	}
	if strings.Contains(strings.ReplaceAll(got, `\%`, ""), "%") {
		t.Errorf("unescaped %% left in %s", got)
	}
}

// A retired instance gets no schedule, but one it still has can be taken off,
// also in part: the prune of a remote place that is gone.
func TestARetiredInstanceGetsNoSchedule(t *testing.T) {
	crontab := pruneScheduleSetup(t)
	remotePlaceSetup(t, core.BackupKindSnapshot, s3Location())
	sched := BackupSchedule{SnapshotEnabled: true, SnapshotCron: "0 2 * * *",
		Prunes: PruneSchedule{SnapshotRemote: JobTime{Enabled: true, Cron: "15 4 * * *"}}}
	if err := SetBackupSchedule("inst1", sched); err != nil {
		t.Fatal(err)
	}
	core.SetRetired("inst1", &core.Retired{Since: "2026-12-07", ReplacedBy: "main"})
	before := *crontab
	if err := SetBackupSchedule("inst1", sched); !errors.Is(err, ErrRetiredSchedule) || !strings.Contains(err.Error(), "main") {
		t.Errorf("a schedule for a retired instance: %v", err)
	}
	if *crontab != before {
		t.Error("the refused schedule changed the crontab")
	}
	dropRemotePrune("inst1", core.BackupKindSnapshot)
	if now, err := GetBackupSchedule("inst1"); err != nil || now.Prunes.SnapshotRemote.Enabled || !now.SnapshotEnabled {
		t.Errorf("after the remote place is gone: %+v, %v", now, err)
	}
	if err := SetBackupSchedule("inst1", BackupSchedule{}); err != nil {
		t.Errorf("taking the schedule off: %v", err)
	}
	if now, _ := GetBackupSchedule("inst1"); now.Any() {
		t.Errorf("still scheduled: %+v", now)
	}
}
