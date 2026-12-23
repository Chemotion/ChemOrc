package backup

import (
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func TestSnapshotManager(t *testing.T) {
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	origWorkDir := core.WorkDir
	origConf := core.Conf
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	defer func() {
		core.WorkDir = origWorkDir
		core.Conf = origConf
	}()

	instName := "testbackups"
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), "testbackups-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "accessAddress"), "http://localhost:4000")

	backupDir := core.WorkPath(core.InstancesWord, "testbackups-123", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}

	now := time.Now()

	// Helper to format time as stamp
	formatStamp := func(t time.Time) string {
		return t.Format(core.FileStampLayout)
	}

	// 1. Create a backup from 2 days ago (should keep)
	stamp2d := formatStamp(now.AddDate(0, 0, -2))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-"+stamp2d+".sql.gz"), []byte("db 2d"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-"+stamp2d+".data.tar.gz"), []byte("data 2d"))

	// 2. Create 3 backups from 10 days ago (one calendar week). Keep 2 and delete 1.
	t10_0 := time.Date(now.Year(), now.Month(), now.Day()-10, 12, 0, 0, 0, time.Local) // at noon: the three lie in one calendar week
	t10_1 := t10_0.Add(-1 * time.Hour)
	t10_2 := t10_0.Add(-2 * time.Hour)

	stamp10_0 := formatStamp(t10_0)
	stamp10_1 := formatStamp(t10_1)
	stamp10_2 := formatStamp(t10_2)

	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-"+stamp10_0+".sql.gz"), []byte("db 10-0"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-"+stamp10_1+".sql.gz"), []byte("db 10-1"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-"+stamp10_2+".sql.gz"), []byte("db 10-2"))

	// 3. Create 2 backups from 45 days ago (one calendar month). Keep 1 and delete 1.
	t45_0 := time.Date(now.Year(), now.Month(), now.Day()-45, 12, 0, 0, 0, time.Local)
	t45_1 := t45_0.Add(-1 * time.Hour)

	stamp45_0 := formatStamp(t45_0)
	stamp45_1 := formatStamp(t45_1)

	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-"+stamp45_0+".sql.gz"), []byte("db 45-0"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-"+stamp45_1+".sql.gz"), []byte("db 45-1"))

	// 4. An older one of that day (pruned too) whose version tag
	// contains "-": it must still be recognised as a snapshot, with that
	// version, and not be skipped (a skipped file is never pruned either).
	t45_2 := t45_0.Add(-2 * time.Hour)
	stamp45_2 := formatStamp(t45_2)
	dbFilename45_2 := "testbackups-123-4.0.2-rc1-" + stamp45_2 + ".sql.gz"
	_ = core.WriteFileDefault(core.JoinPath(backupDir, dbFilename45_2), []byte("db 45-2"))

	// 5. Create a backup with version from 1 day ago (should keep, and should parse version)
	stamp1d := formatStamp(now.AddDate(0, 0, -1))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-3.1.2-"+stamp1d+".sql.gz"), []byte("db 1d versioned"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testbackups-123-3.1.2-"+stamp1d+".data.tar.gz"), []byte("data 1d versioned"))

	// Call GetSnapshotsInfo
	snapshots, err := GetSnapshotsInfo(instName)
	if err != nil {
		t.Fatalf("GetSnapshotsInfo failed: %v", err)
	}

	// We have 8 backup groups total
	if len(snapshots) != 8 {
		t.Errorf("Expected 8 backup groups, got %d", len(snapshots))
	}

	// Verify Keep rules
	keepMap := make(map[string]bool)
	versionMap := make(map[string]string)
	for _, b := range snapshots {
		keepMap[b.TimestampStr] = b.Keep
		versionMap[b.TimestampStr] = b.ELNVersion
	}

	if !keepMap[stamp1d] {
		t.Errorf("Expected backup from 1 day ago to be kept")
	}
	if versionMap[stamp1d] != "3.1.2" {
		t.Errorf("Expected backup from 1 day ago to have ELN version '3.1.2', got %q", versionMap[stamp1d])
	}
	if !keepMap[stamp2d] {
		t.Errorf("Expected backup from 2 days ago to be kept")
	}
	if !keepMap[stamp10_0] || !keepMap[stamp10_1] {
		t.Errorf("Expected newest two backups from 10 days ago to be kept")
	}
	if keepMap[stamp10_2] {
		t.Errorf("Expected oldest backup from 10 days ago to be pruned")
	}
	if !keepMap[stamp45_0] {
		t.Errorf("Expected newest backup from 45 days ago to be kept")
	}
	if keepMap[stamp45_1] {
		t.Errorf("Expected oldest backup from 45 days ago to be pruned")
	}
	if keepMap[stamp45_2] {
		t.Errorf("Expected older backup from 45 days ago to be pruned")
	}
	if versionMap[stamp45_2] != "4.0.2-rc1" {
		t.Errorf("Expected older backup from 45 days ago to have ELN version '4.0.2-rc1', got %q", versionMap[stamp45_2])
	}

	// Run PruneSnapshots
	deleted, _, err := PruneSnapshots(instName)
	if err != nil {
		t.Fatalf("PruneSnapshots failed: %v", err)
	}
	// We expect 3 files to be deleted: the sql.gz of stamp10_2, stamp45_1 and stamp45_2
	if deleted != 3 {
		t.Errorf("Expected 3 files to be deleted, got %d", deleted)
	}

	// Verify files exist
	exists := func(name string) bool {
		ex, _ := core.PathExists(core.JoinPath(backupDir, name))
		return ex
	}

	if !exists("testbackups-123-" + stamp2d + ".sql.gz") {
		t.Errorf("testbackups-123-%s.sql.gz should exist", stamp2d)
	}
	if !exists("testbackups-123-"+stamp10_0+".sql.gz") || !exists("testbackups-123-"+stamp10_1+".sql.gz") {
		t.Errorf("newer backups from 10 days ago should exist")
	}
	if exists("testbackups-123-" + stamp10_2 + ".sql.gz") {
		t.Errorf("testbackups-123-%s.sql.gz should be deleted", stamp10_2)
	}
	if !exists("testbackups-123-" + stamp45_0 + ".sql.gz") {
		t.Errorf("newer backup from 45 days ago should exist")
	}
	if exists("testbackups-123-" + stamp45_1 + ".sql.gz") {
		t.Errorf("testbackups-123-%s.sql.gz should be deleted", stamp45_1)
	}
	if exists(dbFilename45_2) {
		t.Errorf("older backup from 45 days ago should be deleted")
	}
}

func TestRestorableSnapshots(t *testing.T) {
	coretest.CoreTestFixture(t)

	instName := "setinst"
	internal := "setinst-123"
	core.Conf.Set(core.JoinKey(core.InstancesWord, instName, "name"), internal)

	// No backups directory at all yet: an empty list, not an error.
	if list, err := RestorableSnapshots(instName); err != nil || len(list) != 0 {
		t.Errorf("expected no snapshots and no error, got %v, %v", list, err)
	}

	backupDir := core.WorkPath(core.InstancesWord, internal, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}
	older := time.Now().Add(-2 * time.Hour).Format(core.FileStampLayout)
	newer := time.Now().Add(-time.Hour).Format(core.FileStampLayout)
	// the newer set is database-only: not restorable
	_ = core.WriteFileDefault(core.JoinPath(backupDir, internal+"-4.0.2-"+newer+".sql.gz"), []byte("db"))
	for _, suffix := range []string{".sql.gz", ".data.tar.gz", ".folder.tar.gz", ".settings.yml", ".secrets.env", ".installation.yml"} {
		_ = core.WriteFileDefault(core.JoinPath(backupDir, internal+"-4.0.2-"+older+suffix), []byte("x"))
	}

	list, err := RestorableSnapshots(instName)
	if err != nil {
		t.Fatalf("RestorableSnapshots failed: %v", err)
	}
	if len(list) != 1 || list[0].TimestampStr != older {
		t.Fatalf("expected only the complete set %s, got %+v", older, list)
	}
	set := SnapshotSetOf(instName, list[0])
	for path, suffix := range map[string]string{set.DB: ".sql.gz", set.Data: ".data.tar.gz", set.Folder: ".folder.tar.gz", set.Settings: ".settings.yml", set.Secrets: ".secrets.env", set.Installation: ".installation.yml"} {
		if path != core.JoinPath(backupDir, internal+"-4.0.2-"+older+suffix) {
			t.Errorf("set path %q, want the %s file of %s", path, suffix, older)
		}
	}
}

// A "+" in the version ("4.0.2+build1") and a "-" together ("4.0.2-rc1+b2")
// must round-trip: the file name built from the version parses back to it.
func TestSnapshotVersionWithPlusRoundTrips(t *testing.T) {
	for _, version := range []string{"4.0.2+build1", "4.0.2-rc1+b2"} {
		name := "inst-123"
		stamp := "20261206-101500"
		file := name + "-" + version + "-" + stamp + ".sql.gz"
		m := SnapshotFileRegexp(name).FindStringSubmatch(file)
		if m == nil {
			t.Fatalf("%s is not recognised as a snapshot file", file)
		}
		if m[1] != version || m[2] != stamp {
			t.Errorf("%s parsed as version %q stamp %q, want %q %q", file, m[1], m[2], version, stamp)
		}
	}
}

// A set of the first pre-releases (two-digit year in its stamp) is still
// listed, with its date.
func TestSnapshotsInReadsATwoDigitYearStamp(t *testing.T) {
	coretest.CoreTestFixture(t)
	dir := core.WorkPath("sets")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	_ = core.WriteFileDefault(core.JoinPath(dir, "old-123-4.0.2-261215-103000.sql.gz"), []byte("db"))
	list, err := SnapshotsIn(dir, "old-123")
	if err != nil || len(list) != 1 {
		t.Fatalf("%v, %v", list, err)
	}
	if list[0].Time.Year() != 2026 || list[0].Time.Month() != 12 || list[0].TimestampStr != "261215-103000" {
		t.Errorf("set = %+v", list[0])
	}
}
