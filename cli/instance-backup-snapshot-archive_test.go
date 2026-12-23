package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// TestManageArchiveCLI closes a zero-coverage gap: `manage archive` had no
// CLI-layer test at all before this. backup.ResticBackup runs against the
// mocked CallVirtualizerDir/ExecCommandDir seams (testSetup), so this
// exercises the real command wiring without touching Docker/restic.
func TestManageArchiveCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// an instance whose eln mounts a data volume, and an executor that writes
	// the database dump the archive picks up
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(core.JoinPath(instDir, "backup")); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    volumes:\n      - chemotion_data:/chemotion/data/\n")); err != nil {
		t.Fatal(err)
	}
	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = origCallVirtualizerDir }()
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "chemotion backup") {
			_ = core.WriteFileDefault(core.JoinPath(instDir, "backup", "backup-2026-12-03T10-00.sql.gz"), archiveTestDump())
		}
		return origCallVirtualizerDir(dir, args)
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "archive"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("manage archive failed: %v", err)
		}
	})
	if !strings.Contains(output, "Incremental restic archive created successfully") {
		t.Errorf("expected success message, got: %s", output)
	}
}

// TestManageLogDumpCLI closes a zero-coverage gap: `manage log dump` had no
// CLI-layer test at all before this.
func TestManageLogDumpCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "log-dump"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("manage log dump failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully dumped logs to") {
		t.Errorf("expected success message, got: %s", output)
	}

	// Invalid current instance must produce a clear error, not a panic or a
	// silent no-op.
	origInstance := core.CurrentInstance
	core.CurrentInstance = "no-such-instance"
	defer func() { core.CurrentInstance = origInstance }()
	rootCmd.SetArgs([]string{"instance", "check", "log-dump"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error dumping logs for a nonexistent instance")
	}
}

// TestManageLogInvalidService covers the "no service called X" validation
// error at cli/instance-check-logs.go.
func TestManageLogInvalidService(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"instance", "check", "logs", "--service", "not-a-real-service"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for an unknown --service value")
	} else if !strings.Contains(err.Error(), "no service called") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestBackupsScheduleCLI closes a zero-coverage gap: `instance backup prune
// schedule` had no CLI-layer test at all before this. Covers a valid
// periodicity (applies and persists) and an invalid one (applyPeriod's
// validation error, cli/instance-backup.go).
func TestBackupsScheduleCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "schedule", "--archive", "daily"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance backup prune schedule --archive daily failed: %v", err)
		}
	})
	if !strings.Contains(output, "Backup schedule updated") {
		t.Errorf("expected schedule-updated message, got: %s", output)
	}
	if !strings.Contains(output, "archive: daily (0 3 * * *)") {
		t.Errorf("expected the archive job to show as daily, got: %s", output)
	}

	rootCmd.SetArgs([]string{"instance", "backup", "schedule", "--snapshot", "bogus-period"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for an invalid periodicity value")
	} else if !strings.Contains(err.Error(), "invalid periodicity") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestManageBackupsArchiveTypeNoSnapshots covers `instance backup prune --type
// archive` when there are no restic archives yet (the snapshot-prune and
// archive-with-existing-snapshots paths are covered elsewhere).
func TestManageBackupsArchiveTypeNoSnapshots(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "prune", "--type", "archive", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance backup prune --type archive failed: %v", err)
		}
	})
	if !strings.Contains(output, "No restic archives found") {
		t.Errorf("expected a no-archives message, got: %s", output)
	}
}

// TestManageBackupsInvalidType is the regression guard for
// `--type <anything unrecognized>`: it must error, not silently fall through
// to the snapshot-prune path (only "archive" is special-cased).
// cli/instance-backup.go validates --type explicitly.
func TestManageBackupsInvalidType(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"instance", "backup", "prune", "--type", "bogus", "--name", "testinst"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for an unrecognized --type value")
	} else if !strings.Contains(err.Error(), "invalid --type") {
		t.Errorf("unexpected error: %v", err)
	}
}
