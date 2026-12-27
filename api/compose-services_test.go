package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

func servicesAPIFixture(t *testing.T) http.Handler {
	t.Helper()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  db:\n    image: postgres:15\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  spectra:\n    image: complat/chemotion:spectra-4.0.1\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	return NewServer()
}

func post(t *testing.T, server http.Handler, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// The list carries the per-service detail; version and rollback refuse
// what they can't do with 400 and the reason.
func TestServiceVersionAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := servicesAPIFixture(t)

	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/services", nil))
	var details []compose.ServiceDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &details); err != nil || len(details) != 3 {
		t.Fatalf("details %v err %v: %s", details, err, rec.Body)
	}
	for _, d := range details {
		if d.Purpose == "" || d.Purpose != core.ServicePurpose(d.Name) {
			t.Errorf("%s: purpose %q", d.Name, d.Purpose)
		}
		if d.Name == "db" && d.Movable {
			t.Error("db is movable")
		}
		if d.Name == "spectra" && (!d.Movable || d.Image != "complat/chemotion:spectra-4.0.1") {
			t.Errorf("spectra = %+v", d)
		}
	}

	for _, c := range []struct{ path, body, want string }{
		{"/api/instances/testinst/services/spectra/version", `{}`, "target"},
		{"/api/instances/testinst/services/db/version", `{"target":"postgres:16"}`, "full ELN upgrade"},
		{"/api/instances/testinst/services/spectra/version", `{"target":"other/spectra:1"}`, "service matrix"},
		{"/api/instances/testinst/services/spectra/rollback", ``, "no previous image"},
	} {
		code, out := post(t, server, c.path, c.body)
		if errText, _ := out["error"].(string); code != http.StatusBadRequest || !strings.Contains(errText, c.want) {
			t.Errorf("%s %s: %d %v, want 400 %q", c.path, c.body, code, out, c.want)
		}
	}
}

// The known-bad notice is shown until the dashboard clears it.
func TestKnownBadImagesNotice(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	orig := applyKnownBadImages
	t.Cleanup(func() { applyKnownBadImages = orig; knownBad.notices = nil })
	applyKnownBadImages = func() []engine.KnownBadImages {
		return []engine.KnownBadImages{{Instance: "testinst", Changes: []compose.ImageChange{{Service: "ketchersvc", Image: "k:2", Reason: "renders blank", Current: "k:1"}}}}
	}
	rememberKnownBadImages()
	server := NewServer()
	info := func() []any {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/info", nil))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		notices, _ := out["knownBadImages"].([]any)
		return notices
	}
	if got := info(); len(got) != 1 || !strings.Contains(got[0].(string), "k:1 is known to be bad") {
		t.Fatalf("notices = %v", got)
	}
	if code, _ := post(t, server, "/api/system/known-bad-images/clear", ""); code != http.StatusOK {
		t.Fatalf("clear: %d", code)
	}
	if got := info(); len(got) != 0 {
		t.Errorf("not cleared: %v", got)
	}
}

// The dashboard's system info carries the notice that GitHub has not been
// reached for over a week, and nothing otherwise.
func TestSystemInfoCarriesTheGitHubNotice(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	notice := func() string {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/info", nil))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		s, _ := out["githubNotice"].(string)
		return s
	}
	if got := notice(); got != "" {
		t.Errorf("notice without a failure: %q", got)
	}
	key := func(k string) string { return core.JoinKey(core.StateWord, k) }
	core.Conf.Set(key(core.GitHubReachedKey), time.Now().Add(-10*24*time.Hour))
	core.Conf.Set(key(core.GitHubFailingSinceKey), time.Now().Add(-time.Hour))
	if got := notice(); !strings.Contains(got, "has not reached GitHub since") {
		t.Errorf("notice = %q", got)
	}
}

// msconvert goes on and off with spectra: the toggle refuses it with 400
// and names the service to switch.
func TestToggleOfAServiceThatGoesWithAnotherIsRefused(t *testing.T) {
	defer apiTestSetup(t)()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  db:\n    image: postgres:15\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  spectra:\n    image: complat/chemotion:spectra-4.0.1\n  msconvert:\n    image: complat/chemotion:msconvert-4.0.1\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	code, out := post(t, NewServer(), "/api/instances/testinst/services/msconvert/toggle", ``)
	if errText, _ := out["error"].(string); code != http.StatusBadRequest || errText != "msconvert goes on and off with spectra: switch spectra instead." {
		t.Errorf("%d %v", code, out)
	}
}

// The files of the list that no service owns say what they hold.
func TestConfigListDescribesTheOwnerlessFiles(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := servicesAPIFixture(t)

	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/configs", nil))
	var files []config.ConfigFileInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &files); err != nil || len(files) == 0 {
		t.Fatalf("files %v err %v: %s", files, err, rec.Body)
	}
	for _, f := range files {
		want := map[string]string{core.InstanceEnvFilename: core.EnvFilePurpose, core.WelcomeMessageFile: core.WelcomeMessagePurpose}[f.Name]
		if f.Purpose != want {
			t.Errorf("%s: purpose %q, want %q", f.Name, f.Purpose, want)
		}
	}
}

func TestServicesAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instDir: %v", err)
	}
	mockCompose := []byte(`version: '3.9'
services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
  ketchersvc:
    image: complat/chemotion:ketchersvc-4.0.2
  spectra:
    image: complat/chemotion:spectra-4.0.2
  msconvert:
    image: complat/chemotion:msconvert-4.0.2
`)
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}

	server := NewServer()

	// 1. Get services (should have db, eln, ketchersvc from mock setup)
	req := httptest.NewRequest("GET", "/api/instances/testinst/services", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var services []compose.ServiceStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &services); err != nil {
		t.Fatalf("failed to unmarshal services: %v", err)
	}

	foundKetcher := false
	for _, s := range services {
		if s.Name == "ketchersvc" {
			foundKetcher = true
			if !s.Enabled {
				t.Errorf("Expected ketchersvc to be enabled by default")
			}
		}
	}
	if !foundKetcher {
		t.Errorf("ketchersvc not found in services list: %v", services)
	}

	// 2. Toggle ketchersvc to disable it
	req = httptest.NewRequest("POST", "/api/instances/testinst/services/ketchersvc/toggle", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	var toggleRes map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &toggleRes); err != nil {
		t.Fatalf("failed to unmarshal toggle result: %v", err)
	}
	if toggleRes["enabled"] != false {
		t.Errorf("Expected enabled false, got %v", toggleRes["enabled"])
	}
	// what stops working is in the answer (the table's text)
	if w, _ := toggleRes["warnings"].([]any); len(w) != 1 || w[0] != "ketchersvc is off: "+core.ServiceStops("ketchersvc") {
		t.Errorf("warnings: %v", toggleRes["warnings"])
	}

	// 3. Verify it is disabled in the services list
	req = httptest.NewRequest("GET", "/api/instances/testinst/services", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	if err := json.Unmarshal(rec.Body.Bytes(), &services); err != nil {
		t.Fatalf("failed to unmarshal services: %v", err)
	}

	for _, s := range services {
		if s.Name == "ketchersvc" && s.Enabled {
			t.Errorf("Expected ketchersvc to be disabled after toggle")
		}
	}

	// 4. Try disabling core service eln via API (should return Bad Request)
	req = httptest.NewRequest("POST", "/api/instances/testinst/services/eln/toggle", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 Bad Request when disabling eln, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// Try disabling core service db via API (should return Bad Request)
	req = httptest.NewRequest("POST", "/api/instances/testinst/services/db/toggle", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 Bad Request when disabling db, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 5. Say where a service comes from: only the optional ones, and only
	// from what can be another server.
	post := func(path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/instances/testinst/services/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}
	for _, c := range []struct {
		path, body string
		status     int
		answer     string
	}{
		{"ketchersvc/source", `{"source":"here"}`, http.StatusOK, `"source":"here"`},
		{"ketchersvc/source", `{"source":"off"}`, http.StatusOK, `"source":"off"`},
		{"ketchersvc/source", `{"source":"on"}`, http.StatusBadRequest, "source must be here, elsewhere or off"},
		{"ketchersvc/source", `{"source":"elsewhere","address":"somewhere"}`, http.StatusBadRequest, "full web address"},
		{"msconvert/source", `{"source":"off"}`, http.StatusBadRequest, "change spectra instead"},
		{"eln/source", `{"source":"off"}`, http.StatusBadRequest, "no service that can be turned off"},
		{"sources", `{"services":{"ketchersvc":{"source":"here"},"spectra":{"source":"off"}}}`, http.StatusOK, `"spectra":{`},
		{"sources", `{"services":{"ketchersvc":{"source":"off"},"spectra":{"source":"on"}}}`, http.StatusBadRequest, "source must be here, elsewhere or off"},
		{"sources", `{"services":{"eln":{"source":"off"}}}`, http.StatusBadRequest, "no service that can be turned off"},
		{"sources", `{}`, http.StatusBadRequest, "name the services"},
		{"ketchersvc/check", `{"address":"ftp://k.example.org"}`, http.StatusBadRequest, "full web address"},
		{"eln/check", `{"address":"https://k.example.org"}`, http.StatusBadRequest, "takes no address"},
		// the address as the ELN needs it; nothing runs here that could ask it
		{"ketchersvc/check", `{"address":"https://k.example.org"}`, http.StatusOK, `"address":"https://k.example.org/render/"`},
	} {
		if rec := post(c.path, c.body); rec.Code != c.status || !strings.Contains(rec.Body.String(), c.answer) {
			t.Errorf("%s %s: %d %s", c.path, c.body, rec.Code, rec.Body.String())
		}
	}
}

// An address in use is checked as the ELN has it, not completed.
func TestServiceCheckOfTheAddressInUse(t *testing.T) {
	defer apiTestSetup(t)()
	path := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", config.AllowedConfigs["config/converter.yml"])
	if err := core.MkdirAllDefault(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(path, []byte("production:\n  :url: https://c.example.org\n")); err != nil {
		t.Fatal(err)
	}
	server := NewServer()
	for address, want := range map[string]string{"https://c.example.org": "https://c.example.org", "https://d.example.org": "https://d.example.org/"} {
		req := httptest.NewRequest("POST", "/api/instances/testinst/services/converter/check", strings.NewReader(`{"address":"`+address+`"}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"address":"`+want+`"`) {
			t.Errorf("%s: %d %s", address, rec.Code, rec.Body.String())
		}
	}
}
