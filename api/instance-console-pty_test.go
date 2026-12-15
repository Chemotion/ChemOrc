package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// The websocket PTY console endpoint (handleConsoleWebSocket, in
// api/instance-console-pty.go) always shells out to the real virtualizer
// binary via exec.Command(core.Virtualizer, "compose", ..., "exec",
// core.PrimaryService, "chemotion", consoleType) and attaches it to a
// creack/pty pseudo-terminal. core.Virtualizer is a compile-time const
// ("docker"), not an injectable var/seam like core.CallVirtualizer or
// core.ExecCommandDir, so there is no way to fake the subprocess here.
// A full round trip additionally requires a running compose project with
// a live "eln" container to exec into, which this test environment does
// not provide.
//
// Given that, these tests cover the surface that does not require Docker:
//   - request validation (invalid/unknown instance name) rejected with 400
//     before any websocket upgrade or PTY spawn is attempted.
//   - the websocket upgrade handshake itself for a valid instance, using a
//     real httptest.NewServer + gorilla websocket.Dialer client, and a
//     clean client-initiated teardown.
// When the "docker" binary happens to be present on PATH, the handshake
// test also exercises the real PTY spawn + read pump path (the compose
// command will fail fast since no compose file exists in the temp
// instance dir, but that failure output still round-trips through the
// PTY and over the websocket, which is what we assert on). When "docker"
// is not on PATH, that portion is skipped rather than failing.

// consoleTestWSURL rewrites an httptest server's http(s):// base URL plus
// a path into the equivalent ws(s):// URL.
func consoleTestWSURL(t *testing.T, base, path string) string {
	t.Helper()
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("failed to parse test server URL %q: %v", base, err)
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	}
	u.Path = path
	return u.String()
}

func TestConsoleWebSocketInvalidInstance(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	cases := []struct {
		name       string
		instance   string
		wantStatus int
	}{
		{"unknown instance", "no_such_instance_xyz", http.StatusBadRequest},
		{"space in name", "bad name", http.StatusBadRequest},
		{"quote injection attempt", "bad'name", http.StatusBadRequest},
		{"backtick injection attempt", "bad`name", http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/instances/"+url.PathEscape(tc.instance)+"/console/ws", nil)
			rr := httptest.NewRecorder()
			server.ServeHTTP(rr, req)
			if rr.Code != tc.wantStatus {
				t.Errorf("instance %q: expected status %d, got %d (body: %s)", tc.instance, tc.wantStatus, rr.Code, rr.Body.String())
			}
		})
	}
}

// ?type= becomes the argument of `chemotion <type>` in the eln container, so
// anything outside core.ConsoleTypes must be refused before the upgrade (and
// before any process is started), even for a valid instance.
func TestConsoleWebSocketRejectsUnknownConsoleType(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	// a real handshake: a plain recorder request would get a 400 from the
	// upgrader itself (no Upgrade header) whatever the type
	ts := httptest.NewServer(NewServer())
	defer ts.Close()

	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	for _, consoleType := range []string{"not-a-real-type", "db:drop", "shell;id", "--help"} {
		wsURL := consoleTestWSURL(t, ts.URL, "/api/instances/testinst/console/ws") + "?type=" + url.QueryEscape(consoleType)
		conn, resp, err := dialer.Dial(wsURL, nil)
		if err == nil {
			conn.Close()
			t.Errorf("type=%q: websocket upgraded, want it refused", consoleType)
			continue
		}
		if resp == nil || resp.StatusCode != http.StatusBadRequest {
			t.Errorf("type=%q: expected status 400, got %v (%v)", consoleType, resp, err)
		}
	}
}

func TestConsoleWebSocketInvalidConsoleType(t *testing.T) {
	// instanceValidate runs (and fails) before any type-specific logic:
	// an unknown instance is rejected regardless of console type.
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()

	for _, consoleType := range []string{"", "shell", "railsc", "psql", "not-a-real-type"} {
		req := httptest.NewRequest(http.MethodGet, "/api/instances/no_such_instance_xyz/console/ws?type="+url.QueryEscape(consoleType), nil)
		rr := httptest.NewRecorder()
		server.ServeHTTP(rr, req)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("type=%q: expected status 400 for unknown instance, got %d", consoleType, rr.Code)
		}
	}
}

func TestConsoleWebSocketUpgradeAndTeardown(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	server := NewServer()
	ts := httptest.NewServer(server)
	defer ts.Close()
	defer consoleSessions.Wait() // runs once the websockets below are closed

	wsURL := consoleTestWSURL(t, ts.URL, "/api/instances/testinst/console/ws")

	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, resp, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial to %s failed: %v", wsURL, err)
	}
	defer conn.Close()

	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Errorf("expected HTTP 101 Switching Protocols, got %d", resp.StatusCode)
	}

	if _, ok := exec.LookPath("docker"); ok != nil {
		// No docker binary on PATH: the server-side PTY spawn will have
		// failed to start the subprocess and written an error message
		// before closing, or there may be nothing further to read. Either
		// way, exercising the handshake itself (already asserted above) is
		// as far as we can safely go without Docker.
		t.Skip("docker binary not found on PATH; skipping PTY read-pump assertions")
	}

	// docker is present: the handler will have started
	// `docker compose exec eln chemotion shell` in a scratch temp instance
	// dir with no compose.yml. That fails fast (no configuration file /
	// unknown project), but the failure text is still written to the PTY
	// and forwarded over the websocket as a binary message, proving the
	// PTY <-> websocket data path is wired correctly end to end.
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	mt, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("expected at least one message forwarded from the PTY, got error: %v", err)
	}
	if mt != websocket.BinaryMessage && mt != websocket.TextMessage {
		t.Errorf("unexpected websocket message type: %d", mt)
	}
	if len(msg) == 0 {
		t.Errorf("expected non-empty PTY output forwarded over websocket")
	}

	// Clean client-initiated teardown: a normal close handshake should not
	// hang, and the server should not error/panic (it would fail the test
	// run via -race/panic detection if it did).
	deadline := time.Now().Add(2 * time.Second)
	_ = conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), deadline)
	_ = conn.Close()
}

func TestConsoleWebSocketResizeMessageDoesNotCrash(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()

	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker binary not found on PATH; skipping PTY resize test")
	}

	server := NewServer()
	ts := httptest.NewServer(server)
	defer ts.Close()
	defer consoleSessions.Wait() // runs once the websockets below are closed

	wsURL := consoleTestWSURL(t, ts.URL, "/api/instances/testinst/console/ws")

	dialer := websocket.Dialer{HandshakeTimeout: 5 * time.Second}
	conn, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("websocket dial to %s failed: %v", wsURL, err)
	}
	defer conn.Close()

	// resize:<cols>,<rows> is a control message handled without being
	// forwarded to the PTY as input; sending it (and a malformed variant)
	// should never crash the handler. The compose command fails at once
	// here (no compose file), and the server closes the socket when the
	// process exits, so writes after that may hit a closed connection: that
	// is not a crash. The check is that the server still serves a new
	// console afterwards (a panic in the handler would also fail the run).
	for _, msg := range []string{"resize:80,24", "resize:not-a-number,also-not", "echo hello"} {
		if err := conn.WriteMessage(websocket.TextMessage, []byte(msg)); err != nil {
			t.Logf("write %q after the console process exited: %v", msg, err)
			break
		}
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			break // closed once the process exited
		}
	}

	again, _, err := dialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("server no longer accepts a console after the resize messages: %v", err)
	}
	_ = again.Close()
}
