package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Files chemOrc keeps but does not offer are refused with a 400 on every
// config route, and the message says where to edit them.
func TestDroppedConfigFilesAreRefusedByTheAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	dropped := map[string]string{
		"config/datacollectors.yml": "datacollectors", "config/structure_editors.yml": "structure_editors",
		"config/editors.yml": "editors", "config/inference.yml": "inference", "config/scifinder_n.yml": "scifinder_n",
		"config/radar.yml": "radar", "config/storage.yml": "storage", "config/shrine.yml": "shrine",
		"config/profile_default.yml": "profile_default", "config/ui_components.yml": "ui_components",
		"config/database.yml": "database",
	}
	do := func(method, url, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}
	for file, kind := range dropped {
		for _, call := range [][3]string{
			{"GET", "/api/instances/testinst/configs/file?filename=" + file, ""},
			{"POST", "/api/instances/testinst/configs/file?filename=" + file, `{"content":"x"}`},
			{"DELETE", "/api/instances/testinst/configs/file?filename=" + file, ""},
			{"GET", "/api/instances/testinst/config/" + kind, ""},
			{"POST", "/api/instances/testinst/config/" + kind, `{"key":"a","value":"b"}`},
			{"DELETE", "/api/instances/testinst/config/" + kind + "?key=a", ""},
		} {
			rec := do(call[0], call[1], call[2])
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "system maintain files") {
				t.Errorf("%s %s = %d %s", call[0], call[1], rec.Code, rec.Body.String())
			}
		}
	}
}
