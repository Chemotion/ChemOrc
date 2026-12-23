package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func elnGuardRequest(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	return rec
}

// An instance below ELN 4 may only be upgraded,
// stopped, backed up, listed or removed; everything else answers 412 with
// how to upgrade.
func TestELNGuardRefusesBelowMinimum(t *testing.T) {
	defer apiTestSetup(t)()
	origCommandForCLI := core.CommandForCLI
	t.Cleanup(func() { core.CommandForCLI = origCommandForCLI })
	core.CommandForCLI = "chemOrc"
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-3.1.5")

	for _, r := range [][2]string{
		{"POST", "/api/instances/testinst/start"},
		{"POST", "/api/instances/testinst/restart"},
		{"POST", "/api/instances/testinst/reset"},
		{"POST", "/api/instances/testinst/duplicate"},
		{"POST", "/api/instances/testinst/rollback"},
		{"POST", "/api/instances/testinst/restore/db"},
		{"GET", "/api/instances/testinst/users"},
		{"GET", "/api/instances/testinst/console/ws"},
		{"GET", "/api/instances/testinst/services"},
		{"POST", "/api/instances/testinst/config/env"},
		{"GET", "/api/instances/testinst/address"},
		{"POST", "/api/instances/testinst/address"},
		{"GET", "/api/instances/testinst/patches"},
		{"POST", "/api/instances/testinst/backups/schedule"},
		{"POST", "/api/instances/testinst/backups/retention"},
		{"GET", "/api/instances/testinst/backups/encryption"},
		{"GET", "/api/instances/testinst/backups/location"},
		{"POST", "/api/instances/testinst/backups/folder"},
	} {
		rec := elnGuardRequest(t, r[0], r[1])
		if rec.Code != http.StatusPreconditionFailed {
			t.Errorf("%s %s: status %d, want 412", r[0], r[1], rec.Code)
			continue
		}
		var body map[string]string
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		if !strings.Contains(body["error"], "instance upgrade -i testinst") || body["status"] != "upgrade-required" {
			t.Errorf("%s %s: body %v doesn't say how to upgrade", r[0], r[1], body)
		}
	}
	if apiTestRunningState {
		t.Error("a refused request started the instance")
	}

	for _, r := range [][2]string{
		{"GET", "/api/instances/testinst"},
		{"POST", "/api/instances/testinst/stop"},
		{"POST", "/api/instances/testinst/parcel/upgrade"},
		{"GET", "/api/instances/testinst/backups"},
		{"GET", "/api/instances/testinst/backups/retention"},
		{"GET", "/api/instances/testinst/backups/folder"},
		{"GET", "/api/instances/testinst/logs"},
	} {
		if rec := elnGuardRequest(t, r[0], r[1]); rec.Code == http.StatusPreconditionFailed {
			t.Errorf("%s %s refused on an ELN 3.1.5 instance: %s", r[0], r[1], rec.Body.String())
		}
	}

	// The status says why, so the dashboard can show it.
	var status map[string]string
	_ = json.Unmarshal(elnGuardRequest(t, "GET", "/api/instances/testinst").Body.Bytes(), &status)
	if status["elnVersion"] != "3.1.5" || !strings.Contains(status["upgradeRequired"], "instance upgrade") {
		t.Errorf("GET instance = %v, want elnVersion 3.1.5 and upgradeRequired", status)
	}
}

// Upgrade is allowed: it gets past the guard to its own checks.
func TestELNGuardAllowsUpgrade(t *testing.T) {
	defer apiTestSetup(t)()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-3.1.5")
	apiTestRunningState = true // an upgrade that doesn't stop it refuses a running instance
	req := httptest.NewRequest("POST", "/api/instances/testinst/upgrade", strings.NewReader(`{"action":"upgrade-only"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code == http.StatusPreconditionFailed || !strings.Contains(rec.Body.String(), "shut down") {
		t.Errorf("upgrade: %d %s, want past the guard (refused as running)", rec.Code, rec.Body.String())
	}
}

// Supported and unreadable versions pass.
func TestELNGuardAllowsSupportedAndUnknown(t *testing.T) {
	for _, image := range []string{"complat/chemotion:eln-4.0.2", "my/eln:custom"} {
		t.Run(image, func(t *testing.T) {
			defer apiTestSetup(t)()
			core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), image)
			if rec := elnGuardRequest(t, "POST", "/api/instances/testinst/start"); rec.Code != http.StatusOK {
				t.Errorf("start: %d %s", rec.Code, rec.Body.String())
			}
			var status map[string]string
			_ = json.Unmarshal(elnGuardRequest(t, "GET", "/api/instances/testinst").Body.Bytes(), &status)
			if status["upgradeRequired"] != "" {
				t.Errorf("upgradeRequired = %q", status["upgradeRequired"])
			}
		})
	}
}

func TestInstanceRequest(t *testing.T) {
	for path, want := range map[string][3]string{
		"/api/instances/a":               {"a", "", "true"},
		"/api/instances/a/":              {"a", "", "true"},
		"/api/instances/a/backups/prune": {"a", "backups/prune", "true"},
		"/api/instances/my%20x/stop":     {"my x", "stop", "true"},
		"/api/instances":                 {"", "", "false"},
		"/api/instances/":                {"", "", "false"},
		"/api/system/info":               {"", "", "false"},
		"/api/instancesX/a/start":        {"", "", "false"},
	} {
		name, rest, ok := instanceRequest(path)
		if name != want[0] || rest != want[1] || map[bool]string{true: "true", false: "false"}[ok] != want[2] {
			t.Errorf("instanceRequest(%q) = %q, %q, %v; want %v", path, name, rest, ok, want)
		}
	}
}
