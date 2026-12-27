package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// countingBody is an endless body that counts what is read from it.
type countingBody struct{ read atomic.Int64 }

func (b *countingBody) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 'a'
	}
	b.read.Add(int64(len(p)))
	return len(p), nil
}

// The sign-in reads at most a few KiB of an unauthenticated body, and none
// of a locked-out client's.
func TestExchangeBodyIsLimitedAndLockoutComesFirst(t *testing.T) {
	defer apiTestSetup(t)()
	orig := APIToken
	defer func() { APIToken = orig }()
	APIToken = "supersecuretoken123"
	const ip = "192.0.2.1"
	resetAuthFailures(ip)
	defer resetAuthFailures(ip)
	server := NewServer()

	body := &countingBody{}
	req := httptest.NewRequest("POST", "/api/auth/exchange", body)
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("an endless body: %d, want 400", rec.Code)
	}
	if got := body.read.Load(); got > 2*core.APIAuthBodyMaxBytes {
		t.Errorf("%d bytes of the body were read", got)
	}

	for range 20 {
		recordAuthFailure(ip)
	}
	if !authLocked(ip) {
		t.Fatal("the client is not locked out")
	}
	body = &countingBody{}
	req = httptest.NewRequest("POST", "/api/auth/exchange", body)
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests || body.read.Load() != 0 {
		t.Errorf("locked out: %d, %d bytes read", rec.Code, body.read.Load())
	}
}

// Any JSON route is limited; uploads and the file save keep their own.
func TestBodyLimitFor(t *testing.T) {
	for _, tc := range []struct {
		path, contentType string
		want              int64
	}{
		{"/api/instances/x/stop", "application/json", core.APIBodyMaxBytes},
		{"/api/auth/exchange", "application/json", core.APIAuthBodyMaxBytes},
		{"/api/workspace/file", "application/json", core.APIFileSaveMaxBytes},
		{"/api/instances/x/copy/in", "multipart/form-data; boundary=x", 0},
		{"/api/instances/x/patches/add", "multipart/form-data; boundary=x", 0},
		// multipart is no way around the limit anywhere else
		{"/api/patches", "multipart/form-data; boundary=x", core.APIBodyMaxBytes},
		{"/api/auth/exchange", "multipart/form-data; boundary=x", core.APIAuthBodyMaxBytes},
		{"/api/instances/x/copy/in", "multipart/x", core.APIBodyMaxBytes},
		{"/api/auth/exchange/", "application/json", core.APIAuthBodyMaxBytes},
		{"/api/workspace/file/", "application/json", core.APIFileSaveMaxBytes},
		{"/api/system/sign-in/shibboleth/idp", "application/json", core.APIIdpBodyMaxBytes},
		{"/api/system/sign-in/shibboleth/idp/check", "application/json", core.APIIdpBodyMaxBytes},
		{"/index.html", "", 0},
	} {
		r := httptest.NewRequest("POST", tc.path, strings.NewReader(""))
		r.Header.Set("Content-Type", tc.contentType)
		if got := bodyLimitFor(r); got != tc.want {
			t.Errorf("%s (%s): limit %d, want %d", tc.path, tc.contentType, got, tc.want)
		}
	}
	// a JSON route refuses a body past the limit
	defer apiTestSetup(t)()
	body := &countingBody{}
	req := httptest.NewRequest("POST", "/api/system/onboarding/telemetry", body)
	req.Header.Set(core.GUIRequestHeader, core.NameCLI)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if got := body.read.Load(); got == 0 || got > 2*core.APIBodyMaxBytes || rec.Code != http.StatusBadRequest {
		t.Errorf("%d: %d bytes of the body were read", rec.Code, got)
	}
}

// The server gives a client a limited time for its headers and sets no
// other timeout.
func TestServeSetsOnlyAHeaderTimeout(t *testing.T) {
	forgetShutdownRequest()
	t.Cleanup(forgetShutdownRequest)
	done := make(chan error, 1)
	go func() { done <- serve("127.0.0.1:0", http.NotFoundHandler(), nil) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		srvMu.Lock()
		s := srv
		srvMu.Unlock()
		if s != nil {
			if s.ReadHeaderTimeout != core.APIHeaderTimeout || s.ReadTimeout != 0 || s.WriteTimeout != 0 {
				t.Errorf("timeouts: header %v read %v write %v", s.ReadHeaderTimeout, s.ReadTimeout, s.WriteTimeout)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the server did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	Shutdown()
	<-done
}

// `gui connect` opens http://127.0.0.1:<port>: the Host and Origin checks
// accept that address for a loopback server.
func TestRequestGuardAcceptsLoopbackLiteral(t *testing.T) {
	if !hostIsLoopback("127.0.0.1:4321") {
		t.Error("Host 127.0.0.1:4321 refused")
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:4321/api/auth/exchange", nil)
	r.Header.Set("Origin", "http://127.0.0.1:4321")
	if !isOwnOrigin(r) {
		t.Error("Origin 127.0.0.1 refused")
	}
}

// Only the dashboard's POST ends it: a link or an image on another local
// page sends a GET.
func TestShutdownNeedsAPost(t *testing.T) {
	defer apiTestSetup(t)()
	origToken, origIssued := APIToken, tokenIssuedAt
	defer func() { APIToken, tokenIssuedAt = origToken, origIssued }()
	SetToken("supersecuretoken123")
	req := httptest.NewRequest("GET", "/api/shutdown", nil)
	req.Header.Set("Authorization", "Bearer supersecuretoken123")
	rec := httptest.NewRecorder()
	NewServer().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /api/shutdown: %d, want 405", rec.Code)
	}
}
