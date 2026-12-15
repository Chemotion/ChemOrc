package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// Turning a retired instance on is refused with the reason (409) unless the
// dashboard confirmed it; cleanup lists it.
func TestRetiredInstanceAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	core.SetRetired("testinst", &core.Retired{Since: "2026-12-07", ReplacedBy: "main"})
	server := NewServer()
	for _, path := range []string{"/api/instances/testinst/start", "/api/instances/testinst/restart"} {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("POST", path, nil))
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "replaced it on 2026-12-07") {
			t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/cleanup/retired", nil))
	var list []engine.RetiredCandidate
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0].ReplacedBy != "main" {
		t.Errorf("retired list: %s (%v)", rec.Body.String(), err)
	}
}
