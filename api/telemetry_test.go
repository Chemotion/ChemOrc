package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

func telemetryRequest(t *testing.T, server http.Handler, method, path string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, path, nil)
	rr := httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	return rr.Code, body
}

// The dashboard's telemetry card: state and preview, enable, disable.
func TestTelemetryAPI(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	cron := ""
	defer core.SetCrontabMocksForTest(
		func() (string, error) { return cron, nil },
		func(c string) error { cron = c; return nil },
	)()
	t.Setenv(core.TelemetryURLEnv, "") // nothing to send to: disable's notice is skipped
	server := NewServer()

	code, body := telemetryRequest(t, server, "GET", "/api/system/telemetry")
	if code != http.StatusOK {
		t.Fatalf("GET: %d", code)
	}
	state := body["state"].(map[string]any)
	preview := body["preview"].(map[string]any)
	if state["enabled"] != false || preview["example"] != true {
		t.Errorf("before enabling: state %v, preview example %v", state["enabled"], preview["example"])
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(preview["body"].(string)), &report); err != nil || report["install_id"] == "" {
		t.Errorf("the preview body is not the report: %v", preview["body"])
	}
	if !strings.Contains(preview["body"].(string), `"public_key":"`+core.TelemetryPreviewRedacted+`"`) || preview["note"] != core.TelemetryPreviewNote {
		t.Errorf("the preview shows the key or lacks the note: %v", preview)
	}
	for _, gone := range []string{"header", "algHeader", "signature", "alg"} {
		if _, ok := preview[gone]; ok {
			t.Errorf("the preview still carries %q", gone)
		}
	}
	if body["privacyUrl"] != core.TelemetryPrivacyURL {
		t.Errorf("preview/privacy fields: %v", body)
	}

	code, body = telemetryRequest(t, server, "POST", "/api/system/telemetry/enable")
	if code != http.StatusOK || body["state"].(map[string]any)["enabled"] != true || !engine.TelemetryEnabled() {
		t.Fatalf("enable: %d %v", code, body)
	}
	if !strings.Contains(cron, "TELEMETRY") {
		t.Error("enable did not schedule the daily job")
	}
	_, body = telemetryRequest(t, server, "GET", "/api/system/telemetry")
	if body["preview"].(map[string]any)["example"] != false || body["state"].(map[string]any)["installId"] == "" {
		t.Errorf("after enabling: %v", body)
	}

	code, body = telemetryRequest(t, server, "POST", "/api/system/telemetry/disable")
	if code != http.StatusOK || engine.TelemetryEnabled() || body["noticeDelivered"] != false {
		t.Fatalf("disable: %d %v", code, body)
	}
	if strings.Contains(cron, "TELEMETRY") {
		t.Error("disable left the daily job")
	}
}

// An air-gapped installation can't enable it.
func TestTelemetryAPIAirgapped(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	defer core.SetCrontabMocksForTest(
		func() (string, error) { return "", nil },
		func(string) error { return nil },
	)()
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	server := NewServer()
	if code, _ := telemetryRequest(t, server, "POST", "/api/system/telemetry/enable"); code != http.StatusBadRequest {
		t.Errorf("enable while air-gapped: %d", code)
	}
	if engine.TelemetryEnabled() {
		t.Error("enabled while air-gapped")
	}
}

// The telemetry state names the key's algorithm, the hybrid; there is no
// key upgrade to offer.
func TestTelemetryAPIKeyState(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	key := core.InstallationKey{Alg: core.InstallationKeyAlg, Seed: "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="}
	if err := core.SetInstallation(key, nil); err != nil {
		t.Fatal(err)
	}
	_, body := telemetryRequest(t, server, "GET", "/api/system/telemetry")
	st := body["state"].(map[string]any)
	if st["keyAlg"] != core.InstallationKeyAlg || st["installId"] != key.ID() {
		t.Errorf("state: %v", st)
	}
	if _, ok := st["keyUpgradable"]; ok {
		t.Errorf("the state offers a key upgrade: %v", st)
	}
	if code, _ := telemetryRequest(t, server, "POST", "/api/system/telemetry/upgrade-key"); code == http.StatusOK {
		t.Error("the key-upgrade route answers")
	}
}

// The dashboard's mailing-list form: the address alone goes to the receiver,
// a failed delivery is a 200 that says so, and a ?dry-run request sends
// nothing.
func TestTelemetryAPIRegister(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	var bodies []string
	status := http.StatusOK
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == core.TelemetryHealthPath {
			return // the health check is not part of what the test counts
		}
		b, _ := io.ReadAll(r.Body)
		bodies = append(bodies, r.URL.Path+" "+string(b))
		w.WriteHeader(status)
	}))
	defer receiver.Close()
	t.Setenv(core.TelemetryURLEnv, receiver.URL)
	server := NewServer()
	post := func(path, body string) (int, map[string]any) {
		req, _ := http.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		server.ServeHTTP(rr, req)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}

	_, body := telemetryRequest(t, server, "GET", "/api/system/telemetry")
	if body["registerAvailable"] != true {
		t.Errorf("registerAvailable = %v", body["registerAvailable"])
	}
	if code, out := post("/api/system/telemetry/register", `{"email":"dash@example.org"}`); code != http.StatusOK || out["sent"] != true {
		t.Fatalf("register: %d %v", code, out)
	}
	if len(bodies) != 1 || bodies[0] != core.RegisterPath+` {"email":"dash@example.org"}` {
		t.Errorf("the receiver got %q", bodies)
	}
	if code, _ := post("/api/system/telemetry/register", `{"email":"nope"}`); code != http.StatusBadRequest {
		t.Errorf("an address that is none: %d", code)
	}
	if code, out := post("/api/system/telemetry/register?dry-run=true", `{"email":"dash@example.org"}`); code != http.StatusOK || out["sent"] != false || out["dryRun"] != true {
		t.Errorf("dry run: %d %v", code, out)
	}
	status = http.StatusServiceUnavailable
	if code, out := post("/api/system/telemetry/register", `{"email":"dash@example.org"}`); code != http.StatusOK || out["sent"] != false {
		t.Errorf("a failing receiver: %d %v", code, out)
	}
	if len(bodies) != 2 {
		t.Errorf("the receiver got %q", bodies)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	if code, _ := post("/api/system/telemetry/register", `{"email":"dash@example.org"}`); code != http.StatusBadRequest {
		t.Errorf("air-gapped: %d", code)
	}
	if len(bodies) != 2 {
		t.Errorf("sent while air-gapped: %q", bodies)
	}
}
