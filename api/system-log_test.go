package api

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func TestLogEndpointFiltersAndLimits(t *testing.T) {
	defer apiTestSetup(t)()
	line := func(sec, level, msg, run string) string {
		return `{"level":"` + level + `","time":"2026-12-05T10:00:` + sec + `Z","message":"` + msg + `","run":"` + run + `","instance":"main"}` + "\n"
	}
	log := line("00", "info", "one", "r1") + line("01", "warn", "two", "r1") + line("02", "error", "three", "r2")
	_ = os.MkdirAll(core.WorkPath(core.LogFolder), core.LogFolderMode)
	if err := os.WriteFile(core.LogPath(core.LogFilename), []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	server := NewServer()

	code, body := telemetryRequest(t, server, "GET", "/api/system/log?run=r1")
	entries, _ := body["entries"].([]any)
	if code != http.StatusOK || len(entries) != 2 || body["truncated"] != false {
		t.Fatalf("run filter: %d %v", code, body)
	}
	first := entries[0].(map[string]any)
	if first["message"] != "one" || first["level"] != "info" || first["fields"].(map[string]any)["instance"] != "main" {
		t.Errorf("first entry %v", first)
	}
	if text, _ := first["line"].(string); !strings.Contains(text, "INF one") || !strings.Contains(text, "run=r1") {
		t.Errorf("first entry's line %q, want it as the CLI prints it", first["line"])
	}

	_, body = telemetryRequest(t, server, "GET", "/api/system/log?level=warn&limit=1")
	entries, _ = body["entries"].([]any)
	if len(entries) != 1 || entries[0].(map[string]any)["message"] != "three" || body["truncated"] != true {
		t.Errorf("level+limit: %v", body)
	}

	_, body = telemetryRequest(t, server, "GET", "/api/system/log?run=nobody")
	if entries, _ = body["entries"].([]any); len(entries) != 0 || body["count"] != float64(0) {
		t.Errorf("no match: %v", body)
	}
	for _, bad := range []string{"level=loud", "since=yesterday", "limit=0", "limit=many"} {
		if code, _ := telemetryRequest(t, server, "GET", "/api/system/log?"+bad); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", bad, code)
		}
	}
}
