package api

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/gomarten/marten"
)

// The request guard below follows the model of ChemDesktop's WithCSRFGuard
// (exact own origin, Host check, custom header on state-changing requests,
// security headers), reimplemented for marten and for chemOrc's binds: the
// browser may reach the server through an SSH tunnel (`gui connect`) or the
// vite dev proxy on another port, so "own origin" is the Host the request
// was sent to, not a fixed address.

// bindHost is the host the GUI server listens on (set by Start). While it is
// loopback, requests must name a loopback Host; empty (tests that build the
// server without Start) skips the Host check.
var bindHost string

// hostIsLoopback reports whether a Host header value ("name[:port]",
// "[::1]:port") names this machine's loopback interface.
func hostIsLoopback(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	return strings.EqualFold(host, "localhost") || isLoopbackHost(host)
}

// isOwnOrigin reports whether the request's Origin header, if any, is the
// origin the request was sent to (scheme http/https, same host and port as
// the Host header). Every port of localhost is a different origin: a page
// on another local port (an ELN, Dozzle, a dev server) must not drive the
// dashboard's API, and SameSite cookies don't stop it (sites ignore ports).
// No Origin: a non-browser client (curl, `gui connect`), allowed here.
func isOwnOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

// hasGUIRequestHeader reports whether a state-changing request carries
// proof that it came from script on the dashboard (or a CLI client): the
// X-Requested-With header (a browser only sends a custom header cross-origin
// after a CORS preflight, which this server never grants) or a Bearer token.
func hasGUIRequestHeader(r *http.Request) bool {
	if strings.EqualFold(strings.TrimSpace(r.Header.Get(core.GUIRequestHeader)), core.NameCLI) {
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.Header.Get("Authorization"))), "bearer ")
}

// plainPathOnly refuses a path with an empty, "." or ".." segment. The
// router drops the slashes around a path before it looks for the route, so
// "//api/instances" is a route for it, while every check that asks for the
// prefix "/api" takes it for a static file. A proxied tool's own paths are
// left to the tool (they are behind the sign-in as they are written), but
// not "." or ".." segments: a path that climbs out of the tool's prefix
// would be answered as another route.
func plainPathOnly(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		if path := c.Request.URL.Path; !plainPath(path) && (proxiedToolFor(path) == nil || hasDotSegment(path)) {
			rawJSONError(c, http.StatusBadRequest, `{"error":"Bad request: malformed path"}`)
			return nil
		}
		return next(c)
	}
}

// hasDotSegment reports whether a "." or ".." segment is in path.
func hasDotSegment(path string) bool {
	for segment := range strings.SplitSeq(path, "/") {
		if segment == "." || segment == ".." {
			return true
		}
	}
	return false
}

// plainPath reports whether path starts with one slash and has no empty,
// "." or ".." segment; one slash at the end is allowed.
func plainPath(path string) bool {
	if path == "/" {
		return true
	}
	rest, ok := strings.CutPrefix(path, "/")
	if !ok {
		return false
	}
	for segment := range strings.SplitSeq(strings.TrimSuffix(rest, "/"), "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

// requestGuard sets security headers and refuses requests from other
// origins, to other Hosts (DNS rebinding) and state-changing API requests
// without the dashboard's header. It runs before authentication, so a
// foreign page's guesses never reach (or lock out) the token check.
func requestGuard(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		r := c.Request
		hdr := c.Writer.Header()
		hdr.Set("X-Frame-Options", "DENY")
		hdr.Set("Content-Security-Policy", "frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
		// the first page load carries ?token=: never send it on as a Referer
		hdr.Set("Referrer-Policy", "no-referrer")
		isAPI := strings.HasPrefix(r.URL.Path, "/api")
		if isAPI {
			hdr.Set("Cache-Control", "no-store")
		}

		if bindHost != "" && isLoopbackHost(bindHost) && !hostIsLoopback(r.Host) {
			c.Status(http.StatusForbidden)
			_, _ = c.Writer.Write([]byte("Access Denied: unexpected Host header."))
			return nil
		}
		// the sandboxed Network Dashboard's page has the origin "null"
		if !isOwnOrigin(r) && !(r.Header.Get("Origin") == "null" && isGoAccessSocket(r)) {
			c.Status(http.StatusForbidden)
			_, _ = c.Writer.Write([]byte("Access Denied: Cross-Origin request from untrusted origin is blocked."))
			return nil
		}
		switch r.Method {
		case http.MethodOptions:
			// same-origin requests never preflight; nothing is granted
			c.Status(http.StatusNoContent)
			return c.NoContent()
		case http.MethodGet, http.MethodHead:
		default:
			if isAPI && APIToken != "" && !hasGUIRequestHeader(r) {
				c.Status(http.StatusForbidden)
				_, _ = c.Writer.Write([]byte("Access Denied: missing " + core.GUIRequestHeader + " header."))
				return nil
			}
		}
		return next(c)
	}
}
