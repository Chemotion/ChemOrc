package api

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// toolProxyTestSetup serves the dashboard on a real listener (streams need
// one) with a token and a session, and points Dozzle and Traefik at the
// given fake upstreams (nil: the real lookup). It returns the dashboard's
// base URL.
func toolProxyTestSetup(t *testing.T, dozzle, traefik *httptest.Server) string {
	t.Helper()
	teardown := apiTestSetup(t)
	t.Cleanup(teardown)
	origAPIToken, origSession := APIToken, currentSessionCookieToken()
	origDozzle, origTraefik := dozzleUpstream, traefikUpstream
	t.Cleanup(func() {
		APIToken = origAPIToken
		sessionCookieToken.Store(origSession)
		dozzleUpstream, traefikUpstream = origDozzle, origTraefik
	})
	APIToken = "supersecuretoken123"
	sessionCookieToken.Store("session-id-for-test")
	resetAuthFailures("127.0.0.1")
	if dozzle != nil {
		port := dozzle.Listener.Addr().(*net.TCPAddr).Port
		dozzleUpstream = func() (int, int, string) { return port, 0, "" }
	}
	if traefik != nil {
		port := traefik.Listener.Addr().(*net.TCPAddr).Port
		traefikUpstream = func() (int, int, string) { return port, 0, "" }
	}
	srv := httptest.NewServer(NewServer())
	t.Cleanup(srv.Close)
	return srv.URL
}

// noRedirect is a client that shows redirects instead of following them.
var noRedirect = &http.Client{
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	Timeout:       10 * time.Second,
}

func toolGet(t *testing.T, url string, withSession bool, set ...func(*http.Request)) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest("GET", url, nil)
	if withSession {
		req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-id-for-test"})
	}
	for _, f := range set {
		f(req)
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	return res, string(body)
}

// Without the dashboard's session, the tools answer 401 with a page that
// leads to the dashboard's sign-in, and the tool is never reached. A stale
// cookie doesn't count as a failed login (a tool's page keeps retrying);
// a wrong token does.
func TestToolProxyNeedsTheDashboardSession(t *testing.T) {
	reached := false
	dozzle := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer dozzle.Close()
	base := toolProxyTestSetup(t, dozzle, dozzle)

	for _, path := range []string{"/dozzle/", "/dozzle/api/events/stream", "/traefik/api/overview"} {
		res, body := toolGet(t, base+path, false)
		if res.StatusCode != http.StatusUnauthorized || !strings.Contains(body, `href="/"`) {
			t.Errorf("%s without a session: %d %q, want 401 with a link to the dashboard", path, res.StatusCode, body)
		}
		res, _ = toolGet(t, base+path, false, func(r *http.Request) {
			r.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "stale"})
		})
		if res.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s with a stale cookie: %d, want 401", path, res.StatusCode)
		}
	}
	if reached {
		t.Error("an unauthenticated request reached the tool")
	}
	authFailuresLock.Lock()
	_, counted := authFailures["127.0.0.1"]
	authFailuresLock.Unlock()
	if counted {
		t.Error("requests without a token counted as failed logins")
	}
	if res, _ := toolGet(t, base+"/dozzle/?token=wrong", false); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("wrong token: %d, want 401", res.StatusCode)
	}
	authFailuresLock.Lock()
	_, counted = authFailures["127.0.0.1"]
	authFailuresLock.Unlock()
	if !counted {
		t.Error("a wrong token did not count as a failed login")
	}
}

// Dozzle serves under the prefix itself: the path goes upstream unchanged,
// without the dashboard's credentials, with the browser's Host.
func TestToolProxyForwardsToDozzleWithoutCredentials(t *testing.T) {
	var got *http.Request
	dozzle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Clone(r.Context())
		w.Header().Set("Set-Cookie", sessionCookieName+"=from-dozzle; Path=/")
		w.Header().Add("Set-Cookie", "dozzle_pref=1; Path=/dozzle")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, `{"error":"dozzle's own"}`)
	}))
	defer dozzle.Close()
	base := toolProxyTestSetup(t, dozzle, nil)

	res, body := toolGet(t, base+"/dozzle/api/hosts/x/logs?stdout=1&token=supersecuretoken123", true, func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: "dozzle_pref", Value: "1"})
		r.Header.Set("Authorization", "Bearer supersecuretoken123")
	})
	if res.StatusCode != http.StatusTeapot || body != `{"error":"dozzle's own"}` {
		t.Errorf("response %d %q: want Dozzle's status and body untouched (no ref added)", res.StatusCode, body)
	}
	if got == nil {
		t.Fatal("Dozzle was not reached")
	}
	if got.URL.Path != "/dozzle/api/hosts/x/logs" || got.URL.RawQuery != "stdout=1" {
		t.Errorf("upstream got %s?%s, want /dozzle/api/hosts/x/logs?stdout=1", got.URL.Path, got.URL.RawQuery)
	}
	if got.Header.Get("Authorization") != "" {
		t.Error("the Authorization header went upstream")
	}
	if _, err := got.Cookie(sessionCookieName); err == nil {
		t.Error("the session cookie went upstream")
	}
	if c, err := got.Cookie("dozzle_pref"); err != nil || c.Value != "1" {
		t.Error("Dozzle's own cookie was not passed on")
	}
	if want := strings.TrimPrefix(base, "http://"); got.Host != want {
		t.Errorf("upstream Host %q, want the browser's %q", got.Host, want)
	}
	for _, c := range res.Cookies() {
		if c.Name == sessionCookieName {
			t.Error("Dozzle's response set the dashboard's session cookie")
		}
	}
	if len(res.Cookies()) != 1 {
		t.Errorf("cookies %v, want Dozzle's own", res.Cookies())
	}

	// the bare prefix goes to the start page, without the query
	res, _ = toolGet(t, base+"/dozzle?token=supersecuretoken123", true)
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/dozzle/" {
		t.Errorf("/dozzle: %d to %q, want 302 to /dozzle/", res.StatusCode, res.Header.Get("Location"))
	}
}

// Traefik's dashboard knows no prefix: it is taken off (and named in
// X-Forwarded-Prefix), put back in front of its redirects, and the
// dashboard page is told the API's path under the prefix.
func TestToolProxyStripsThePrefixForTraefik(t *testing.T) {
	var paths []string
	var prefixes []string
	var mu sync.Mutex
	traefik := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		prefixes = append(prefixes, r.Header.Get("X-Forwarded-Prefix"))
		mu.Unlock()
		switch r.URL.Path {
		case "/dashboard/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, "<html><head><script>\n      window.APIUrl = \"\\/api\\/\"\n    </script></head></html>")
		case "/dashboard":
			http.Redirect(w, r, "/dashboard/", http.StatusFound)
		default:
			_, _ = io.WriteString(w, `{"http":{}}`)
		}
	}))
	defer traefik.Close()
	base := toolProxyTestSetup(t, nil, traefik)

	res, _ := toolGet(t, base+"/traefik/", true)
	if res.StatusCode != http.StatusFound || res.Header.Get("Location") != "/traefik/dashboard/" {
		t.Errorf("/traefik/: %d to %q, want 302 to /traefik/dashboard/", res.StatusCode, res.Header.Get("Location"))
	}
	res, body := toolGet(t, base+"/traefik/dashboard/", true)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, `window.APIUrl = "/traefik/api/"`) || strings.Contains(body, `\/api\/`) {
		t.Errorf("dashboard page %d %q: want the API under /traefik", res.StatusCode, body)
	}
	if res.ContentLength != int64(len(body)) {
		t.Errorf("Content-Length %d for a body of %d", res.ContentLength, len(body))
	}
	res, _ = toolGet(t, base+"/traefik/dashboard", true)
	if res.Header.Get("Location") != "/traefik/dashboard/" {
		t.Errorf("Traefik's redirect went to %q, want /traefik/dashboard/", res.Header.Get("Location"))
	}
	res, body = toolGet(t, base+"/traefik/api/overview", true)
	if res.StatusCode != http.StatusOK || body != `{"http":{}}` {
		t.Errorf("API: %d %q", res.StatusCode, body)
	}
	mu.Lock()
	defer mu.Unlock()
	if want := []string{"/dashboard/", "/dashboard", "/api/overview"}; strings.Join(paths, " ") != strings.Join(want, " ") {
		t.Errorf("upstream paths %v, want %v", paths, want)
	}
	for _, p := range prefixes {
		if p != core.TraefikDashboardBasePath {
			t.Errorf("X-Forwarded-Prefix %q, want %q", p, core.TraefikDashboardBasePath)
		}
	}
}

// A log stream (server-sent events) arrives event by event: each event is
// read here before the tool sends the next one.
func TestToolProxyPassesStreamsThroughIncrementally(t *testing.T) {
	next := make(chan struct{})
	dozzle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		flusher := w.(http.Flusher)
		for i := 1; i <= 3; i++ {
			fmt.Fprintf(w, "data: event %d\n\n", i)
			flusher.Flush()
			select {
			case <-next:
			case <-r.Context().Done():
				return
			case <-time.After(5 * time.Second):
				return
			}
		}
	}))
	defer dozzle.Close()
	base := toolProxyTestSetup(t, dozzle, nil)

	req, _ := http.NewRequest("GET", base+"/dozzle/api/events/stream", nil)
	req.Header.Set("Accept", "text/event-stream")
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: "session-id-for-test"})
	res, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("stream: %d %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			if sc.Text() != "" {
				lines <- sc.Text()
			}
		}
		close(lines)
	}()
	for i := 1; i <= 3; i++ {
		select {
		case line := <-lines:
			if want := fmt.Sprintf("data: event %d", i); line != want {
				t.Fatalf("got %q, want %q", line, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("event %d did not arrive before the next one was sent: the stream is buffered", i)
		}
		next <- struct{}{}
	}
}

// A WebSocket (Dozzle's shell) is passed through as an upgraded connection.
func TestToolProxyPassesWebSocketUpgrades(t *testing.T) {
	dozzle := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "websocket" {
			http.Error(w, "no upgrade", http.StatusBadRequest)
			return
		}
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
		line, _ := rw.ReadString('\n')
		_, _ = rw.WriteString("echo " + line)
		_ = rw.Flush()
	}))
	defer dozzle.Close()
	base := toolProxyTestSetup(t, dozzle, nil)

	conn, err := net.Dial("tcp", strings.TrimPrefix(base, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(conn, "GET /dozzle/api/hosts/h/containers/c/exec HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nCookie: %s=session-id-for-test\r\n\r\n",
		strings.TrimPrefix(base, "http://"), sessionCookieName)
	br := bufio.NewReader(conn)
	res, err := http.ReadResponse(br, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade: %d, want 101", res.StatusCode)
	}
	fmt.Fprint(conn, "hello\n")
	line, err := br.ReadString('\n')
	if err != nil || line != "echo hello\n" {
		t.Errorf("over the upgraded connection: %q %v", line, err)
	}
}

// A tool that doesn't answer: 502 with a plain message.
func TestToolProxyUpstreamDown(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	base := toolProxyTestSetup(t, gone, gone)
	for _, path := range []string{"/dozzle/", "/traefik/api/overview"} {
		res, body := toolGet(t, base+path, true)
		if res.StatusCode != http.StatusBadGateway || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain") ||
			!strings.Contains(body, "is not answering") {
			t.Errorf("%s with the tool down: %d %q %q, want 502 with a plain message", path, res.StatusCode, res.Header.Get("Content-Type"), body)
		}
	}
}

// Traefik's dashboard without Traefik, and Dozzle unconfigured: a plain 404
// that says why (the real lookups, from the compose files).
func TestToolProxyExplainsAMissingTool(t *testing.T) {
	base := toolProxyTestSetup(t, nil, nil)

	res, body := toolGet(t, base+"/traefik/dashboard/", true)
	if res.StatusCode != http.StatusNotFound || !strings.Contains(body, "No reverse proxy is configured") {
		t.Errorf("no proxy: %d %q", res.StatusCode, body)
	}
	res, body = toolGet(t, base+"/dozzle/", true)
	if res.StatusCode != http.StatusNotFound || !strings.Contains(body, "Dozzle is not configured") {
		t.Errorf("no Dozzle: %d %q", res.StatusCode, body)
	}

	compose := core.ProxyCompanion.ComposePath()
	if err := os.MkdirAll(filepath.Dir(compose), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(compose, []byte("services:\n  nginx:\n    image: nginx\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, body = toolGet(t, base+"/traefik/dashboard/", true)
	if res.StatusCode != http.StatusNotFound || !strings.Contains(body, "The configured reverse proxy is nginx") {
		t.Errorf("nginx: %d %q", res.StatusCode, body)
	}
}

// Only the two prefixes are tools; a lookalike path is not.
func TestProxiedToolFor(t *testing.T) {
	for path, want := range map[string]bool{
		"/dozzle": true, "/dozzle/": true, "/dozzle/api/x": true, "/traefik/": true, "/traefik/api/overview": true,
		"/dozzlex": false, "/traefikfoo/": false, "/api/dozzle": false, "/": false,
	} {
		if got := proxiedToolFor(path) != nil; got != want {
			t.Errorf("proxiedToolFor(%q) = %t, want %t", path, got, want)
		}
	}
}

// The status endpoints name where the dashboard serves the tools: Dozzle's
// path always, Traefik's dashboard only when Traefik is the proxy.
func TestToolPathsInTheStatusEndpoints(t *testing.T) {
	base := toolProxyTestSetup(t, nil, nil)
	_, body := toolGet(t, base+"/api/system/dozzle/status", true)
	if !strings.Contains(body, `"path":"`+core.DozzleBasePath+`/"`) {
		t.Errorf("Dozzle status %s lacks the path", body)
	}
	_, body = toolGet(t, base+"/api/system/proxy/status", true)
	if !strings.Contains(body, `"dashboardPath":""`) || !strings.Contains(body, `"type":""`) {
		t.Errorf("proxy status without a proxy: %s", body)
	}
}
