package api

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/Chemotion/chemOrc/engine/glances"
	"github.com/Chemotion/chemOrc/engine/goaccess"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// fakeToolStatus makes `docker compose ps` of a tool answer status and
// notes the compose calls.
func fakeToolStatus(t *testing.T, status string) *[]string {
	t.Helper()
	origExec, origDir := core.ExecCommand, core.CallVirtualizerDir
	t.Cleanup(func() { core.ExecCommand, core.CallVirtualizerDir = origExec, origDir })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if joined := strings.Join(args, " "); strings.Contains(joined, "compose") && strings.Contains(joined, " ps") {
			return []byte(status), nil
		}
		return origExec(stdin, name, args...)
	}
	var calls []string
	core.CallVirtualizerDir = func(_ string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	return &calls
}

func postTool(t *testing.T, path, body string) (int, string) {
	t.Helper()
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

// Without a port the first free one is taken, then the one it has is kept;
// without anonymize the addresses stay shortened, or as they were set.
// markProxySetUp makes the reverse proxy count as set up.
func markProxySetUp(t *testing.T) {
	t.Helper()
	path := core.ProxyCompanion.ComposePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Without a reverse proxy the Network Dashboard is not set up: there is no
// log to read. The answer says why.
func TestConfigureGoAccessNeedsAProxy(t *testing.T) {
	t.Cleanup(apiTestSetup(t))
	fakeToolStatus(t, "")
	code, body := postTool(t, "/api/system/goaccess/configure", `{}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "needs a reverse proxy") {
		t.Fatalf("%d %s", code, body)
	}
	if goaccess.Tool.Configured() {
		t.Error("set up without a proxy")
	}
}

func TestConfigureGoAccessKeepsWhatIsNotGiven(t *testing.T) {
	t.Cleanup(apiTestSetup(t))
	calls := fakeToolStatus(t, "")
	markProxySetUp(t)
	if code, body := postTool(t, "/api/system/goaccess/configure", `{}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	port := goaccess.Tool.Port()
	if port < core.GoAccessDefaultPort || !goaccess.Anonymizes() {
		t.Errorf("port %d, anonymize %t", port, goaccess.Anonymizes())
	}
	if code, body := postTool(t, "/api/system/goaccess/configure", `{"anonymize":false}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if code, body := postTool(t, "/api/system/goaccess/configure", `{}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if goaccess.Tool.Port() != port || goaccess.Anonymizes() {
		t.Errorf("port %d, want %d; anonymize %t, want false", goaccess.Tool.Port(), port, goaccess.Anonymizes())
	}
	if len(*calls) != 0 {
		t.Errorf("a stopped tool was started: %v", *calls)
	}

	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/goaccess/status", nil))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got["anonymize"] != false || got["path"] != "/goaccess/" || got["port"] != float64(port) || got["status"] != "Stopped" {
		t.Errorf("status %v", got)
	}
}

// Configuring a running tool applies the settings, also on the port it
// holds itself.
func TestConfigureARunningToolRestartsIt(t *testing.T) {
	t.Cleanup(apiTestSetup(t))
	calls := fakeToolStatus(t, "Up 5 minutes")
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	port := ln.Addr().(*net.TCPAddr).Port
	markProxySetUp(t)
	if err := goaccess.Configure(port, true); err != nil {
		t.Fatal(err)
	}
	if code, body := postTool(t, "/api/system/goaccess/configure", fmt.Sprintf(`{"port":%d,"anonymize":false}`, port)); code != http.StatusOK || !strings.Contains(body, `"restarted":true`) {
		t.Fatalf("%d %s", code, body)
	}
	if len(*calls) != 1 || !strings.Contains((*calls)[0], "--force-recreate") {
		t.Errorf("calls %v", *calls)
	}
}

// The Network Dashboard's page says what is missing until there is
// something to show.
func TestNetworkDashboardPage(t *testing.T) {
	base := toolProxyTestSetup(t, nil, nil)
	page := base + core.GoAccessBasePath + "/"
	if res, body := toolGet(t, page, true); res.StatusCode != http.StatusNotFound || !strings.Contains(body, "not configured") {
		t.Errorf("not configured: %d %q", res.StatusCode, body)
	}
	markProxySetUp(t)
	if err := goaccess.Configure(apiFreePort(t), true); err != nil {
		t.Fatal(err)
	}
	if res, _ := toolGet(t, page, false); res.StatusCode != http.StatusUnauthorized {
		t.Errorf("without the dashboard's session: %d", res.StatusCode)
	}
	fakeToolStatus(t, "")
	if res, body := toolGet(t, page, true); res.StatusCode != http.StatusServiceUnavailable || !strings.Contains(body, "is stopped") {
		t.Errorf("stopped: %d %q", res.StatusCode, body)
	}
	fakeToolStatus(t, "Up 5 minutes")
	if res, body := toolGet(t, page, true); res.StatusCode != http.StatusOK || !strings.Contains(body, "Waiting for a reverse proxy") {
		t.Errorf("no visits: %d %q", res.StatusCode, body)
	}
	if err := os.WriteFile(core.JoinPath(core.ProxyCompanion.Dir(), "logs", "access.log"), []byte("visit\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, body := toolGet(t, page, true); !strings.Contains(body, "is starting") {
		t.Errorf("no page yet: %q", body)
	}
	if err := os.WriteFile(core.JoinPath(core.GoAccessCompanion.Dir(), "report", "index.html"), []byte(`<p>visits</p>{"url": "ws://chemorc.invalid/goaccess/ws"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res, body := toolGet(t, page, true)
	if res.StatusCode != http.StatusOK || !strings.Contains(body, "<p>visits</p>") || !strings.Contains(body, "location.hostname") || !strings.Contains(body, "?key="+goaccessSocketKey()) || !strings.Contains(res.Header.Get("Content-Security-Policy"), "allow-downloads") {
		t.Errorf("page: %d %q", res.StatusCode, body)
	}
	// built from the access log: it runs sandboxed, apart from the dashboard
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox allow-scripts") || strings.Contains(csp, "allow-same-origin") {
		t.Errorf("the page's policy: %q", csp)
	}
	if res, _ := toolGet(t, base+"/goaccess/data/x", true); res.StatusCode != http.StatusNotFound {
		t.Errorf("another path: %d, want 404", res.StatusCode)
	}
}

// Its WebSocket reaches GoAccess with the one Origin that takes, whatever
// the dashboard's address is, and without the dashboard's session; a
// page of another site never gets that far.
func TestNetworkDashboardSocketOrigin(t *testing.T) {
	origins := make(chan string, 2)
	tool := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origins <- r.URL.Path + " " + r.Header.Get("Origin") + r.Header.Get("Cookie") + r.URL.RawQuery
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_ = rw.Flush()
	}))
	defer tool.Close()
	base := toolProxyTestSetup(t, nil, nil)
	orig := goaccessUpstream
	t.Cleanup(func() { goaccessUpstream = orig })
	goaccessUpstream = func() (int, int, string) { return tool.Listener.Addr().(*net.TCPAddr).Port, 0, "" }

	host := strings.TrimPrefix(base, "http://")
	upgradeAt := func(target, origin, cookie string) int {
		conn, err := net.Dial("tcp", host)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
		fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: %s\r\nOrigin: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n%s\r\n", target, host, origin, cookie)
		res, err := http.ReadResponse(bufio.NewReader(conn), nil)
		if err != nil {
			t.Fatal(err)
		}
		return res.StatusCode
	}
	session := "Cookie: " + sessionCookieName + "=session-id-for-test\r\n"
	upgrade := func(origin string) int { return upgradeAt(goaccess.SocketPath, origin, session) }
	if code := upgrade("http://elsewhere.example"); code != http.StatusForbidden {
		t.Errorf("a foreign page: %d, want 403", code)
	}
	if code := upgrade(base); code != http.StatusSwitchingProtocols {
		t.Fatalf("the dashboard's page: %d, want 101", code)
	}
	if got, want := <-origins, goaccess.SocketPath+" "+core.GoAccessOrigin; got != want {
		t.Errorf("the tool got %q, want %q", got, want)
	}
	// the sandboxed page (origin "null", no session) gets in with the key
	// of this run only
	if code := upgradeAt(goaccess.SocketPath, "null", ""); code == http.StatusSwitchingProtocols {
		t.Error("the sandboxed page got in without the key")
	}
	if code := upgradeAt(goaccess.SocketPath+"?key=wrong", "null", ""); code == http.StatusSwitchingProtocols {
		t.Error("a wrong key got in")
	}
	key := goaccessSocketKey()
	if code := upgradeAt(goaccess.SocketPath+"?key="+key, "null", ""); code != http.StatusSwitchingProtocols {
		t.Fatalf("the sandboxed page with its key: %d, want 101", code)
	}
	if got := <-origins; strings.Contains(got, key) {
		t.Errorf("the key reached the tool: %q", got)
	}
	// once the dashboard's token has expired, the key opens nothing either
	issued := tokenIssuedAt
	tokenIssuedAt = time.Now().Add(-2 * TokenTTL)
	if code := upgradeAt(goaccess.SocketPath+"?key="+key, "null", ""); code == http.StatusSwitchingProtocols {
		t.Error("the key worked after the token expired")
	}
	tokenIssuedAt = issued
	// a new token makes a new key
	SetToken(APIToken + "-renewed")
	if goaccessSocketKey() == key {
		t.Error("the key stayed the same with a new token")
	}
	if code := upgradeAt(goaccess.SocketPath+"?key="+key, "null", ""); code == http.StatusSwitchingProtocols {
		t.Error("the old key worked with the new token")
	}
	// the key opens that socket only
	if code := upgradeAt("/dozzle/api/events/stream?key="+goaccessSocketKey(), "null", ""); code == http.StatusSwitchingProtocols {
		t.Error("the key opened another tool")
	}
}

// The System Dashboard answers one host name only, which the dashboard's
// server sends; reads reach it, and the two requests of its page that change
// nothing on the machine.
func TestSystemDashboardOnlyShows(t *testing.T) {
	var got []string
	tool := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.Host+" "+r.URL.Path+" "+r.Header.Get("Cookie"))
	}))
	defer tool.Close()
	base := toolProxyTestSetup(t, nil, nil)
	orig := glancesUpstream
	t.Cleanup(func() { glancesUpstream = orig })
	glancesUpstream = func() (int, int, string) { return tool.Listener.Addr().(*net.TCPAddr).Port, 0, "" }

	if res, body := toolGet(t, base+"/glances/api/4/mem", true); res.StatusCode != http.StatusOK {
		t.Fatalf("%d %s", res.StatusCode, body)
	}
	want := []string{"GET " + core.ToolHost + " /glances/api/4/mem "}
	for _, path := range []string{"events/clear/all", "events/clear/warning", "processes/extended/4711", "processes/extended/disable"} {
		res, body := toolGet(t, base+"/glances/api/4/"+path, true, func(r *http.Request) { r.Method = http.MethodPost })
		if res.StatusCode != http.StatusOK {
			t.Errorf("POST %s: %d %s", path, res.StatusCode, body)
		}
		want = append(want, "POST "+core.ToolHost+" /glances/api/4/"+path+" ")
	}
	for _, no := range []string{"POST token", "POST processes/extended/1/kill", "POST processes/4711", "DELETE events/clear/all", "PUT processes/extended/4711"} {
		method, path, _ := strings.Cut(no, " ")
		if res, _ := toolGet(t, base+"/glances/api/4/"+path, true, func(r *http.Request) { r.Method = method }); res.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d, want 405", no, res.StatusCode)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the tool got %q, want %q", got, want)
	}
}

// A tool is never given the port of another tool, and the proxy never the
// port of a tool; nothing is written when it is refused.
func TestToolsAndProxyKeepTheirPortsApart(t *testing.T) {
	t.Cleanup(apiTestSetup(t))
	fakeToolStatus(t, "")
	if code, body := postTool(t, "/api/system/glances/configure", `{}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	taken := glances.Tool.Port()
	if code, _ := postTool(t, "/api/system/dozzle/configure", fmt.Sprintf(`{"port":%d}`, taken)); code != http.StatusBadRequest {
		t.Errorf("another tool's port: %d, want 400", code)
	}
	if dozzle.Tool.Configured() {
		t.Error("Dozzle was configured for another tool's port")
	}
	if code, _ := postTool(t, "/api/system/proxy/configure", fmt.Sprintf(`{"proxyType":"nginx","httpPort":%d}`, taken)); code != http.StatusBadRequest {
		t.Errorf("a tool's port for the proxy: %d, want 400", code)
	}
	if proxy.ProxyConfigured() {
		t.Error("the proxy was configured for a tool's port")
	}
}

// Traefik's dashboard port: refused when it is a tool's, kept in the proxy's
// settings, read back by the status, and never offered to a tool.
func TestTraefikDashboardPortThroughTheAPI(t *testing.T) {
	t.Cleanup(apiTestSetup(t))
	coretest.AllPortsFree(t) // the proxy's ports are named; the machine may use them
	fakeToolStatus(t, "")
	if code, body := postTool(t, "/api/system/glances/configure", `{}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if code, _ := postTool(t, "/api/system/proxy/configure", fmt.Sprintf(`{"proxyType":"traefik","httpPort":80,"dashboardPort":%d}`, glances.Tool.Port())); code != http.StatusBadRequest {
		t.Errorf("a tool's port for the dashboard: %d, want 400", code)
	}
	if code, body := postTool(t, "/api/system/proxy/configure", `{"proxyType":"traefik","httpPort":80,"dashboardPort":24391}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, httptest.NewRequest("GET", "/api/system/proxy/status", nil))
	var got struct {
		DashboardDefaultPort int `json:"dashboardDefaultPort"`
		Configured           struct {
			DashboardPort int `json:"dashboardPort"`
		} `json:"configured"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Configured.DashboardPort != 24391 || got.DashboardDefaultPort != core.TraefikDashboardDefaultPort {
		t.Errorf("status %s", rec.Body.String())
	}
	if proxy.TraefikDashboardPort() != 24391 {
		t.Errorf("the dashboard port is %d", proxy.TraefikDashboardPort())
	}
	// the tools keep clear of it
	if code, _ := postTool(t, "/api/system/dozzle/configure", `{"port":24391}`); code != http.StatusBadRequest {
		t.Errorf("the dashboard's port for a tool: %d, want 400", code)
	}
}
