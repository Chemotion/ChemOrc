package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestInstanceSnapshot(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "snapshot", "--db-only"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Snapshot successful") {
		t.Errorf("snapshot failed, output: %s", output)
	}
}

func TestCLIManageRestic(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origShellStub := cliTestShellStub
	defer func() { cliTestShellStub = origShellStub }()

	cliTestShellStub = func(command string) ([]byte, error) {
		if strings.Contains(command, "snapshots") {
			return []byte(`[{"id":"12345678","time":"2026-06-22T10:34:08Z","paths":["/archive"],"hostname":"test-host","username":"test-user"}]`), nil
		}
		if strings.Contains(command, "backup") || strings.Contains(command, "restore") || strings.Contains(command, "forget") || strings.Contains(command, "init") {
			return []byte("success"), nil
		}
		return origShellStub(command)
	}

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := os.MkdirAll(instDir, 0755); err != nil {
		t.Fatalf("failed to create mock instance directory: %v", err)
	}
	// an existing restic repository (listing never creates one) and its password
	repoDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(repoDir); err != nil {
		t.Fatalf("failed to create repo dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(repoDir, "config"), []byte("{}")); err != nil {
		t.Fatalf("failed to write repo config marker: %v", err)
	}
	coretest.SetArchivePassword(t, "testinst-12345", "test-password")

	// Mock DB check and clean DB schema execution
	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = origCallVirtualizerDir }()
	core.CallVirtualizerDir = func(dir string, args []string) error {
		return nil
	}
	// pg_isready is already handled by the base testSetup ExecCommandDir
	// stub, so no additional seam override is needed here.

	// Test instance backup restore <target> where target is a restic snapshot ID: the
	// target is recognised as an archive and reaches backup.ArchiveToSnapshotSet,
	// whose refusal (this archive holds no compose file) comes back as the
	// command's error.

	var errRestore error
	outRestore := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "restore", "12345678", "--take-name", "--move-backups"})
		errRestore = rootCmd.Execute()
	})
	if errRestore == nil || !strings.Contains(errRestore.Error(), "could not restore archive 12345678") || !strings.Contains(errRestore.Error(), "no compose.yml") {
		t.Errorf("expected the archive restore's refusal, got %v, output: %s", errRestore, outRestore)
	}

	// Test instance backup prune --type archive
	outBackups := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "prune", "--type", "archive", "--force"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outBackups, "Existing restic archives") || !strings.Contains(outBackups, "All existing restic archives are within the retention limit") {
		t.Errorf("backups CLI failed, output: %s", outBackups)
	}
}

func TestInstanceFullSnapshot(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// the default: a full snapshot
	outBackup := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "snapshot"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outBackup, "Snapshot successful") {
		t.Errorf("full snapshot failed, output: %s", outBackup)
	}
}

func TestCLIManageBackups(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
	}

	backupDir := instDir

	now := time.Now()
	formatStamp := func(t time.Time) string {
		return t.Format(core.FileStampLayout)
	}

	// 1. Create a backup from 2 days ago (keep)
	stamp2d := formatStamp(now.AddDate(0, 0, -2))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp2d+".sql.gz"), []byte("db 2d"))

	// 2. Create 3 backups from 10 days ago (keep 2, prune 1)
	t10_0 := time.Date(now.Year(), now.Month(), now.Day()-10, 12, 0, 0, 0, time.Local) // at noon: the three lie in one calendar week
	t10_1 := t10_0.Add(-1 * time.Hour)
	t10_2 := t10_0.Add(-2 * time.Hour)
	stamp10_0 := formatStamp(t10_0)
	stamp10_1 := formatStamp(t10_1)
	stamp10_2 := formatStamp(t10_2)
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_0+".sql.gz"), []byte("db 10-0"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_1+".sql.gz"), []byte("db 10-1"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"), []byte("db 10-2"))

	// Quiet prune without --force must fail with a reason and delete
	// nothing, not report "Cleanup aborted." and exit 0.
	var errQuiet error
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "instance", "backup", "prune", "--name", "testinst", "--type", "snapshot"})
		errQuiet = rootCmd.Execute()
	})
	if errQuiet == nil || !strings.Contains(errQuiet.Error(), "--force") {
		t.Errorf("quiet prune without --force must fail and name --force, got %v", errQuiet)
	}
	if exists, _ := core.PathExists(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz")); !exists {
		t.Fatalf("quiet prune without --force deleted a snapshot")
	}

	// List and Prune backups using CLI with --force flag
	outPrune := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "prune", "--name", "testinst", "--type", "snapshot", "--force"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outPrune, stamp2d+": KEEP") || !strings.Contains(outPrune, stamp10_2+": PRUNE") {
		t.Errorf("list backups output failed, output: %s", outPrune)
	}
	if !strings.Contains(outPrune, "Cleanup successful! Deleted 1 old snapshot files.") {
		t.Errorf("prune cleanup message failed, output: %s", outPrune)
	}

	// Verify file was deleted
	exists, _ := core.PathExists(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"))
	if exists {
		t.Errorf("Expected file testinst-12345-%s.sql.gz to be deleted", stamp10_2)
	}
}
