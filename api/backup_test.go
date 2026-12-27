package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

func TestBackupsAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	backupDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backupDir: %v", err)
	}

	now := time.Now()
	formatStamp := func(t time.Time) string {
		return t.Format(core.FileStampLayout)
	}

	// Create a backup from 2 days ago (keep)
	stamp2d := formatStamp(now.AddDate(0, 0, -2))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp2d+".sql.gz"), []byte("db 2d"))

	// Create 3 backups from 10 days ago (keep 2, prune 1)
	t10_0 := time.Date(now.Year(), now.Month(), now.Day()-10, 12, 0, 0, 0, time.Local) // at noon: the three lie in one calendar week
	t10_1 := t10_0.Add(-1 * time.Hour)
	t10_2 := t10_0.Add(-2 * time.Hour)
	stamp10_0 := formatStamp(t10_0)
	stamp10_1 := formatStamp(t10_1)
	stamp10_2 := formatStamp(t10_2)
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_0+".sql.gz"), []byte("db 10-0"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_1+".sql.gz"), []byte("db 10-1"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"), []byte("db 10-2"))

	server := NewServer()

	// 1. GET /api/instances/testinst/backups
	req := httptest.NewRequest("GET", "/api/instances/testinst/backups", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var snapshots []backup.SnapshotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshots); err != nil {
		t.Fatalf("failed to unmarshal snapshots: %v", err)
	}
	if len(snapshots) != 4 {
		t.Errorf("Expected 4 snapshots, got %d", len(snapshots))
	}

	keepCount := 0
	pruneCount := 0
	for _, b := range snapshots {
		if b.Keep {
			keepCount++
		} else {
			pruneCount++
		}
	}
	if keepCount != 3 || pruneCount != 1 {
		t.Errorf("Expected 3 keep and 1 prune, got keep=%d prune=%d", keepCount, pruneCount)
	}

	// 2. POST /api/instances/testinst/backups/prune
	req = httptest.NewRequest("POST", "/api/instances/testinst/backups/prune", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var pruneRes map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &pruneRes); err != nil {
		t.Fatalf("failed to unmarshal prune result: %v", err)
	}
	if pruneRes["deletedCount"] != float64(1) {
		t.Errorf("Expected deletedCount 1, got %v", pruneRes["deletedCount"])
	}

	// Verify file is gone
	exists, _ := core.PathExists(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"))
	if exists {
		t.Errorf("Expected testinst-12345-%s.sql.gz to be deleted", stamp10_2)
	}

	// 3. GET /api/instances/testinst/backups/schedule (mocked crontab)
	var mockCrontab string
	restoreMocks := core.SetCrontabMocksForTest(
		func() (string, error) { return mockCrontab, nil },
		func(c string) error { mockCrontab = c; return nil },
	)
	defer restoreMocks()

	req = httptest.NewRequest("GET", "/api/instances/testinst/backups/schedule", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var sched backup.BackupSchedule
	if err := json.Unmarshal(rec.Body.Bytes(), &sched); err != nil {
		t.Fatalf("failed to unmarshal schedule: %v", err)
	}

	if runtime.GOOS != "windows" {
		if !sched.Supported {
			t.Errorf("Expected supported to be true on non-Windows")
		}
		if sched.SnapshotEnabled || sched.Prunes.SnapshotLocal.Enabled {
			t.Errorf("Expected schedule to be disabled initially")
		}

		// 4. POST /api/instances/testinst/backups/schedule
		payload := `{"supported":true,"snapshotEnabled":true,"snapshotCron":"0 2 * * *","prunes":{"snapshot-local":{"enabled":true,"cron":"0 4 * * *"}}}`
		req = httptest.NewRequest("POST", "/api/instances/testinst/backups/schedule", strings.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
		}

		// Fetch again to verify
		req = httptest.NewRequest("GET", "/api/instances/testinst/backups/schedule", nil)
		rec = httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if err := json.Unmarshal(rec.Body.Bytes(), &sched); err != nil {
			t.Fatalf("failed to unmarshal schedule: %v", err)
		}
		if !sched.SnapshotEnabled || sched.SnapshotCron != "0 2 * * *" {
			t.Errorf("Expected snapshot enabled with '0 2 * * *', got enabled=%t cron=%q", sched.SnapshotEnabled, sched.SnapshotCron)
		}
		if !sched.Prunes.SnapshotLocal.Enabled || sched.Prunes.SnapshotLocal.Cron != "0 4 * * *" {
			t.Errorf("Expected prune enabled with '0 4 * * *', got enabled=%t cron=%q", sched.Prunes.SnapshotLocal.Enabled, sched.Prunes.SnapshotLocal.Cron)
		}
		// the tables of the prunes come with it
		var tables struct {
			PruneJobs     map[string]string `json:"pruneJobs"`
			PruneDefaults map[string]string `json:"pruneDefaults"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &tables); err != nil || tables.PruneJobs["archive-remote"] != core.ScheduleJobPruneArchiveRemote || tables.PruneDefaults["archive-local"] != "weekly" {
			t.Errorf("the prune tables: %+v, %v", tables, err)
		}
	}
}

// archiveTestDump is a gzipped plain-format pg_dump that passes the dump
// verification of an archive (header and completion trailer).
func archiveTestDump() []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = w.Write([]byte("--\n-- PostgreSQL database dump\n--\nSELECT 1;\n--\n-- PostgreSQL database dump complete\n--\n"))
	_ = w.Close()
	return b.Bytes()
}

func TestAPIRestic(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// 1. Mock Restic execution via ExecCommandDir, falling back to the base
	// apiTestSetup stub (installed above) for anything restic-unrelated.
	origResticExecCommandDir := core.ExecCommandDir
	defer func() { core.ExecCommandDir = origResticExecCommandDir }()

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "snapshots") {
			return []byte(`[{"id":"12345678","time":"2026-06-22T10:34:08Z","paths":["/archive"],"hostname":"test-host","username":"test-user"}]`), nil
		}
		if strings.Contains(argsStr, "backup") || strings.Contains(argsStr, "restore") || strings.Contains(argsStr, "forget") || strings.Contains(argsStr, "init") {
			return []byte("success"), nil
		}
		return origResticExecCommandDir(dir, stdin, name, args...)
	}

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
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

	// Test GET /api/instances/testinst/backups?type=archive
	req := httptest.NewRequest("GET", "/api/instances/testinst/backups?type=archive", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var snapshots []backup.ResticSnapshotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshots); err != nil {
		t.Fatalf("failed to parse restic snapshots: %v", err)
	}
	if len(snapshots) != 1 || snapshots[0].ID != "12345678" {
		t.Errorf("Expected one snapshot with ID 12345678, got %v", snapshots)
	}
	// the key joins an archive with its copy elsewhere
	if len(snapshots) == 1 && !strings.Contains(rec.Body.String(), `"key":"`+snapshots[0].Hostname+"@") {
		t.Errorf("the archive is listed without its key: %s", rec.Body.String())
	}

	// Test POST /api/instances/testinst/backup with type=archive: an eln with
	// a data volume, and an executor that writes the database dump
	if err := core.MkdirAllDefault(core.JoinPath(instDir, "backup")); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    volumes:\n      - chemotion_data:/chemotion/data/\n")); err != nil {
		t.Fatal(err)
	}
	origArchiveCallVirtualizerDir := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "chemotion backup") {
			_ = core.WriteFileDefault(core.JoinPath(instDir, "backup", "backup-2026-12-03T10-00.sql.gz"), archiveTestDump())
		}
		return origArchiveCallVirtualizerDir(dir, args)
	}
	bodyBytes, _ := json.Marshal(map[string]string{
		"portion": "full",
		"type":    "archive",
	})
	req = httptest.NewRequest("POST", "/api/instances/testinst/backup", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// Test POST /api/instances/testinst/restore/archive
	restoreBytes, _ := json.Marshal(map[string]any{
		"takeName":  true,
		"archiveId": "12345678",
	})
	// Mock postgres check
	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = origCallVirtualizerDir }()
	core.CallVirtualizerDir = func(dir string, args []string) error {
		return nil
	}
	// The handler reaches backup.ArchiveToSnapshotSet and returns its refusal (this
	// archive holds no compose file) as a 500 with the reason.
	req = httptest.NewRequest("POST", "/api/instances/testinst/replace", bytes.NewReader(restoreBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "no compose.yml") {
		t.Errorf("Expected 500 with the archive restore's refusal, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// Test POST /api/instances/testinst/backups/prune?type=archive
	req = httptest.NewRequest("POST", "/api/instances/testinst/backups/prune?type=archive", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}
