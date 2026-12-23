package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func privilegesRequest(t *testing.T, method, body string) (int, privilegesResponse) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/instances/testinst/privileges", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	var res privilegesResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s: %v (%s)", method, err, rec.Body.String())
		}
	}
	return rec.Code, res
}

// The dashboard's switch does what `instance settings privileges` does, and
// says when a restart is needed.
func TestPrivilegesAPI(t *testing.T) {
	for _, running := range []bool{false, true} {
		teardown := apiTestSetup(t)
		instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
		if err := core.MkdirAllDefault(instDir); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  dbupgrade:\n    image: u\n  db:\n    image: d\n  eln:\n    image: e\n")); err != nil {
			t.Fatal(err)
		}
		apiTestRunningState = running

		if code, res := privilegesRequest(t, "GET", ""); code != http.StatusOK || res.Level != core.PrivilegesStandard {
			t.Errorf("GET: %d %+v", code, res)
		}
		code, res := privilegesRequest(t, "POST", `{"level":"minimal"}`)
		if code != http.StatusOK || res.Level != core.PrivilegesMinimal || !res.Changed || res.RestartNeeded != running ||
			!slices.Equal(res.Services, []string{"dbupgrade", "db", "eln"}) {
			t.Errorf("POST minimal (running %t): %d %+v", running, code, res)
		}
		orc, _ := os.ReadFile(core.JoinPath(instDir, core.OrcComposeFilename))
		if !strings.Contains(string(orc), "cap_drop: [ALL]") {
			t.Errorf("no keys in %s:\n%s", core.OrcComposeFilename, orc)
		}
		if admin, _ := os.ReadFile(core.JoinPath(instDir, core.AdminComposeFilename)); strings.Contains(string(admin), "no-new-privileges") {
			t.Errorf("%s got keys:\n%s", core.AdminComposeFilename, admin)
		}
		if code, res := privilegesRequest(t, "POST", `{"level":"minimal"}`); code != http.StatusOK || res.Changed || res.RestartNeeded {
			t.Errorf("POST minimal again: %d %+v", code, res)
		}
		if code, _ := privilegesRequest(t, "POST", `{"level":"harden"}`); code != http.StatusBadRequest {
			t.Errorf("POST harden: %d, want 400", code)
		}
		if code, res := privilegesRequest(t, "POST", `{"level":"standard"}`); code != http.StatusOK || res.Level != core.PrivilegesStandard || !res.Changed {
			t.Errorf("POST standard: %d %+v", code, res)
		}
		teardown()
	}
}
