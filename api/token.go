package api

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/binary"
	"fmt"
	"maps"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// wordlistRaw is the "EFF Short Wordlist 1" by the Electronic Frontier
// Foundation, https://www.eff.org/dice, licensed under CC-BY 3.0
// (https://creativecommons.org/licenses/by/3.0/). Modified: the dice indices are
// stripped, and "yo-yo" is removed (1295 of the 1296 words remain) because its
// dash made a token look like five words and collide visually with "yoyo".
// Four dash-linked words give ~41 bits of entropy while staying short,
// readable and typeable (e.g. "acid-zoom-crane-jolt").
//
//go:embed wordlist.txt
var wordlistRaw string

var wordlist = strings.Fields(wordlistRaw)

// APIToken is the session token the server authenticates against. It may be
// pre-set (e.g. via --token) before Start; otherwise GenerateToken fills it.
var APIToken string

// tokenIssuedAt is when APIToken was generated/set; auth rejects tokens older
// than TokenTTL so a long-forgotten headless server cannot be paired forever.
var tokenIssuedAt time.Time

// TokenTTL is the maximum age of a session token.
const TokenTTL = 24 * time.Hour

// GenerateToken returns the session token, generating a new one (four
// dash-linked dictionary words via crypto/rand) if none is set. It fails
// rather than falling back to anything guessable: a broken system RNG must
// not produce a served token.
func GenerateToken() (string, error) {
	if APIToken != "" {
		return APIToken, nil
	}
	words := make([]string, 4)
	for i := range words {
		idx, err := randomIndex(len(wordlist))
		if err != nil {
			return "", fmt.Errorf("secure random source unavailable, refusing to generate a token: %w", err)
		}
		words[i] = wordlist[idx]
	}
	setToken(strings.Join(words, "-"), false)
	return APIToken, nil
}

// SetToken installs an operator-provided token (--token)
// and stamps its issue time.
func SetToken(token string) {
	setToken(token, true)
}

// tokenExplicit records whether APIToken was given by the operator
// (--token) rather than generated; only an explicit token may be served
// beyond loopback (see Start).
var tokenExplicit bool

func setToken(token string, explicit bool) {
	APIToken = token
	tokenIssuedAt = time.Now()
	tokenExplicit = explicit
	renewGoAccessKey()
}

// tokenExpired reports whether the current token is past its TTL.
func tokenExpired() bool {
	return !tokenIssuedAt.IsZero() && time.Since(tokenIssuedAt) > TokenTTL
}

// sessionCookieToken is a distinct random id issued at /api/auth/exchange and
// carried by the chemorc_session cookie. Decoupled from APIToken so a leaked
// cookie does not disclose the pairing token (and vice versa). Atomic: the
// ungated exchange handler writes it while every request reads it.
var sessionCookieToken atomic.Value // string

// currentSessionCookieToken returns the session id, "" before the first
// exchange.
func currentSessionCookieToken() string {
	s, _ := sessionCookieToken.Load().(string)
	return s
}

// newSessionCookieToken (re)generates the cookie session id.
func newSessionCookieToken() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("secure random source unavailable, refusing to issue a session: %w", err)
	}
	token := fmt.Sprintf("%x", b)
	sessionCookieToken.Store(token)
	return token, nil
}

// randomIndex returns a uniform random int in [0, n) using rejection sampling
// (no modulo bias).
func randomIndex(n int) (int, error) {
	limit := (uint64(1) << 32) / uint64(n) * uint64(n) // largest multiple of n <= 2^32
	for {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return 0, err
		}
		v := uint64(binary.BigEndian.Uint32(b[:]))
		if v < limit {
			return int(v % uint64(n)), nil
		}
	}
}

// --- per-IP auth failure lockout -------------------------------------------
//
// A hard cooldown, not a per-request sleep: a global sleep-based throttle is
// bypassable by concurrent attempts (each capped, throughput unlimited).
//
// Each IP gets a budget of authFailureThreshold failures per
// authFailureWindow. Using up the budget locks the IP out for a cooldown that
// starts at authLockoutBase and doubles with each further lockout (up to
// authLockoutMax); the lockout count resets after authLockoutMemory without a
// lockout. A successful authentication clears the state.
//
// Why a budget per window: resetting the count after any 5 s without a
// failure would let an attacker send 9 guesses, pause 5 s and repeat
// (~1.8 guesses/s per IP) without ever being locked out. An IP gets at
// most authFailureThreshold guesses per window however it paces them. The
// window also covers a stale browser tab with a
// leftover token polling every ~10 s (6 failures a minute) stays under the
// budget and never locks the user out of their own dashboard (if
// failures never expired, such a tab would re-arm a near-maximum lockout
// forever).
const (
	authFailureThreshold = 10
	authFailureWindow    = time.Minute
	authLockoutBase      = 30 * time.Second
	authLockoutMax       = 15 * time.Minute
	authLockoutMemory    = time.Hour
)

type authFailState struct {
	count       int       // failures in the current window
	windowStart time.Time // start of the current window
	lockouts    int       // lockouts since lastLockout's memory window began
	lastLockout time.Time
	lockedUntil time.Time
}

var (
	authFailures     = map[string]*authFailState{}
	authFailuresLock sync.Mutex
)

// authNow is the lockout's clock, replaceable in tests.
var authNow = time.Now

// clientIP extracts the remote IP from a request address ("host:port").
func clientIP(remoteAddr string) string {
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		return host
	}
	return remoteAddr
}

// authLocked reports whether the IP is currently in a lockout cooldown.
func authLocked(ip string) bool {
	authFailuresLock.Lock()
	defer authFailuresLock.Unlock()
	state, ok := authFailures[ip]
	return ok && authNow().Before(state.lockedUntil)
}

// recordAuthFailure counts a failed attempt in the IP's current window; using
// up the window's budget starts a lockout (see the doc comment above).
func recordAuthFailure(ip string) {
	authFailuresLock.Lock()
	defer authFailuresLock.Unlock()
	now := authNow()
	state, ok := authFailures[ip]
	if !ok {
		forgetOldAuthFailures(now)
		state = &authFailState{}
		authFailures[ip] = state
	}
	if now.Sub(state.windowStart) > authFailureWindow {
		state.count, state.windowStart = 0, now
	}
	state.count++
	core.LogSecurity("login-failed", ip, "Failed GUI login: wrong or missing token")
	if state.count < authFailureThreshold {
		return
	}
	if now.Sub(state.lastLockout) > authLockoutMemory {
		state.lockouts = 0
	}
	cooldown := min(authLockoutBase<<uint(min(state.lockouts, 5)), authLockoutMax)
	state.lockouts++
	state.lastLockout = now
	state.lockedUntil = now.Add(cooldown)
	state.count, state.windowStart = 0, now
	core.LogSecurity("login-lockout", ip, fmt.Sprintf("GUI logins from this address locked for %s after repeated failures", cooldown))
}

// authFailuresMax is how many addresses' failures are remembered at once.
const authFailuresMax = 10_000

// forgetOldAuthFailures makes room once many addresses failed: first those
// whose failures no longer count, then any that isn't locked out. The
// caller holds the lock.
func forgetOldAuthFailures(now time.Time) {
	if len(authFailures) < authFailuresMax {
		return
	}
	maps.DeleteFunc(authFailures, func(_ string, s *authFailState) bool {
		return now.After(s.lockedUntil) && now.Sub(s.windowStart) > authFailureWindow && now.Sub(s.lastLockout) > authLockoutMemory
	})
	for ip, s := range authFailures {
		if len(authFailures) < authFailuresMax {
			return
		}
		if now.After(s.lockedUntil) {
			delete(authFailures, ip)
		}
	}
}

// resetAuthFailures clears the failure state for an IP after a success.
func resetAuthFailures(ip string) {
	authFailuresLock.Lock()
	defer authFailuresLock.Unlock()
	delete(authFailures, ip)
}

// isLoopbackHost reports whether a bind/host address is loopback-only.
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

func handleExchangeToken(c *marten.Ctx) error {
	// the lockout first: a locked-out client's body is not even read
	ip := clientIP(c.Request.RemoteAddr)
	if authLocked(ip) {
		return c.JSON(http.StatusTooManyRequests, marten.M{"error": "Too many failed authentication attempts; try again later"})
	}
	var req struct {
		Token string `json:"token"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest("Invalid request body")
	}
	if tokenExpired() {
		return c.JSON(http.StatusUnauthorized, marten.M{"error": "Session token expired; restart the GUI server"})
	}

	// the token, or the one-time code the browser was started with
	if !useLoginCode(req.Token) && subtle.ConstantTimeCompare([]byte(req.Token), []byte(APIToken)) != 1 {
		recordAuthFailure(ip)
		return c.JSON(http.StatusUnauthorized, marten.M{"error": "Invalid token"})
	}

	resetAuthFailures(ip)

	// issue a session id distinct from the pairing token: a leaked cookie
	// must not disclose the token
	sessionID, errSession := newSessionCookieToken()
	if errSession != nil {
		return c.JSON(http.StatusInternalServerError, marten.M{"error": errSession.Error()})
	}

	cookie := &http.Cookie{
		Name:     "chemorc_session",
		Value:    sessionID,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		// not for plain http://localhost: Safari drops such a cookie, and with
		// it every download by a link
		Secure: c.Request.TLS != nil,
		MaxAge: 3600 * 24, // 1 day
	}
	http.SetCookie(c.Writer, cookie)

	// the page keeps the session id in memory, never the token
	return c.JSON(http.StatusOK, marten.M{"status": "success", "session": sessionID})
}
