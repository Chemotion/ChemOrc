package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/Chemotion/chemOrc/engine/proxy"
)

// apiProxyPost posts body (nil: none) to the proxy endpoint path.
func apiProxyPost(t *testing.T, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body == nil {
		reader = bytes.NewReader(nil)
	} else {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest("POST", "/api/system/proxy/"+path, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	return rec
}

// While other containers use Traefik, stop and remove answer 409 with their
// names; with force they go on. The status names what containers of your
// own need, and who uses Traefik now.
func TestProxyEndpointsWithOtherContainers(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	if rec := apiProxyPost(t, "configure", map[string]any{"proxyType": "traefik", "httpPort": apiFreePort(t), "httpsPort": apiFreePort(t), "sslType": "none"}); rec.Code != http.StatusOK {
		t.Fatalf("configure: %d %s", rec.Code, rec.Body.String())
	}
	orig := proxy.OtherContainers
	t.Cleanup(func() { proxy.OtherContainers = orig })
	proxy.OtherContainers = func() ([]string, error) { return []string{"wiki-1"}, nil }

	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/proxy/status", nil))
	var status struct {
		Shared struct {
			Network, Label  string
			OtherContainers []string `json:"otherContainers"`
		} `json:"shared"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if status.Shared.Network != proxy.SharedNetworkName() || status.Shared.Label != proxy.RouteLabel() || !slices.Equal(status.Shared.OtherContainers, []string{"wiki-1"}) {
		t.Errorf("status shared = %+v", status.Shared)
	}

	for _, path := range []string{"stop", "remove"} {
		rec := apiProxyPost(t, path, nil)
		var answer struct {
			Confirm         string   `json:"confirm"`
			OtherContainers []string `json:"otherContainers"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &answer)
		if rec.Code != http.StatusConflict || answer.Confirm != "otherContainers" || !slices.Equal(answer.OtherContainers, []string{"wiki-1"}) {
			t.Errorf("%s without force: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	if !proxy.ProxyConfigured() {
		t.Fatal("the proxy went without force")
	}
	if rec := apiProxyPost(t, "remove", map[string]any{"force": true}); rec.Code != http.StatusOK {
		t.Fatalf("remove with force: %d %s", rec.Code, rec.Body.String())
	}
	if proxy.ProxyConfigured() {
		t.Error("remove with force left the proxy")
	}
}

// An unsupported change of the type is a 400 naming the removal.
func TestConfigureProxyRefusesUnsupportedSwitch(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	port := apiFreePort(t)
	if rec := apiProxyPost(t, "configure", map[string]any{"proxyType": "apache", "httpPort": port, "sslType": "none"}); rec.Code != http.StatusOK {
		t.Fatalf("configure: %d %s", rec.Code, rec.Body.String())
	}
	rec := apiProxyPost(t, "configure", map[string]any{"proxyType": "nginx", "httpPort": port, "sslType": "none"})
	if rec.Code != http.StatusBadRequest || !bytes.Contains(rec.Body.Bytes(), []byte("proxy remove")) {
		t.Errorf("apache -> nginx: %d %s", rec.Code, rec.Body.String())
	}
}
