package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/config"
)

func TestAPIInstances(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Test GET /api/instances
	req := httptest.NewRequest("GET", "/api/instances", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	var list []string
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0] != "testinst" {
		t.Errorf("Expected ['testinst'], got %v", list)
	}

	// Test GET /api/instances/testinst
	req = httptest.NewRequest("GET", "/api/instances/testinst", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}
	// the backup freshness, as `instance check status` says it
	var status struct {
		BackupFreshness *backup.Freshness `json:"backupFreshness"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil || status.BackupFreshness == nil ||
		status.BackupFreshness.Instance != "testinst" || status.BackupFreshness.Limit != "7 days" {
		t.Errorf("backupFreshness: %+v (%v) in %s", status.BackupFreshness, err, rec.Body.String())
	}
}

func TestAPIInstanceControl(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	// Stop instance (should change status)
	req := httptest.NewRequest("POST", "/api/instances/testinst/stop", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// Start instance
	req = httptest.NewRequest("POST", "/api/instances/testinst/start", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Errorf("Expected status 200, got %d", rec.Code)
	}

	// An upgrade that doesn't stop the instance ("upgrade-only") refuses a
	// running one with BadRequest (400) and doesn't crash; "all" stops it.
	apiTestRunningState = true
	bodyBytes, _ := json.Marshal(map[string]string{"use": "embedded", "action": "upgrade-only"})
	req = httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(bodyBytes))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("Expected status 400 when upgrading running instance, got %d", rec.Code)
	}
}

// The upgrade response carries the API-client warning when the
// upgrade crosses into ELN 4, computed before the instance changes.
func TestAPIUpgradeWarnsWhenCrossingIntoELN4(t *testing.T) {
	for image, wantWarning := range map[string]bool{
		"complat/chemotion:eln-3.1.5": true,
		"complat/chemotion:eln-4.0.1": false,
	} {
		t.Run(image, func(t *testing.T) {
			teardown := apiTestSetup(t)
			defer teardown()
			core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), image)
			origFS := config.DefaultConfigsFS
			defer func() { config.DefaultConfigsFS = origFS }()
			config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{
				Data: []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n"),
			}}
			server := NewServer()
			body, _ := json.Marshal(map[string]string{"use": "embedded", "action": "pull-only"})
			req := httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
			}
			var resp map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}
			warning, _ := resp["warning"].(string)
			if (warning != "") != wantWarning || (wantWarning && !strings.Contains(warning, core.ChemotionApiURL)) {
				t.Errorf("warning = %q, want a ChemotionApi warning: %v", warning, wantWarning)
			}
		})
	}
}

// An unreadable status (docker ps failed: "unknown") is not a shut-down
// instance; the upgrade is refused before anything is taken down.
func TestAPIUpgradeRefusesUnknownStatus(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	stubbed := core.ExecCommandDir
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ps" {
			return nil, os.ErrNotExist
		}
		return stubbed(dir, stdin, name, args...)
	}
	if status := core.InstanceStatus("testinst"); status != "unknown" {
		t.Fatalf("setup: status = %q, want unknown", status)
	}
	var destructive []string
	core.CallVirtualizer = func(args []string) error {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "down") || strings.Contains(joined, "volume rm") {
			destructive = append(destructive, joined)
		}
		return nil
	}
	body, _ := json.Marshal(map[string]string{"use": "embedded", "action": "upgrade-only"})
	req := httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status %d (%s), want 400 for an instance whose status is unknown", rec.Code, rec.Body.String())
	}
	if len(destructive) > 0 {
		t.Errorf("ran %v on an instance whose status is unknown", destructive)
	}
	// "all" stops the instance itself, so it isn't refused up front; the
	// upgrade still refuses while the status stays unknown, before anything
	// destructive runs.
	body, _ = json.Marshal(map[string]any{"use": "embedded", "action": "all", "noBackup": true})
	req = httptest.NewRequest("POST", "/api/instances/testinst/upgrade", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code == http.StatusOK || len(destructive) > 0 {
		t.Errorf("all on an unknown status: %d (%s), destructive %v", rec.Code, rec.Body.String(), destructive)
	}
}

// An address that is none is refused as a bad request, with a port too.
func TestCreateRefusesAnInvalidAddress(t *testing.T) {
	defer apiTestSetup(t)()
	for _, address := range []string{"not-a-url", "ftp://bad"} {
		for _, port := range []string{"0", "4002"} {
			rec := doRequest(t, "POST", "/api/instances", `{"name":"fresh","address":"`+address+`","port":`+port+`}`)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "address is invalid") {
				t.Errorf("%s with port %s: %d %s", address, port, rec.Code, rec.Body)
			}
		}
	}
}
