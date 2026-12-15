package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/engine/backup"
)

func TestBackupRetentionEndpoints(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()

	get := func() (out struct {
		Retention backup.Retention `json:"retention"`
		Defaults  backup.Retention `json:"defaults"`
	}) {
		t.Helper()
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/backups/retention", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET: %d %s", rec.Code, rec.Body.String())
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/instances/testinst/backups/retention", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	first := get()
	if first.Retention != backup.DefaultRetention() || first.Defaults != backup.DefaultRetention() {
		t.Errorf("initial GET: %+v", first)
	}
	if rec := post(`{"keepDays":3,"keepWeekly":1,"keepMonthly":24}`); rec.Code != http.StatusOK {
		t.Fatalf("POST: %d %s", rec.Code, rec.Body.String())
	}
	want := backup.Retention{KeepDays: 3, KeepWeekly: 1, KeepMonthly: 24}
	if got := get().Retention; got != want {
		t.Errorf("after POST: %+v, want %+v", got, want)
	}
	if rec := post(`{"keepDays":3,"keepWeekly":9,"keepMonthly":24}`); rec.Code != http.StatusBadRequest {
		t.Errorf("keepWeekly 9: %d, want 400", rec.Code)
	}
	if got := get().Retention; got != want {
		t.Errorf("a refused POST changed the retention: %+v", got)
	}
}
