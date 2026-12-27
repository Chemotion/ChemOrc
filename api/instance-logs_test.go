package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestLogs(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	origExecCommandDir := core.ExecCommandDir
	defer func() { core.ExecCommandDir = origExecCommandDir }()

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "ps -a") || strings.Contains(command, "Names") {
			return []byte("eln\te1\nworker\tw1\n"), nil
		}
		if strings.Contains(command, "logs") {
			if strings.HasSuffix(command, " e1") {
				return []byte("eln container log content"), nil
			}
			if strings.HasSuffix(command, " w1") {
				return []byte("worker container log content"), nil
			}
		}
		return []byte(""), nil
	}

	// Create instances directory and instance directory structure
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	// 1. Test GET /api/instances/testinst/logs?service=eln
	req := httptest.NewRequest("GET", "/api/instances/testinst/logs?service=eln", nil)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	var res map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("failed to parse response: %v", err)
	}
	if res["logs"] != "eln container log content" {
		t.Errorf("Expected eln logs, got %q", res["logs"])
	}

	// 2. Test GET /api/instances/testinst/logs/dump
	logDir := core.JoinPath(instDir, "shared", "log")
	if err := core.MkdirAllDefault(logDir); err != nil {
		t.Fatalf("failed to create shared/log dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(logDir, "init.log"), []byte("init log content")); err != nil {
		t.Fatalf("failed to write init.log: %v", err)
	}

	req = httptest.NewRequest("GET", "/api/instances/testinst/logs/dump", nil)
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d. Body: %s", rec.Code, rec.Body.String())
	}
	contentType := rec.Header().Get("Content-Disposition")
	if !strings.Contains(contentType, "attachment; filename=logs-testinst-") {
		t.Errorf("Expected attachment header, got %q", contentType)
	}
}

// A dry run makes no log dump and says so, instead of a 404 for the file it
// never made.
func TestLogsDumpUnderDryRun(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	if err := core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst/logs/dump?dry-run=true", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "[DRY-RUN] would dump the logs of testinst") {
		t.Errorf("dry-run dump: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Content-Disposition") != "" {
		t.Error("a dry run sent a file")
	}
}
