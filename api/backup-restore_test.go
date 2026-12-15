package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/chigopher/pathlib"
)

// apiValidBackupFiles writes a dump and a data archive that pass
// InstanceRestore's checks (it verifies them before creating anything).
func apiValidBackupFiles(t *testing.T) (db, data string) {
	t.Helper()
	dir := t.TempDir()
	var dump bytes.Buffer
	gw := gzip.NewWriter(&dump)
	_, _ = gw.Write([]byte("-- " + core.PgDumpHeader + "\nSELECT 1;\n-- " + core.PgDumpTrailer + "\n"))
	_ = gw.Close()
	var archive bytes.Buffer
	ga := gzip.NewWriter(&archive)
	tw := tar.NewWriter(ga)
	_ = tw.WriteHeader(&tar.Header{Name: "x.txt", Mode: 0600, Size: 2})
	_, _ = tw.Write([]byte("x\n"))
	_ = tw.Close()
	_ = ga.Close()
	db, data = filepath.Join(dir, "db.sql.gz"), filepath.Join(dir, "data.tar.gz")
	if err := os.WriteFile(db, dump.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(data, archive.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return db, data
}

// TestHandleRestoreInstanceDefaultsUse is the regression test for
// handleRestoreInstance setting details["use"]: without it every dashboard
// "Restore Instance from Backup" request fails immediately (InstanceCreate
// falls through to DownloadFile("", ...) when "use" is empty). This spies on core.DownloadFile - the seam
// InstanceCreate calls once neither "embedded" nor an existing local file
// matches - to prove the handler defaults "use" to the built-in compose file
// (core.ComposeEmbedded, the CLI's own --use default, no download) when the
// request body omits it, rather than passing an empty string through
// unchanged. Without the embedded payload (as in this test) the built-in
// file can't be loaded, and that error is what the request ends with.
func TestHandleRestoreInstanceDefaultsUse(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	origDownloadFile := core.DownloadFile
	defer func() { core.DownloadFile = origDownloadFile }()

	var capturedURL string
	downloaded := false
	core.DownloadFile = func(fileURL string, downloadLocation string) (pathlib.Path, error) {
		capturedURL, downloaded = fileURL, true
		// Fail deliberately after capturing the URL - this test only cares
		// what handleRestoreInstance resolved "use" to, not whether the rest
		// of InstanceCreate/InstanceRestore's DB/data restore chain succeeds
		// (that's covered separately by engine's own InstanceRestore tests).
		return pathlib.Path{}, fmt.Errorf("stop here: deliberate test failure")
	}

	dbFile, dataFile := apiValidBackupFiles(t)
	server := NewServer()

	body, _ := json.Marshal(map[string]string{
		"givenName":     "restored-from-api",
		"accessAddress": "http://localhost:4020",
		"dbFile":        dbFile,
		"dataFile":      dataFile,
		// "use" deliberately omitted - this is exactly the field the real
		// bug left unset.
	})
	req := httptest.NewRequest("POST", "/api/instances/testinst/restore", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected the deliberate DownloadFile failure to surface as 500, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if downloaded {
		t.Fatalf("core.DownloadFile was called with %q - handleRestoreInstance did not default the missing \"use\" field to the built-in compose file (an empty one was the exact bug: every dashboard restore-from-backup request failed this way)", capturedURL)
	}
	if !strings.Contains(rec.Body.String(), "embedded compose template") {
		t.Errorf("expected the restore to reach the built-in compose file, got: %s", rec.Body.String())
	}
}

// TestHandleRestoreInstanceRespectsExplicitUse confirms an explicit "use"
// value from the request body is honored, not overridden by the default.
func TestHandleRestoreInstanceRespectsExplicitUse(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	origDownloadFile := core.DownloadFile
	defer func() { core.DownloadFile = origDownloadFile }()

	var capturedURL string
	core.DownloadFile = func(fileURL string, downloadLocation string) (pathlib.Path, error) {
		capturedURL = fileURL
		return pathlib.Path{}, fmt.Errorf("stop here: deliberate test failure")
	}

	dbFile, dataFile := apiValidBackupFiles(t)
	server := NewServer()

	const customURL = "https://example.org/custom-compose.yml"
	body, _ := json.Marshal(map[string]string{
		"givenName":     "restored-custom",
		"accessAddress": "http://localhost:4021",
		"use":           customURL,
		"dbFile":        dbFile,
		"dataFile":      dataFile,
	})
	req := httptest.NewRequest("POST", "/api/instances/testinst/restore", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if capturedURL != customURL {
		t.Errorf("expected an explicit \"use\" value to be passed through unchanged, got %q want %q", capturedURL, customURL)
	}
}

// apiWriteSnapshotFiles creates the named files in testinst's backup folder.
func apiWriteSnapshotFiles(t *testing.T, names ...string) {
	t.Helper()
	backupDir := core.WorkDir.Join(core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := backupDir.MkdirAll(); err != nil {
		t.Fatal(err)
	}
	for _, f := range names {
		if err := backupDir.Join(f).WriteFile([]byte("x")); err != nil {
			t.Fatal(err)
		}
		// a set with a data archive is a full one: its folder and settings too
		if prefix, ok := strings.CutSuffix(f, core.SnapshotDataSuffix); ok {
			for _, suffix := range []string{core.SnapshotFolderSuffix, core.SnapshotSettingsSuffix} {
				if err := backupDir.Join(prefix + suffix).WriteFile([]byte("x")); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}

// TestBackupsAPIRestorable: GET .../backups?type=restorable lists what the
// rollback picker offers — only complete snapshots (dump and data archive),
// newest first — and an empty list (not null) when there are none.
func TestBackupsAPIRestorable(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()

	get := func() []backup.SnapshotInfo {
		t.Helper()
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/backups?type=restorable", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("got %d: %s", rec.Code, rec.Body.String())
		}
		if strings.TrimSpace(rec.Body.String()) == "null" {
			t.Fatalf("want a JSON list, got null")
		}
		var out []backup.SnapshotInfo
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := get(); len(got) != 0 {
		t.Fatalf("no backups: got %v", got)
	}

	apiWriteSnapshotFiles(t,
		"testinst-12345-3.1.2-20260101-100000.sql.gz", "testinst-12345-3.1.2-20260101-100000.data.tar.gz",
		"testinst-12345-3.1.2-20260201-100000.sql.gz", "testinst-12345-3.1.2-20260201-100000.data.tar.gz",
		"testinst-12345-3.1.2-20260301-100000.sql.gz", // db only: not restorable
	)
	got := get()
	if len(got) != 2 || got[0].TimestampStr != "20260201-100000" || got[1].TimestampStr != "20260101-100000" {
		t.Fatalf("want the two complete snapshots, newest first; got %+v", got)
	}
}

// TestHandleReplaceInstancePassesSnapshot: the stamp the wizard sends
// reaches engine.InstanceReplace, which refuses one it doesn't have.
func TestHandleReplaceInstancePassesSnapshot(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	apiWriteSnapshotFiles(t, "testinst-12345-3.1.2-20260101-100000.sql.gz", "testinst-12345-3.1.2-20260101-100000.data.tar.gz")
	server := NewServer()

	body, _ := json.Marshal(map[string]any{"takeName": true, "stamp": "20250101-000000"})
	req := httptest.NewRequest("POST", "/api/instances/testinst/replace", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code == http.StatusOK || !strings.Contains(rec.Body.String(), "has no snapshot 20250101-000000") {
		t.Fatalf("want the unknown-stamp refusal, got %d: %s", rec.Code, rec.Body.String())
	}
}
