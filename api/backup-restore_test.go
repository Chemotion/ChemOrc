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
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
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
// handleRestoreInstance setting Use: without it every dashboard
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
	core.DownloadFile = func(fileURL string, downloadLocation string) (string, error) {
		capturedURL, downloaded = fileURL, true
		// Fail deliberately after capturing the URL - this test only cares
		// what handleRestoreInstance resolved "use" to, not whether the rest
		// of InstanceCreate/InstanceRestore's DB/data restore chain succeeds
		// (that's covered separately by engine's own InstanceRestore tests).
		return "", fmt.Errorf("stop here: deliberate test failure")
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
	req := httptest.NewRequest("POST", "/api/instances/from-backup", bytes.NewReader(body))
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
	core.DownloadFile = func(fileURL string, downloadLocation string) (string, error) {
		capturedURL = fileURL
		return "", fmt.Errorf("stop here: deliberate test failure")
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
	req := httptest.NewRequest("POST", "/api/instances/from-backup", bytes.NewReader(body))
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
	backupDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatal(err)
	}
	for _, f := range names {
		if err := core.WriteFileDefault(core.JoinPath(backupDir, f), []byte("x")); err != nil {
			t.Fatal(err)
		}
		// a set with a data archive is a full one: its folder and settings too
		if prefix, ok := strings.CutSuffix(f, core.SnapshotDataSuffix); ok {
			for _, suffix := range []string{core.SnapshotFolderSuffix, core.SnapshotSettingsSuffix} {
				if err := core.WriteFileDefault(core.JoinPath(backupDir, prefix+suffix), []byte("x")); err != nil {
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

// An address that is not one an instance may have is refused before anything
// is made.
func TestRestoreRefusesAnInvalidAddress(t *testing.T) {
	defer apiTestSetup(t)()
	log := recordDocker(nil)
	log.calls = nil
	rec := doRequest(t, "POST", "/api/instances/from-backup", `{"givenName":"fresh","accessAddress":"not an address","dbFile":"db.sql.gz","dataFile":"data.tar.gz"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "address is invalid") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if len(log.calls) != 0 {
		t.Errorf("a refused restore ran docker: %v", log.calls)
	}
}

// A new instance from backup files has its own route, which does not clash
// with the routes of a named instance; the old path through an existing
// instance is gone.
func TestFromBackupRoute(t *testing.T) {
	defer apiTestSetup(t)()
	rec := doRequest(t, "POST", "/api/instances/from-backup", `{"givenName":"fresh","accessAddress":"not an address","dbFile":"db.sql.gz","dataFile":"data.tar.gz"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "address is invalid") {
		t.Errorf("from-backup did not reach the handler: %d %s", rec.Code, rec.Body)
	}
	rec = doRequest(t, "POST", "/api/instances/testinst/restore", `{"givenName":"fresh","dbFile":"db.sql.gz","dataFile":"data.tar.gz"}`)
	if rec.Code != http.StatusNotFound && rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("the old path answers %d, want 404", rec.Code)
	}
}

// A restore without the database backup is a bad request, not a server
// error about a file that does not exist.
func TestHandleRestoreInstanceNeedsTheDatabaseFile(t *testing.T) {
	defer apiTestSetup(t)()
	rec := doRequest(t, "POST", "/api/instances/from-backup", `{"givenName":"restored","accessAddress":"http://localhost:4020"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "dbFile") {
		t.Errorf("no dbFile: %d %s", rec.Code, rec.Body.String())
	}
}

// A restore without the data archive is refused as a bad request before
// anything is made.
func TestRestoreRequiresTheDataFile(t *testing.T) {
	defer apiTestSetup(t)()
	log := recordDocker(nil)
	log.calls = nil
	rec := doRequest(t, "POST", "/api/instances/from-backup", `{"givenName":"fresh","dbFile":"db.sql.gz","dataFile":"  "}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "dataFile") {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	if len(log.calls) != 0 {
		t.Errorf("a refused restore ran docker: %v", log.calls)
	}
}

// A port that is no TCP port is refused as a bad request.
func TestRestoreRefusesABadPort(t *testing.T) {
	defer apiTestSetup(t)()
	for _, port := range []string{"0", "65536", "http", "-1"} {
		rec := doRequest(t, "POST", "/api/instances/from-backup", `{"givenName":"fresh","port":"`+port+`","dbFile":"db.sql.gz","dataFile":"data.tar.gz"}`)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "port") {
			t.Errorf("port %s: %d %s", port, rec.Code, rec.Body)
		}
	}
}

// The port of the request is the one the new instance gets, whatever port its
// address names; without an address it is one of this computer.
func TestRestoreTakesThePort(t *testing.T) {
	defer apiTestSetup(t)()
	orig := instanceRestore
	defer func() { instanceRestore = orig }()
	var got string
	instanceRestore = func(details *engine.NewInstance, _, _, _ string) error {
		got = details.AccessAddress
		return nil
	}
	for _, c := range []struct{ request, want string }{
		{`"accessAddress":"http://localhost","port":"4002"`, "http://localhost:4002"},
		{`"accessAddress":"https://eln.example.org:4001","port":" 4002 "`, "https://eln.example.org:4002"},
		{`"port":"4002"`, "http://localhost:4002"},
		{`"accessAddress":"https://eln.example.org"`, "https://eln.example.org"},
		{`"accessAddress":""`, "http://localhost"},
	} {
		got = ""
		rec := doRequest(t, "POST", "/api/instances/from-backup", `{"givenName":"fresh",`+c.request+`,"dbFile":"db.sql.gz","dataFile":"data.tar.gz"}`)
		if rec.Code != http.StatusOK || got != c.want {
			t.Errorf("%s: %d %s, address %q, want %q", c.request, rec.Code, rec.Body, got, c.want)
		}
	}
}
