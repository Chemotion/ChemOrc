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

func addressRequest(t *testing.T, method, query, body string) (int, addressResponse, string) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/instances/testinst/address"+query, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	var res addressResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("%s: %v (%s)", method, err, rec.Body.String())
		}
	}
	return rec.Code, res, rec.Body.String()
}

// The dashboard's change does what `instance settings address` does (the
// address in chem_orc.yml and the PUBLIC_URL of the compose file), says when
// a restart is needed, and changes nothing on a dry run.
func TestAddressAPI(t *testing.T) {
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

		if code, res, _ := addressRequest(t, "GET", "", ""); code != http.StatusOK || res.Address != "http://localhost:4000" {
			t.Errorf("GET: %d %+v", code, res)
		}
		if code, res, _ := addressRequest(t, "POST", "?dry-run=true", `{"address":"https://eln.example.org"}`); code != http.StatusOK ||
			res.Changed || res.RestartNeeded || !strings.Contains(res.Message, "DRY-RUN") {
			t.Errorf("POST dry run: %d %+v", code, res)
		}
		if _, res, _ := addressRequest(t, "GET", "", ""); res.Address != "http://localhost:4000" {
			t.Errorf("a dry run changed the address to %s", res.Address)
		}
		code, res, body := addressRequest(t, "POST", "", `{"address":" https://eln.example.org/ "}`)
		if code != http.StatusOK || res.Address != "https://eln.example.org" || !res.Changed || res.RestartNeeded != running {
			t.Errorf("POST (running %t): %d %s", running, code, body)
		}
		if _, got, _ := addressRequest(t, "GET", "", ""); got.Address != "https://eln.example.org" {
			t.Errorf("GET after: %+v", got)
		}
		orc, _ := os.ReadFile(core.JoinPath(instDir, core.OrcComposeFilename))
		if !strings.Contains(string(orc), "eln.example.org") {
			t.Errorf("the PUBLIC_URL did not follow:\n%s", orc)
		}
		if code, res, _ := addressRequest(t, "POST", "", `{"address":"https://eln.example.org"}`); code != http.StatusOK || res.Changed || res.RestartNeeded {
			t.Errorf("POST again: %d %+v", code, res)
		}
		if code, _, _ := addressRequest(t, "POST", "", `{"address":"not an address"}`); code != http.StatusBadRequest {
			t.Errorf("POST invalid: %d, want 400", code)
		}
		if code, _, _ := addressRequest(t, "POST", "", `{`); code != http.StatusBadRequest {
			t.Errorf("POST bad body: %d, want 400", code)
		}
		teardown()
	}
}
