package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// TestAPIOriginGuard: only the dashboard's own origin (the Host the request
// was sent to) may call the API from a browser. Before, any localhost port
// passed, so a page on another local port (an ELN, Dozzle, a dev server)
// could drive the dashboard, and SameSite cookies don't separate ports.
func TestAPIOriginGuard(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()
	do := func(method, host, origin string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, "/api/instances", nil)
		req.Host = host
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec
	}

	cases := []struct {
		host, origin string
		want         int
	}{
		{"localhost:24366", "http://localhost:24366", http.StatusOK},
		{"127.0.0.1:24366", "http://127.0.0.1:24366", http.StatusOK},
		{"[::1]:24366", "http://[::1]:24366", http.StatusOK},
		{"LOCALHOST:24366", "http://localhost:24366", http.StatusOK},
		{"localhost:24366", "", http.StatusOK},                             // non-browser client
		{"localhost:24366", "http://localhost:3000", http.StatusForbidden}, // other local port
		{"localhost:24366", "http://127.0.0.1:24366", http.StatusForbidden},
		{"localhost:24366", "http://evil.com", http.StatusForbidden},
		{"localhost:24366", "null", http.StatusForbidden},
		{"localhost:24366", "file://localhost:24366", http.StatusForbidden},
	}
	for _, tc := range cases {
		if rec := do("GET", tc.host, tc.origin); rec.Code != tc.want {
			t.Errorf("GET Host %q Origin %q: status %d, want %d", tc.host, tc.origin, rec.Code, tc.want)
		}
	}

	// no CORS grant, ever
	rec := do("OPTIONS", "localhost:24366", "http://localhost:3000")
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-origin preflight: status %d, want 403", rec.Code)
	}
	if got := rec.Result().Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin %q, want none", got)
	}
	rec = do("GET", "localhost:24366", "http://localhost:24366")
	if got := rec.Result().Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("Access-Control-Allow-Origin %q on a same-origin GET, want none", got)
	}
	for header, want := range map[string]string{
		"X-Frame-Options": "DENY",
		"Referrer-Policy": "no-referrer",
		"Cache-Control":   "no-store",
	} {
		if got := rec.Result().Header.Get(header); got != want {
			t.Errorf("%s: %q, want %q", header, got, want)
		}
	}
}

// TestAPIHostGuard: while bound to loopback, a request must name a loopback
// Host (DNS rebinding: evil.example resolving to 127.0.0.1 is same-origin
// with itself). Any port, since `gui connect` tunnels from another one.
func TestAPIHostGuard(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origBind := bindHost
	t.Cleanup(func() { bindHost = origBind })

	server := NewServer()
	do := func(host string) int {
		req := httptest.NewRequest("GET", "/api/instances", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec.Code
	}

	bindHost = "127.0.0.1"
	for _, host := range []string{"localhost:24366", "127.0.0.1:24366", "[::1]:24366", "localhost:40001", "localhost"} {
		if code := do(host); code != http.StatusOK {
			t.Errorf("loopback bind, Host %q: status %d, want 200", host, code)
		}
	}
	for _, host := range []string{"evil.example:24366", "192.168.1.10:24366", "localhost.evil.example:24366"} {
		if code := do(host); code != http.StatusForbidden {
			t.Errorf("loopback bind, Host %q: status %d, want 403", host, code)
		}
	}

	// bound to all interfaces (explicit --token): any Host
	bindHost = "0.0.0.0"
	if code := do("server.example:24366"); code != http.StatusOK {
		t.Errorf("non-loopback bind, Host server.example: status %d, want 200", code)
	}
}

// TestAPICSRFHeaderGuard: with a token set, a state-changing API request
// needs the dashboard's X-Requested-With header or a Bearer token; a session
// cookie alone isn't enough (a form post or no-cors fetch can't add either),
// and a refused request doesn't count as a failed login.
func TestAPICSRFHeaderGuard(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origAPIToken, origSession := APIToken, currentSessionCookieToken()
	t.Cleanup(func() { APIToken = origAPIToken; sessionCookieToken.Store(origSession) })
	APIToken = "supersecuretoken123"
	sessionCookieToken.Store("session-id-for-test")
	resetAuthFailures("192.0.2.1")

	server := NewServer()
	post := func(path string, set func(*http.Request)) int {
		req := httptest.NewRequest("POST", path, strings.NewReader(`{"token":"wrong"}`))
		req.Header.Set("Content-Type", "application/json")
		set(req)
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		return rec.Code
	}
	cookie := func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "chemorc_session", Value: "session-id-for-test"})
	}

	if code := post("/api/system/credentials/download", cookie); code != http.StatusForbidden {
		t.Errorf("the credentials file with the cookie alone: %d", code)
	}
	get := httptest.NewRequest("GET", "/api/system/credentials/download", nil)
	cookie(get)
	answer := httptest.NewRecorder()
	if server.ServeHTTP(answer, get); strings.HasPrefix(answer.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("a GET answers the credentials file: %d", answer.Code)
	}
	if code := post("/api/instances/testinst/switch", cookie); code != http.StatusForbidden {
		t.Errorf("cookie-only POST: status %d, want 403", code)
	}
	if code := post("/api/auth/exchange", func(*http.Request) {}); code != http.StatusForbidden {
		t.Errorf("header-less exchange: status %d, want 403", code)
	}
	authFailuresLock.Lock()
	_, counted := authFailures["192.0.2.1"]
	authFailuresLock.Unlock()
	if counted {
		t.Error("a request refused by the guard counted as a failed login")
	}
	if code := post("/api/instances/testinst/switch", func(r *http.Request) {
		cookie(r)
		r.Header.Set(core.GUIRequestHeader, core.NameCLI)
	}); code == http.StatusForbidden || code == http.StatusUnauthorized {
		t.Errorf("cookie + %s POST: status %d, want it through", core.GUIRequestHeader, code)
	}
	if code := post("/api/instances/testinst/switch", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer supersecuretoken123")
	}); code == http.StatusForbidden || code == http.StatusUnauthorized {
		t.Errorf("Bearer POST: status %d, want it through", code)
	}
	// reads need no header (downloads open in a new tab, the console is a websocket)
	req := httptest.NewRequest("GET", "/api/instances", nil)
	cookie(req)
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("cookie-only GET: status %d, want 200", rec.Code)
	}
}
