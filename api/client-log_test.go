package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

func postClientReport(t *testing.T, server http.Handler, body string) int {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/system/client-log", strings.NewReader(body))
	req.Header.Set("X-Requested-With", "chemOrc")
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	server.ServeHTTP(rr, req)
	return rr.Code
}

func clientLogSetup(t *testing.T) (http.Handler, *bytes.Buffer) {
	t.Helper()
	teardown := apiTestSetup(t)
	t.Cleanup(teardown)
	var buf bytes.Buffer
	t.Cleanup(core.SetLogWriterForTest(&buf))
	clientReports = &clientLimiter{}
	t.Cleanup(func() { clientReports = &clientLimiter{} })
	return NewServer(), &buf
}

func lastLogLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	for _, text := range slices.Backward(lines) {
		if !strings.Contains(text, `"iface":"dashboard"`) {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("a dashboard log line is not JSON: %v\n%s", err, text)
		}
		return line
	}
	t.Fatalf("no dashboard line in the log:\n%s", buf.String())
	return nil
}

// A report becomes one line with iface "dashboard" (once, not beside the
// server's own), at error for an uncaught error, at warn for a 4xx answer,
// with secrets and query strings gone.
func TestClientReportIsLoggedAsTheDashboard(t *testing.T) {
	server, buf := clientLogSetup(t)

	body := `{"kind":"error","message":"TypeError: x is undefined, token=SECRETfake99","stack":"at f (app.js:1)\nat g","page":"/instances/main?token=PAIRfake98"}`
	if code := postClientReport(t, server, body); code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	line := lastLogLine(t, buf)
	if line["level"] != "error" || line["iface"] != "dashboard" || line["kind"] != "error" || line["req"] == "" || line["page"] != "/instances/main" {
		t.Errorf("line: %v", line)
	}
	if strings.Count(buf.String(), `"iface"`) != strings.Count(buf.String(), "\n") {
		t.Errorf("a line carries iface twice:\n%s", buf.String())
	}
	if raw := buf.String(); strings.Contains(raw, "SECRETfake99") || strings.Contains(raw, "PAIRfake98") {
		t.Errorf("secret reached the log:\n%s", raw)
	}
	if !strings.Contains(line["message"].(string), "TypeError: x is undefined") {
		t.Errorf("message %v", line["message"])
	}

	body = `{"kind":"api","message":"Instance not found","method":"GET","url":"http://localhost:4000/api/instances/gone?token=PAIRfake98","status":404,"ref":"1a2b3c4d/5e6f7a"}`
	postClientReport(t, server, body)
	line = lastLogLine(t, buf)
	if line["level"] != "warn" || line["ref"] != "1a2b3c4d/5e6f7a" || line["path"] != "/api/instances/gone" || line["status"] != float64(404) || line["method"] != "GET" {
		t.Errorf("api line: %v", line)
	}
	if strings.Contains(buf.String(), "PAIRfake98") {
		t.Errorf("the query string reached the log:\n%s", buf.String())
	}

	postClientReport(t, server, `{"kind":"api","message":"boom","method":"POST","url":"/api/instances/main/start","status":500}`)
	if line = lastLogLine(t, buf); line["level"] != "error" {
		t.Errorf("a 500 is an error: %v", line)
	}
}

func TestClientReportIsCappedAndChecked(t *testing.T) {
	server, buf := clientLogSetup(t)
	if code := postClientReport(t, server, `{"kind":"error","message":"`+strings.Repeat("x", core.ClientLogMaxBytes)+`"}`); code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized body: %d", code)
	}
	// within the body cap, the text is still cut
	postClientReport(t, server, `{"kind":"error","message":"`+strings.Repeat("m", core.ClientLogMaxMessage*2)+`","stack":"`+strings.Repeat("s", core.ClientLogMaxStack*2)+`"}`)
	line := lastLogLine(t, buf)
	if n := len([]rune(line["message"].(string))); n > core.ClientLogMaxMessage+len("Dashboard error: ")+1 {
		t.Errorf("message of %d characters", n)
	}
	if n := len([]rune(line["stack"].(string))); n > core.ClientLogMaxStack+1 {
		t.Errorf("stack of %d characters", n)
	}
	before := strings.Count(buf.String(), `"iface":"dashboard"`)
	for _, bad := range []string{`not json`, `{"kind":"other","message":"x"}`, `{}`} {
		if code := postClientReport(t, server, bad); code != http.StatusBadRequest {
			t.Errorf("%q: %d, want 400", bad, code)
		}
	}
	if after := strings.Count(buf.String(), `"iface":"dashboard"`); after != before {
		t.Errorf("a refused report was logged:\n%s", buf.String())
	}
}

func TestClientReportsAreRateLimited(t *testing.T) {
	server, buf := clientLogSetup(t)
	report := `{"kind":"error","message":"loop"}`
	for i := range core.ClientLogRateLimit {
		if code := postClientReport(t, server, report); code != http.StatusOK {
			t.Fatalf("report %d: %d", i, code)
		}
	}
	for range 3 {
		if code := postClientReport(t, server, report); code != http.StatusTooManyRequests {
			t.Fatalf("over the limit: %d", code)
		}
	}
	if n := strings.Count(buf.String(), "Dashboard error: loop"); n != core.ClientLogRateLimit {
		t.Errorf("%d lines logged, want %d", n, core.ClientLogRateLimit)
	}
}

// After the window, the first report says how many were dropped.
func TestClientLimiterCountsWhatItDrops(t *testing.T) {
	l := &clientLimiter{}
	start := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	for range core.ClientLogRateLimit {
		if ok, _ := l.allow(start); !ok {
			t.Fatal("refused within the limit")
		}
	}
	for range 4 {
		if ok, _ := l.allow(start.Add(time.Second)); ok {
			t.Fatal("allowed over the limit")
		}
	}
	ok, dropped := l.allow(start.Add(core.ClientLogRateWindow))
	if !ok || dropped != 4 {
		t.Errorf("after the window: ok %v, dropped %d", ok, dropped)
	}
	if _, again := l.allow(start.Add(core.ClientLogRateWindow)); again != 0 {
		t.Errorf("dropped counted twice: %d", again)
	}
}

// A report is accepted while an operation runs: the gate must not turn it
// into a 409.
func TestClientReportIsNotGated(t *testing.T) {
	server, _ := clientLogSetup(t)
	release, ok := beginOperation("POST /api/instances/main/start", "POST /api/instances/main/start")
	if !ok {
		t.Fatal("could not start an operation")
	}
	defer release()
	if code := postClientReport(t, server, `{"kind":"error","message":"during an operation"}`); code != http.StatusOK {
		t.Errorf("status %d during an operation", code)
	}
}
