package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// notAnOperation are the changing routes outside the single-operation gate.
var notAnOperation = []string{
	"POST /api/auth/exchange", "POST /api/auth/login-code", "POST /api/shutdown", "POST /api/system/client-log",
	"POST /api/system/cron-failures/clear", "POST /api/operations/current/cancel-pull", "POST /api/system/known-bad-images/clear",
	"POST /api/system/address-check", "POST /api/system/credentials/acknowledge",
	"POST /api/system/credentials/download",
}

// Every operation has words for the page that waits for it, and no words are
// left of a route that is gone.
func TestEveryOperationHasATitle(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	var routes []string
	for _, r := range NewServer().Routes() {
		route := r.Method + " " + r.Path
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions || !strings.HasPrefix(r.Path, "/api/") || slices.Contains(notAnOperation, route) {
			continue
		}
		routes = append(routes, route)
		if operationTitles[route] == "" {
			t.Errorf("%s has no title in operationTitles", route)
		}
	}
	if len(routes) < 50 {
		t.Fatalf("only %d routes found", len(routes))
	}
	for route := range operationTitles {
		if !slices.Contains(routes, route) {
			t.Errorf("operationTitles names %s, which is no route", route)
		}
	}
}

func TestOperationTitle(t *testing.T) {
	for request, want := range map[string]string{
		"POST /api/instances/main/upgrade":                "Upgrading main",
		"POST /api/instances/main/services/worker/toggle": "Switching worker of main on or off",
		"POST /api/instances/main/backups/verify":         "Checking a backup of main",
		"POST /api/nowhere":                               "POST /api/nowhere",
	} {
		method, path, _ := strings.Cut(request, " ")
		if got := operationTitle(method, path); got != want {
			t.Errorf("%s: %q, want %q", request, got, want)
		}
	}
}

// The page that waits for an operation learns what it is doing.
func TestCurrentOperationShowsItsProgress(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	server := NewServer()
	current := func() map[string]any {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/operations/current", nil))
		var got map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	release, ok := beginTitledOperation("POST /api/system/cleanup/images/remove", "Removing unused images")
	if !ok {
		t.Fatal("the gate is taken")
	}
	core.ProgressCount("Removing image", 3, 12, "some:1")
	got := current()
	if got["title"] != "Removing unused images" || got["step"] != "Removing image some:1" || got["done"] != 3.0 || got["total"] != 12.0 || got["seconds"] != 0.0 {
		t.Errorf("%v", got)
	}
	if lines, ok := got["lines"].([]any); !ok || len(lines) != 0 {
		t.Errorf("lines %v, want an empty list", got["lines"])
	}
	if got["logsHint"] != nil {
		t.Errorf("a hint before there is one: %v", got["logsHint"])
	}
	core.ProgressLogsHint(core.LogsHint{Instance: "main", Service: "eln", DozzlePath: "/dozzle/container/c0ffee"})
	hint, _ := current()["logsHint"].(map[string]any)
	if hint["instance"] != "main" || hint["service"] != "eln" || hint["dozzle"] != "/dozzle/container/c0ffee" || hint["minutes"] != 25.0 {
		t.Errorf("the hint: %v", hint)
	}
	release()
	if got := current(); got["active"] != false || got["title"] != nil {
		t.Errorf("after the end: %v", got)
	}
}
