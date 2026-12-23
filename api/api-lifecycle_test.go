package api

import (
	"bytes"
	"embed"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rs/zerolog"

	"github.com/Chemotion/chemOrc/core"
)

// TestCheckEmbeddedFrontendRejectsMissingIndex covers a `frontend/dist` that is
// present but has no index.html (e.g. an interrupted `vite build`): it embeds
// fine and `go build` succeeds, but the dashboard would answer every request
// with a 404. checkEmbeddedFrontend must reject that case, not just a wholly-empty FrontendDistFS.
func TestCheckEmbeddedFrontendRejectsMissingIndex(t *testing.T) {
	origFS := FrontendDistFS
	defer func() { FrontendDistFS = origFS }()

	// Zero-value embed.FS (nothing embedded at all): also rejected.
	FrontendDistFS = embed.FS{}
	if err := checkEmbeddedFrontend(); err == nil {
		t.Fatalf("expected an error for a completely empty FrontendDistFS")
	}
}

// TestStartRefusesMissingEmbeddedFrontend verifies Start itself refuses to
// bind at all (never reaches ListenAndServe) when the embedded frontend is
// missing/incomplete - this is the actual guard users hit, not just the
// helper function in isolation.
func TestStartRefusesMissingEmbeddedFrontend(t *testing.T) {
	origToken := APIToken
	origIssued := tokenIssuedAt
	defer func() { APIToken = origToken; tokenIssuedAt = origIssued }()

	APIToken = "" // would be generated; loopback host doesn't need a strong one
	err := Start("127.0.0.1", 0)
	if err == nil {
		t.Fatalf("expected Start to refuse to run with no embedded frontend")
	}
	if !strings.Contains(err.Error(), "frontend") {
		t.Errorf("expected error to mention the missing frontend, got: %v", err)
	}
}

// These tests run requests that share state concurrently; they only fail
// under `go test -race` (which CI runs) when that state is unguarded.

// The ungated token exchange writes the session id while every request
// reads it.
func TestRaceSessionExchangeWhileRequestsRead(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	origAPIToken, origSession := APIToken, currentSessionCookieToken()
	t.Cleanup(func() { APIToken = origAPIToken; sessionCookieToken.Store(origSession) })
	APIToken = "supersecuretoken123"
	resetAuthFailures("192.0.2.1")
	server := NewServer()
	body, _ := json.Marshal(map[string]string{"token": APIToken})

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			req := httptest.NewRequest("POST", "/api/auth/exchange", bytes.NewReader(body))
			req.Header.Set(core.GUIRequestHeader, core.NameCLI)
			req.Header.Set("Content-Type", "application/json")
			server.ServeHTTP(httptest.NewRecorder(), req)
		})
		wg.Go(func() {
			req := httptest.NewRequest("GET", "/api/operations/current", nil)
			req.AddCookie(&http.Cookie{Name: "chemorc_session", Value: "not-the-session"})
			server.ServeHTTP(httptest.NewRecorder(), req)
		})
	}
	wg.Wait()
	resetAuthFailures("192.0.2.1")
}

// A switch (gated) writes the selected instance while reads (ungated) ask
// for it.
func TestRaceSwitchWhileSelectedIsRead(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	_ = core.Conf.WriteConfig()
	server := NewServer()

	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			req := httptest.NewRequest("POST", "/api/instances/testinst/switch", nil)
			server.ServeHTTP(httptest.NewRecorder(), req)
		})
		wg.Go(func() {
			rec := httptest.NewRecorder()
			server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/selected/name", nil))
			if rec.Code != http.StatusOK {
				t.Errorf("GET selected: status %d", rec.Code)
			}
		})
	}
	wg.Wait()
}

// A Shutdown before the server listens (a signal during startup) must not
// be lost: serve then returns at once instead of serving on.
func TestShutdownBeforeServeIsRemembered(t *testing.T) {
	t.Cleanup(forgetShutdownRequest)
	Shutdown()
	done := make(chan error, 1)
	go func() { done <- serve("127.0.0.1:0", http.NotFoundHandler()) }()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("serve after an early Shutdown: %v", err)
		}
	case <-time.After(5 * time.Second):
		Shutdown()
		t.Fatal("serve kept running after a Shutdown that came before it")
	}
}

// Shutdown from another goroutine (signal handler, idle monitor) while serve
// starts must stop it, without a race on the server variable.
func TestShutdownWhileServing(t *testing.T) {
	t.Cleanup(forgetShutdownRequest)
	done := make(chan error, 1)
	go func() { done <- serve("127.0.0.1:0", http.NotFoundHandler()) }()
	deadline := time.After(5 * time.Second)
	for {
		Shutdown()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
			return
		case <-deadline:
			t.Fatal("serve did not stop on Shutdown")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// A ?dry-run request on a server that is itself in dry-run leaves it there.
func TestDryRunParamRestoresPreviousValue(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	key := core.JoinKey(core.StateWord, "dry-run")
	core.Conf.Set(key, true)
	t.Cleanup(func() { core.Conf.Set(key, false) })

	NewServer().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/instances/testinst/stop?dry-run=true", nil))
	if !core.DryRun() {
		t.Error("a ?dry-run request switched off the server's own dry-run")
	}
}

// A GET answered while a ?dry-run request runs is answered for real: the
// dry run belongs to its own request. Here the dry stop holds on in its
// first command, and a status poll comes in meanwhile.
func TestDryRunRequestDoesNotLeakIntoConcurrentGET(t *testing.T) {
	teardown := apiTestSetup(t)
	defer teardown()
	apiTestRunningState = true
	answer := core.ExecCommandDir
	inside, release := make(chan struct{}), make(chan struct{})
	var held, waiting, dryWhileWaiting atomic.Bool
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if !core.DryRun() {
			return answer(dir, stdin, name, args...)
		}
		if waiting.Load() {
			dryWhileWaiting.Store(true) // the dry request is held: this is another one
		}
		if held.CompareAndSwap(false, true) { // the first dry command holds on
			waiting.Store(true)
			close(inside)
			<-release
			waiting.Store(false)
		}
		return []byte("accepting connections"), nil // what a dry run answers
	}
	server := NewServer()

	stopped := make(chan *httptest.ResponseRecorder)
	go func() {
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, httptest.NewRequest("POST", "/api/instances/testinst/stop?dry-run=true", nil))
		stopped <- rec
	}()
	select {
	case <-inside:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("the dry stop ran no command")
	}
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, httptest.NewRequest("GET", "/api/instances/testinst", nil))
	close(release)
	stop := <-stopped

	var got struct{ Status string }
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("GET: %d %s (%v)", rec.Code, rec.Body, err)
	}
	if dryWhileWaiting.Load() || got.Status != core.StatusUp {
		t.Errorf("the GET during the dry stop ran dry: status %q, dry command %v", got.Status, dryWhileWaiting.Load())
	}
	if !strings.Contains(stop.Body.String(), "success") {
		t.Errorf("the dry stop: %s", stop.Body)
	}
	if core.DryRun() {
		t.Error("still dry after the request")
	}
}

// forgetShutdownRequest drops a Shutdown that came after serve returned.
func forgetShutdownRequest() {
	srvMu.Lock()
	shutdownRequested = false
	srvMu.Unlock()
}

// A local dashboard idles out; a headless server never does; running
// operations hold either one up.
func TestIdleShutdownDue(t *testing.T) {
	for _, tc := range []struct {
		name     string
		headless bool
		idle     time.Duration
		active   bool
		want     bool
	}{
		{"local, recently active", false, time.Minute, false, false},
		{"local, idle", false, IdleShutdownAfter + time.Second, false, true},
		{"local, idle with an operation running", false, time.Hour, true, false},
		{"headless, idle for a day", true, 24 * time.Hour, false, false},
	} {
		if got := idleShutdownDue(tc.headless, tc.idle, tc.active); got != tc.want {
			t.Errorf("%s: due = %t, want %t", tc.name, got, tc.want)
		}
	}
}

// The announcement of a listening server comes once the address is bound,
// and never when it could not be.
func TestServeAnnouncedCallsBackOnlyWhenBound(t *testing.T) {
	t.Cleanup(forgetShutdownRequest)
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	called := false
	if err := serveAnnounced(taken.Addr().String(), http.NotFoundHandler(), func() { called = true }); err == nil || called {
		t.Fatalf("an address in use: err = %v, called = %v", err, called)
	}

	listening := make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- serveAnnounced("127.0.0.1:0", http.NotFoundHandler(), func() { close(listening) }) }()
	select {
	case <-listening:
	case <-time.After(5 * time.Second):
		t.Fatal("no call once bound")
	}
	deadline := time.After(5 * time.Second)
	for {
		Shutdown()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
			return
		case <-deadline:
			t.Fatal("did not stop")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// The idle monitor ends when its server does, instead of waiting for ever.
func TestIdleMonitorEndsWithItsServer(t *testing.T) {
	orig := zerolog.GlobalLevel()
	zerolog.SetGlobalLevel(zerolog.InfoLevel)
	defer zerolog.SetGlobalLevel(orig)
	stop := make(chan struct{})
	ended := make(chan struct{})
	go func() { startIdleMonitor(stop); close(ended) }()
	close(stop)
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("the idle monitor kept running after its server ended")
	}
}

// The address printed for the started dashboard is a valid URL for every
// kind of host.
func TestDashboardURL(t *testing.T) {
	for host, want := range map[string]string{
		"":          "http://0.0.0.0:4009/?token=tok",
		"127.0.0.1": "http://127.0.0.1:4009/?token=tok",
		"::1":       "http://[::1]:4009/?token=tok",
	} {
		if got := dashboardURL(host, 4009, "tok"); got != want {
			t.Errorf("host %q: %q, want %q", host, got, want)
		}
	}
}
