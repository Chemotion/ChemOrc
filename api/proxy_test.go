package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// TestHandleConfigureProxyRejectsPortCollision is the regression test for the
// API's port-availability check, which matches the CLI's interactive port
// prompt (cli/prompt.go's portValidate): a port collision entered through the
// dashboard must be refused. Binds a real listener on a
// free port, then asks the API to configure the proxy on that exact port.
func TestHandleConfigureProxyRejectsPortCollision(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind a test listener: %v", err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	server := NewServer()

	body, _ := json.Marshal(map[string]any{
		"proxyType": "nginx",
		"httpPort":  busyPort,
		"httpsPort": 0,
		"ssl":       false,
	})
	req := httptest.NewRequest("POST", "/api/system/proxy/configure", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for a colliding port, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

// TestHandleConfigureDozzleRejectsPortCollision mirrors the proxy test above
// for Dozzle's own configure endpoint.
func TestHandleConfigureDozzleRejectsPortCollision(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to bind a test listener: %v", err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	server := NewServer()

	body, _ := json.Marshal(map[string]any{
		"port":         busyPort,
		"scopeChemOrc": true,
	})
	req := httptest.NewRequest("POST", "/api/system/dozzle/configure", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for a colliding port, got %d. Body: %s", rec.Code, rec.Body.String())
	}
}

// The dashboard's Dozzle form starts from the server's default port, not
// one of its own (9999, against the CLI's 8090).
func TestHandleGetDozzleStatusReportsDefaultPort(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/dozzle/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		DefaultPort int `json:"defaultPort"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.DefaultPort != core.DozzleDefaultPort {
		t.Errorf("defaultPort %d, want %d", got.DefaultPort, core.DozzleDefaultPort)
	}
}

// The dashboard hides Shibboleth when air-gapped, as the CLI does; it
// learns the state from the proxy status.
func TestHandleGetProxyStatusReportsAirgap(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	for _, airgapped := range []bool{false, true} {
		core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), airgapped)
		rec := httptest.NewRecorder()
		NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/proxy/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var got struct {
			Airgapped *bool `json:"airgapped"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Airgapped == nil || *got.Airgapped != airgapped {
			t.Errorf("airgapped %v, want %v", got.Airgapped, airgapped)
		}
	}
}

// apiFreePort returns a TCP port nothing listens on right now.
func apiFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// After a proxy configure the CLI names the instances whose PUBLIC_URL now
// is the proxy's (proxy.ProxiedInstances), as running ones need a restart;
// the configure endpoint returns the same list for the dashboard to say so.
// testinst is on localhost, which the proxy can't serve by host name.
func TestHandleConfigureProxyListsProxiedInstances(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "name"), "web-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "port"), 4100)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "web", "accessAddress"), "http://chemotion1.example.org:4100")
	for _, dir := range []string{"web-123", "testinst-12345"} {
		instDir := core.JoinPath(core.WorkDir, core.InstancesWord, dir)
		if err := core.MkdirAllDefault(instDir); err != nil {
			t.Fatal(err)
		}
		if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n")); err != nil {
			t.Fatal(err)
		}
	}

	body, _ := json.Marshal(map[string]any{"proxyType": "nginx", "httpPort": apiFreePort(t), "sslType": "none"})
	req := httptest.NewRequest("POST", "/api/system/proxy/configure", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var got struct {
		ProxiedInstances []string `json:"proxiedInstances"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.ProxiedInstances) != 1 || got.ProxiedInstances[0] != "web" {
		t.Errorf("proxiedInstances %v, want [web]", got.ProxiedInstances)
	}
}

// The dashboard's "Open Dozzle" link points at the port the status reports:
// the one in Dozzle's compose file, 0 while Dozzle isn't configured.
func TestHandleGetDozzleStatusReportsThePort(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	get := func() int {
		rec := httptest.NewRecorder()
		NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/dozzle/status", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var got struct {
			Port int `json:"port"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got.Port
	}
	if port := get(); port != 0 {
		t.Errorf("port %d before Dozzle is configured, want 0", port)
	}
	compose := core.DozzleCompanion.ComposePath()
	if err := os.MkdirAll(filepath.Dir(compose), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(compose, []byte("services:\n  dozzle:\n    ports:\n      - \"8123:8080\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if port := get(); port != 8123 {
		t.Errorf("port %d, want 8123", port)
	}
}

// Configuring the running proxy again takes the ports it holds itself, and
// starts it again with the new settings; the status gives the form what is
// configured.
func TestReconfigureTheRunningProxy(t *testing.T) {
	t.Cleanup(apiTestSetup(t))
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	own := ln.Addr().(*net.TCPAddr).Port
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: own, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}

	body := fmt.Sprintf(`{"proxyType":"traefik","httpPort":%d,"httpsPort":443,"sslType":"none"}`, own)
	fakeToolStatus(t, "")
	if code, answer := postTool(t, "/api/system/proxy/configure", body); code != http.StatusBadRequest {
		t.Errorf("the port of another program, with the proxy stopped: %d %s", code, answer)
	}
	calls := fakeToolStatus(t, "Up 5 minutes")
	code, answer := postTool(t, "/api/system/proxy/configure", body)
	if code != http.StatusOK || !strings.Contains(answer, `"restarted":true`) {
		t.Fatalf("%d %s", code, answer)
	}
	if !slices.ContainsFunc(*calls, func(c string) bool { return strings.HasPrefix(c, "compose up") }) {
		t.Errorf("the proxy was not started again: %v", *calls)
	}

	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/proxy/status", nil))
	var got struct {
		Configured map[string]any `json:"configured"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Configured["proxyType"] != "traefik" || got.Configured["httpPort"] != float64(own) || got.Configured["sslType"] != "none" {
		t.Errorf("configured %v", got.Configured)
	}
}
