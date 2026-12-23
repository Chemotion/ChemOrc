package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func networksRequest(t *testing.T, method, body string) (int, networksResponse) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/instances/testinst/networks", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	var res networksResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s: %v (%s)", method, err, rec.Body.String())
		}
	}
	return rec.Code, res
}

// The dashboard's switch does what `instance settings networks` does, and
// says when a restart is needed.
func TestNetworksAPI(t *testing.T) {
	for _, running := range []bool{false, true} {
		teardown := apiTestSetup(t)
		instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
		if err := core.MkdirAllDefault(instDir); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  db:\n    image: d\n  eln:\n    image: e\n")); err != nil {
			t.Fatal(err)
		}
		apiTestRunningState = running

		if code, res := networksRequest(t, "GET", ""); code != http.StatusOK || res.Mode != core.NetworksShared {
			t.Errorf("GET: %d %+v", code, res)
		}
		code, res := networksRequest(t, "POST", `{"mode":"per-link"}`)
		if code != http.StatusOK || res.Mode != core.NetworksPerLink || !res.Changed || res.RestartNeeded != running {
			t.Errorf("POST per-link (running %t): %d %+v", running, code, res)
		}
		orc, _ := os.ReadFile(core.JoinPath(instDir, core.OrcComposeFilename))
		if !strings.Contains(string(orc), "link-eln-worker-db:") {
			t.Errorf("no link networks:\n%s", orc)
		}
		if code, res := networksRequest(t, "GET", ""); code != http.StatusOK || res.Mode != core.NetworksPerLink {
			t.Errorf("GET after: %d %+v", code, res)
		}
		if code, res := networksRequest(t, "POST", `{"mode":"per-link"}`); code != http.StatusOK || res.Changed || res.RestartNeeded {
			t.Errorf("POST per-link again: %d %+v", code, res)
		}
		if code, _ := networksRequest(t, "POST", `{"mode":"private"}`); code != http.StatusBadRequest {
			t.Errorf("POST private: %d, want 400", code)
		}
		if code, res := networksRequest(t, "POST", `{"mode":"shared"}`); code != http.StatusOK || res.Mode != core.NetworksShared || !res.Changed {
			t.Errorf("POST shared: %d %+v", code, res)
		}
		teardown()
	}
}
