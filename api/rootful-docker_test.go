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

func rootfulEngine(t *testing.T, info string) {
	t.Helper()
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		if len(args) == 0 || args[0] != "info" {
			t.Errorf("unexpected docker %v", args)
		}
		return []byte(info), nil
	}
}

func rootfulPost(t *testing.T, server http.Handler, accepted string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/system/rootful-docker", strings.NewReader(accepted))
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	var body map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &body)
	return rr.Code, body
}

// The dashboard's toggle: the state of a rootful Docker, accepting the risk,
// and taking it back, which refuses requests that change something.
func TestRootfulDockerToggle(t *testing.T) {
	defer apiTestSetup(t)()
	rootfulEngine(t, "Ubuntu [name=apparmor name=seccomp,profile=builtin]")
	server := NewServer()

	code, body := telemetryRequest(t, server, "GET", "/api/system/rootful-docker")
	if code != http.StatusOK || body["rootful"] != true || body["accepted"] != false || body["warning"] != "" || body["guideUrl"] != core.RootlessGuideURL {
		t.Fatalf("GET: %d %v", code, body)
	}
	if code, _ := rootfulPost(t, server, `{}`); code != http.StatusBadRequest {
		t.Errorf("a body without the answer: %d", code)
	}
	code, body = rootfulPost(t, server, `{"accepted": true}`)
	if code != http.StatusOK || body["accepted"] != true || !core.RootfulDockerAccepted() || !strings.Contains(body["warning"].(string), core.RootlessGuideURL) {
		t.Fatalf("accept: %d %v", code, body)
	}

	// taken back: a request that changes something is refused, the toggle and reads are not
	code, body = rootfulPost(t, server, `{"accepted": false}`)
	if code != http.StatusOK || body["accepted"] != false || core.RootfulDockerAccepted() {
		t.Fatalf("take back: %d %v", code, body)
	}
	code, body = telemetryRequest(t, server, "POST", "/api/system/telemetry/disable")
	if code != http.StatusPreconditionFailed || !strings.Contains(body["error"].(string), "--accept-rootful-docker") {
		t.Errorf("a change on a rootful Docker without acceptance: %d %v", code, body)
	}
	if code, _ := telemetryRequest(t, server, "GET", "/api/system/rootful-docker"); code != http.StatusOK {
		t.Errorf("a read was refused: %d", code)
	}
	if code, _ := rootfulPost(t, server, `{"accepted": true}`); code != http.StatusOK {
		t.Errorf("the toggle was refused: %d", code)
	}
}

// A rootless engine, or Docker Desktop, shows no warning and refuses nothing,
// even where the stored answer is no.
func TestRootfulDockerRootlessIsSilent(t *testing.T) {
	defer apiTestSetup(t)()
	rootfulEngine(t, "Ubuntu [name=seccomp,profile=builtin name=rootless]")
	server := NewServer()
	if code, body := rootfulPost(t, server, `{"accepted": false}`); code != http.StatusOK || body["rootful"] != false || body["warning"] != "" {
		t.Fatalf("%d %v", code, body)
	}
	if code, _ := telemetryRequest(t, server, "POST", "/api/system/telemetry/disable"); code == http.StatusPreconditionFailed {
		t.Errorf("a rootless engine refused a change")
	}
}
