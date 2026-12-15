package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// POST /backups/verify reads the newest set through and answers the result;
// the result is recorded, listed with the set and served by GET.
func TestBackupVerifyEndpoints(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/instances/testinst/backups/verify", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	// nothing to verify yet
	if rec := post(`{}`); rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "no archive to verify") {
		t.Errorf("nothing to verify: %d %s", rec.Code, rec.Body.String())
	}

	dir := core.InstanceBackupDir(core.GetInternalName("testinst"))
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	stamp := "20261203-020000"
	for _, suffix := range []string{".sql.gz", ".data.tar.gz", ".folder.tar.gz", ".settings.yml"} {
		if err := os.WriteFile(filepath.Join(dir, core.GetInternalName("testinst")+"-4.0.2-"+stamp+suffix), []byte("x"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	rec := post(`{}`)
	var res backup.VerifyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK || !res.OK || res.Target != stamp || res.Time.IsZero() {
		t.Fatalf("verify: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/backups/verify", nil))
	var records map[string]backup.VerifyResult
	if err := json.Unmarshal(rec.Body.Bytes(), &records); err != nil || !records["snapshot:"+stamp].OK {
		t.Errorf("GET verify: %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/backups", nil))
	var sets []backup.SnapshotInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &sets); err != nil || len(sets) != 1 || sets[0].Verified == nil || !sets[0].Verified.OK {
		t.Errorf("the listing lacks the result: %s", rec.Body.String())
	}
	if rec := post(`{"target":"nonsense"}`); rec.Code != http.StatusInternalServerError {
		t.Errorf("an unknown target: %d", rec.Code)
	}
}

// Verifying a backup stays allowed on an instance below the ELN minimum.
func TestBackupVerifyAllowedBelowTheMinimum(t *testing.T) {
	for _, key := range []string{"GET backups/verify", "POST backups/verify"} {
		if !belowMinimumAllowed[key] {
			t.Errorf("%s must be allowed below the ELN minimum", key)
		}
	}
}
