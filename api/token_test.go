package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// TestGenerateTokenFormat asserts the four-dash-linked-dictionary-words shape
// and that generation is stable for a server lifetime.
func TestGenerateTokenFormat(t *testing.T) {
	origToken := APIToken
	origIssued := tokenIssuedAt
	defer func() { APIToken = origToken; tokenIssuedAt = origIssued }()

	APIToken = ""
	token, err := GenerateToken()
	if err != nil {
		t.Fatalf("GenerateToken failed: %v", err)
	}
	pattern := regexp.MustCompile(`^[a-z]+(-[a-z]+){3}$`)
	if !pattern.MatchString(token) {
		t.Errorf("token %q does not match four dash-linked words", token)
	}
	if len(wordlist) != 1295 { // EFF short list 1 minus "yo-yo"
		t.Errorf("expected 1295 embedded words, got %d", len(wordlist))
	}
	// stable once generated
	again, err := GenerateToken()
	if err != nil || again != token {
		t.Errorf("GenerateToken not stable: %q vs %q (err %v)", token, again, err)
	}
	// distinct across regenerations
	APIToken = ""
	other, err := GenerateToken()
	if err != nil {
		t.Fatalf("second GenerateToken failed: %v", err)
	}
	if other == token {
		t.Errorf("two generated tokens were identical: %q", token)
	}
}

// TestAuthLockoutThreshold verifies the per-IP hard lockout: after the
// threshold of failures the IP is locked (429), and other IPs are unaffected.
func TestAuthLockoutThreshold(t *testing.T) {
	origToken := APIToken
	origIssued := tokenIssuedAt
	defer func() {
		APIToken = origToken
		tokenIssuedAt = origIssued
		authFailuresLock.Lock()
		authFailures = map[string]*authFailState{}
		authFailuresLock.Unlock()
	}()
	SetToken("supersecuretoken123")
	authFailuresLock.Lock()
	authFailures = map[string]*authFailState{}
	authFailuresLock.Unlock()

	server := NewServer()

	attacker := "203.0.113.5:4444"
	for i := range authFailureThreshold {
		req := httptest.NewRequest("GET", "/api/instances", nil)
		req.RemoteAddr = attacker
		req.Header.Set("Authorization", "Bearer wrongtoken")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, rec.Code)
		}
	}

	// next attempt from the same IP is locked out, even with the CORRECT token
	req := httptest.NewRequest("GET", "/api/instances", nil)
	req.RemoteAddr = attacker
	req.Header.Set("Authorization", "Bearer supersecuretoken123")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("expected 429 lockout after %d failures, got %d", authFailureThreshold, rec.Code)
	}

	// a different IP with the correct token still gets through
	req = httptest.NewRequest("GET", "/api/instances", nil)
	req.RemoteAddr = "198.51.100.7:5555"
	req.Header.Set("Authorization", "Bearer supersecuretoken123")
	rec = httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("expected 200 for unaffected IP, got %d", rec.Code)
	}
}

// A page that loads before its user has signed in asks many things with no
// token at all; none of that is a guess, so the user can still sign in.
func TestRequestsWithoutATokenDoNotLockOut(t *testing.T) {
	origToken, origIssued := APIToken, tokenIssuedAt
	defer func() {
		APIToken, tokenIssuedAt = origToken, origIssued
		authFailuresLock.Lock()
		authFailures = map[string]*authFailState{}
		authFailuresLock.Unlock()
	}()
	SetToken("supersecuretoken123")
	authFailuresLock.Lock()
	authFailures = map[string]*authFailState{}
	authFailuresLock.Unlock()
	server := NewServer()
	user := "203.0.113.9:4444"
	for i := range 3 * authFailureThreshold {
		req := httptest.NewRequest("GET", "/api/instances", nil)
		req.RemoteAddr = user
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("request %d without a token: %d, want 401", i+1, rec.Code)
		}
	}
	req := httptest.NewRequest("GET", "/api/instances", nil)
	req.RemoteAddr = user
	req.Header.Set("Authorization", "Bearer supersecuretoken123")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("signing in after requests without a token: %d, want 200", rec.Code)
	}
}

// lockoutTestClock resets the lockout state and returns a fake clock the test
// advances itself.
func lockoutTestClock(t *testing.T) *time.Time {
	t.Helper()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	origNow := authNow
	authNow = func() time.Time { return now }
	reset := func() {
		authFailuresLock.Lock()
		authFailures = map[string]*authFailState{}
		authFailuresLock.Unlock()
	}
	reset()
	t.Cleanup(func() { authNow = origNow; reset() })
	return &now
}

// A stale browser tab with a leftover token polls every ~10 s. It must never
// lock the user out of their own dashboard — before any decay existed, such a
// tab re-armed a near-maximum lockout forever.
func TestAuthLockoutStaleTabNeverLocks(t *testing.T) {
	now := lockoutTestClock(t)
	ip := "203.0.113.9"
	for i := range 60 { // ten minutes of polling
		recordAuthFailure(ip)
		if authLocked(ip) {
			t.Fatalf("locked out after %d failures 10 s apart", i+1)
		}
		*now = now.Add(10 * time.Second)
	}
}

// An attacker pacing guesses — a burst under the threshold, a pause, repeat —
// would slip under a 5 s decay forever (~1.8 guesses/s per IP). An IP
// gets at most authFailureThreshold guesses per authFailureWindow.
func TestAuthLockoutCatchesPacedGuessing(t *testing.T) {
	now := lockoutTestClock(t)
	ip := "203.0.113.10"
	guesses := 0
	for round := 0; round < 3 && !authLocked(ip); round++ {
		for i := 0; i < authFailureThreshold-1 && !authLocked(ip); i++ {
			recordAuthFailure(ip)
			guesses++
		}
		*now = now.Add(6 * time.Second) // longer than a 5 s decay
	}
	if !authLocked(ip) {
		t.Fatalf("paced guessing (%d guesses in under a minute) was never locked out", guesses)
	}
	if guesses > authFailureThreshold {
		t.Errorf("locked only after %d guesses, want at most %d per window", guesses, authFailureThreshold)
	}
}

// Repeated lockouts double the cooldown, and the escalation is forgotten
// after authLockoutMemory without a lockout.
func TestAuthLockoutEscalatesAndForgets(t *testing.T) {
	now := lockoutTestClock(t)
	ip := "203.0.113.11"
	lockFor := func() time.Duration {
		for !authLocked(ip) {
			recordAuthFailure(ip)
		}
		authFailuresLock.Lock()
		defer authFailuresLock.Unlock()
		return authFailures[ip].lockedUntil.Sub(*now)
	}
	if got := lockFor(); got != authLockoutBase {
		t.Fatalf("first lockout = %v, want %v", got, authLockoutBase)
	}
	*now = now.Add(authLockoutBase + time.Second)
	if got := lockFor(); got != 2*authLockoutBase {
		t.Fatalf("second lockout = %v, want %v", got, 2*authLockoutBase)
	}
	*now = now.Add(authLockoutMemory + time.Minute)
	if got := lockFor(); got != authLockoutBase {
		t.Fatalf("lockout after a quiet hour = %v, want back to %v", got, authLockoutBase)
	}
}

// The memory of failed sign-ins has a size, and a locked-out address stays
// in it.
func TestAuthFailuresAreForgottenWhenManyFail(t *testing.T) {
	now := lockoutTestClock(t)
	locked := "203.0.113.12"
	for !authLocked(locked) {
		recordAuthFailure(locked)
	}
	authFailuresLock.Lock()
	for i := range authFailuresMax + 50 {
		authFailures[fmt.Sprintf("host-%d", i)] = &authFailState{count: 1, windowStart: *now}
	}
	authFailuresLock.Unlock()
	recordAuthFailure("203.0.113.13")
	authFailuresLock.Lock()
	n := len(authFailures)
	authFailuresLock.Unlock()
	if n > authFailuresMax {
		t.Errorf("%d addresses are remembered", n)
	}
	if !authLocked(locked) {
		t.Error("the locked-out address was let go")
	}
}

// TestTokenTTL verifies that an expired token is rejected.
func TestTokenTTL(t *testing.T) {
	origToken := APIToken
	origIssued := tokenIssuedAt
	defer func() { APIToken = origToken; tokenIssuedAt = origIssued }()

	SetToken("supersecuretoken123")
	tokenIssuedAt = time.Now().Add(-TokenTTL - time.Minute)

	server := NewServer()
	req := httptest.NewRequest("GET", "/api/instances", nil)
	req.Header.Set("Authorization", "Bearer supersecuretoken123")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("expected 401 for expired token, got %d", rec.Code)
	}
}

// TestStartRefusesNonLoopback verifies the bind guard: a generated (weak)
// token must not be exposed on a non-loopback interface.
func TestStartRefusesNonLoopback(t *testing.T) {
	origToken := APIToken
	origIssued := tokenIssuedAt
	origExplicit := tokenExplicit
	defer func() { APIToken = origToken; tokenIssuedAt = origIssued; tokenExplicit = origExplicit }()

	// A really generated token: four words are always >= 16 characters, so the
	// guard must not rely on length.
	APIToken = ""
	if _, err := GenerateToken(); err != nil {
		t.Fatal(err)
	}
	if len(APIToken) < 16 {
		t.Fatalf("test assumption broken: generated token %q is shorter than 16", APIToken)
	}
	// Check the refusal is the guard's own: Start also fails later in tests
	// (no embedded frontend), which would otherwise pass for the wrong reason.
	if err := Start("0.0.0.0", 0); err == nil || !strings.Contains(err.Error(), "all addresses") {
		t.Fatalf("expected the --insecure guard to refuse a generated token, got %v", err)
	}
	// An explicit but short token is refused too.
	SetToken("short")
	if err := Start("0.0.0.0", 0); err == nil || !strings.Contains(err.Error(), "all addresses") {
		t.Fatalf("expected the --insecure guard to refuse a short explicit token, got %v", err)
	}

	// loopback hosts pass the guard (Start would then bind; we don't run it here)
	for _, host := range []string{"127.0.0.1", "localhost", "::1"} {
		if !isLoopbackHost(host) {
			t.Errorf("expected %q to be recognised as loopback", host)
		}
	}
	if isLoopbackHost("0.0.0.0") || isLoopbackHost("192.168.1.10") {
		t.Errorf("non-loopback host recognised as loopback")
	}
}

// /api/shutdown must not accept a correct token before the lockout check:
// during a lockout a wrong guess would get 429 and a right one shut the server
// down, an unlimited-rate token oracle. It must answer 429 like every other
// path while the IP is locked out.
func TestShutdownRespectsLockout(t *testing.T) {
	lockoutTestClock(t)
	origToken, origIssued := APIToken, tokenIssuedAt
	t.Cleanup(func() { APIToken, tokenIssuedAt = origToken, origIssued })
	SetToken("supersecuretoken123")
	server := NewServer()

	// httptest requests come from 192.0.2.1; lock that IP out.
	for !authLocked("192.0.2.1") {
		recordAuthFailure("192.0.2.1")
	}
	req := httptest.NewRequest("POST", "/api/shutdown", nil)
	req.Header.Set("Authorization", "Bearer supersecuretoken123")
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("correct token on /api/shutdown during a lockout: status %d, want 429", rec.Code)
	}
}

// Words are joined with "-", so a word containing one (the EFF list's
// "yo-yo") made a token look like five words and broke the four-part shape
// the login screen describes and TestGenerateTokenFormat checks.
func TestWordlistHasNoSeparatorsOrDuplicates(t *testing.T) {
	seen := map[string]bool{}
	for _, w := range wordlist {
		if strings.ContainsAny(w, "- ") || w != strings.ToLower(w) {
			t.Errorf("word %q can't be used in a dash-joined lowercase token", w)
		}
		if seen[w] {
			t.Errorf("duplicate word %q", w)
		}
		seen[w] = true
	}
}
