package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// TestStructuredConfigAPI covers the new structured-config endpoints
// (GET/POST/DELETE /api/instances/:name/config/:kind) added alongside the
// existing raw-file "configs/file" routes. It confirms: get/set/delete on a
// known structured kind works and reports changed/wasRunning correctly, an
// unknown kind, or one of a file chemOrc keeps without offering it, is rejected
// with 400, and the raw-file routes keep working alongside these.
func TestStructuredConfigAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instDir: %v", err)
	}

	// 1. GET structured config for "database" kind before anything is set
	// (nothing on disk yet -> import is a no-op -> empty map).
	req := httptest.NewRequest("GET", "/api/instances/testinst/config/indigo_service", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var cfg map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
		t.Fatalf("failed to unmarshal config: %v", err)
	}
	if len(cfg) != 0 {
		t.Errorf("Expected empty structured config initially, got %v", cfg)
	}

	// 2. Instance is not running -> POST should report wasRunning=false and
	// changed=true (new key -> rendered file content changes).
	apiTestRunningState = false
	setBody, _ := json.Marshal(SetStructuredConfigRequest{
		Key:   "adapter",
		Value: "postgresql",
	})
	req = httptest.NewRequest("POST", "/api/instances/testinst/config/indigo_service", bytes.NewReader(setBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var setRes map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &setRes); err != nil {
		t.Fatalf("failed to unmarshal set result: %v", err)
	}
	if setRes["changed"] != true {
		t.Errorf("Expected changed=true, got %v", setRes["changed"])
	}
	if setRes["wasRunning"] != false {
		t.Errorf("Expected wasRunning=false, got %v", setRes["wasRunning"])
	}

	// 3. GET again -> the key should now be present.
	req = httptest.NewRequest("GET", "/api/instances/testinst/config/indigo_service", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cfg); err != nil {
		t.Fatalf("failed to unmarshal config: %v", err)
	}
	if cfg["adapter"] != "postgresql" {
		t.Errorf("Expected adapter=postgresql, got %v", cfg["adapter"])
	}

	// 4. Instance is running and the value actually changes -> wasRunning and
	// changed should both be true.
	apiTestRunningState = true
	setBody2, _ := json.Marshal(SetStructuredConfigRequest{
		Key:   "adapter",
		Value: "postgresql2",
	})
	req = httptest.NewRequest("POST", "/api/instances/testinst/config/indigo_service", bytes.NewReader(setBody2))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &setRes); err != nil {
		t.Fatalf("failed to unmarshal set result: %v", err)
	}
	if setRes["changed"] != true {
		t.Errorf("Expected changed=true, got %v", setRes["changed"])
	}
	if setRes["wasRunning"] != true {
		t.Errorf("Expected wasRunning=true, got %v", setRes["wasRunning"])
	}

	// 5. Setting the same value again -> changed should be false.
	req = httptest.NewRequest("POST", "/api/instances/testinst/config/indigo_service", bytes.NewReader(setBody2))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &setRes); err != nil {
		t.Fatalf("failed to unmarshal set result: %v", err)
	}
	if setRes["changed"] != false {
		t.Errorf("Expected changed=false when value is unchanged, got %v", setRes["changed"])
	}

	// 6. DELETE the key -> changed=true, and a follow-up GET no longer shows it.
	req = httptest.NewRequest("DELETE", "/api/instances/testinst/config/indigo_service?key=adapter", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var delRes map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &delRes); err != nil {
		t.Fatalf("failed to unmarshal delete result: %v", err)
	}
	if delRes["changed"] != true {
		t.Errorf("Expected changed=true after delete, got %v", delRes["changed"])
	}
	if delRes["wasRunning"] != true {
		t.Errorf("Expected wasRunning=true after delete (instance still running), got %v", delRes["wasRunning"])
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/config/indigo_service", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	// json.Unmarshal into an already-populated map merges rather than resets
	// it, so reuse of the earlier `cfg` variable would hide a real regression
	// behind stale keys from previous steps — use a fresh map here.
	cfgAfterDelete := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &cfgAfterDelete); err != nil {
		t.Fatalf("failed to unmarshal config: %v", err)
	}
	if _, ok := cfgAfterDelete["adapter"]; ok {
		t.Errorf("Expected adapter key to be removed, got %v", cfgAfterDelete)
	}

	// 7. DELETE missing key query param -> 400.
	req = httptest.NewRequest("DELETE", "/api/instances/testinst/config/indigo_service", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 when key query parameter is missing, got %d", rec.Code)
	}

	// 8. Unknown kind -> 400, not 500.
	req = httptest.NewRequest("GET", "/api/instances/testinst/config/bogus", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 for unknown config kind, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 9. A kind of a file that is not offered for editing -> 400.
	req = httptest.NewRequest("GET", "/api/instances/testinst/config/database", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 for a kind that is not offered, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 10. The raw-file routes keep working alongside the structured routes.
	saveBody, _ := json.Marshal(SaveConfigRequest{
		Content: "# converter placeholder\n",
	})
	req = httptest.NewRequest("POST", "/api/instances/testinst/configs/file?filename=config/converter.yml", bytes.NewReader(saveBody))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200 saving converter.yml via raw route, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file?filename=config/converter.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200 reading converter.yml via raw route, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var getRes map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &getRes)
	if getRes["content"] != "# converter placeholder\n" {
		t.Errorf("Expected converter.yml raw content to round-trip, got %q", getRes["content"])
	}
}

// The welcome message goes through the whole-file routes: a running ELN gets
// it at once ("live"), and a text it can't show is refused.
func TestWelcomeMessageAPI(t *testing.T) {
	defer apiTestSetup(t)()
	server := NewServer()
	apiTestRunningState = true
	call := func(method, body string) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(method, "/api/instances/testinst/configs/file?filename="+core.WelcomeMessageFile, bytes.NewReader([]byte(body)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		var answer map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &answer); err != nil {
			t.Fatalf("%s: %v: %s", method, err, rec.Body)
		}
		return rec.Code, answer
	}
	if code, answer := call("POST", `{"content":"# Hello"}`); code != http.StatusOK || answer["live"] != true {
		t.Errorf("save: %d %v", code, answer)
	}
	if len(apiTestRestored) != 1 || apiTestRestored[0] != core.WelcomeMessageFile {
		t.Errorf("the running ELN got %v", apiTestRestored)
	}
	if code, answer := call("GET", ""); code != http.StatusOK || answer["content"] != "# Hello" {
		t.Errorf("read: %d %v", code, answer)
	}
	if code, answer := call("POST", `{"content":" "}`); code != http.StatusBadRequest {
		t.Errorf("an empty text: %d %v", code, answer)
	}
	if code, answer := call("DELETE", ""); code != http.StatusOK || answer["live"] != true {
		t.Errorf("remove: %d %v", code, answer)
	}
	if _, answer := call("GET", ""); answer["content"] != "" {
		t.Errorf("after removing: %v", answer)
	}
}

func TestAPIConfigs(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Ensure instance folder exists
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instDir: %v", err)
	}

	// 1. GET /api/instances/testinst/configs -> list
	req := httptest.NewRequest("GET", "/api/instances/testinst/configs", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var configs []config.ConfigFileInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &configs); err != nil {
		t.Fatalf("failed to unmarshal configs: %v", err)
	}
	if len(configs) != len(config.AllowedConfigNames()) {
		t.Errorf("Expected %d config files, got %d", len(config.AllowedConfigNames()), len(configs))
	}
	kinds := map[string]string{}
	for _, c := range configs {
		kinds[c.Name] = c.Kind
	}
	if kinds["config/ketcher_service.yml"] != "ketcher_service" || kinds["config/converter.yml"] != "converter" || len(kinds) != len(config.AllowedConfigNames()) {
		t.Errorf("kinds = %v", kinds)
	}

	// 2. POST /api/instances/testinst/configs/file?filename=config/indigo_service.yml -> save
	bodyBytes, _ := json.Marshal(SaveConfigRequest{
		Content: "production:\n  adapter: postgresql",
	})
	req = httptest.NewRequest("POST", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}

	// 3. GET /api/instances/testinst/configs/file?filename=config/indigo_service.yml -> read
	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var getRes map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &getRes)
	if getRes["content"] != "production:\n  adapter: postgresql" {
		t.Errorf("Expected content match, got %q", getRes["content"])
	}

	// 4. DELETE /api/instances/testinst/configs/file?filename=config/indigo_service.yml
	// -> the image's own file goes back into the app volume
	req = httptest.NewRequest("DELETE", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	if len(apiTestRestored) != 1 || apiTestRestored[0] != "config/indigo_service.yml" {
		t.Errorf("restored = %v", apiTestRestored)
	}

	// 4b. without a copy, GET shows the image's own file
	apiTestImageFiles["config/indigo_service.yml"] = "production:\n  adapter: image\n"
	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file?filename=config/indigo_service.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	_ = json.Unmarshal(rec.Body.Bytes(), &getRes)
	if getRes["content"] != "production:\n  adapter: image\n" || getRes["source"] != config.SourceImage {
		t.Errorf("GET without a copy = %v", getRes)
	}

	// 5. Query parameter validation
	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 when filename parameter is missing, got %d", rec.Code)
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/configs/file?filename=../malicious.yml", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected 400 when path traversal is attempted, got %d", rec.Code)
	}
}
