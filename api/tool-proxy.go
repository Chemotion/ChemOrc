package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/Chemotion/chemOrc/engine/glances"
	"github.com/Chemotion/chemOrc/engine/goaccess"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/gomarten/marten"
)

// The dashboard serves the local web tools under its own origin, behind its
// own authentication: the plugins at their BasePath, and Traefik's
// dashboard at core.TraefikDashboardBasePath. They listen on loopback
// ports of this machine only, so a remote browser reaches them through the
// one connection it already has to the dashboard (`gui connect`'s tunnel,
// or a headless server's address), and the same link works everywhere.
//
// The upstreams are fixed: 127.0.0.1 and a port chemOrc itself configured
// (a plugin's from its compose file, Traefik's, proxy.TraefikDashboardPort).
// Nothing in a request chooses where it goes. The dashboard's credentials
// (the session cookie, the Authorization header, ?token=) are taken off
// before a request goes upstream.

// proxiedTool is one of the tools the dashboard proxies.
type proxiedTool struct {
	name   string // in messages and the log
	prefix string // the path the dashboard serves it under, without a trailing slash
	// strip: the tool serves at its root and doesn't know the prefix; it is
	// taken off before forwarding (and given as X-Forwarded-Prefix), and put
	// back in front of the tool's own redirects. Without it the tool serves
	// under the prefix itself (Dozzle's DOZZLE_BASE).
	strip bool
	// index is where a request for the prefix itself is sent ("/" when empty).
	index string
	// upstream is the loopback port the tool listens on, or, when there is
	// none to reach, the status and the plain message to answer with.
	upstream func() (port int, status int, why string)
	// modify, when set, rewrites a response from the tool.
	modify func(*http.Response) error
	// page, when set, answers for the tool's start page; only sub, the one
	// path below the prefix, goes to the tool then.
	page func(*marten.Ctx) error
	sub  string
	// origin, when set, is the Origin the tool expects. The browser's own
	// was checked already (requestGuard).
	origin string
	// host, when set, is the only Host the tool answers to.
	host string
	// writes, when set, are the only requests besides reads that reach the
	// tool, by path.
	writes *regexp.Regexp
}

// dozzleUpstream is Dozzle's published port (its compose file), replaceable
// in tests.
var dozzleUpstream = func() (int, int, string) { return webToolUpstream(dozzle.Tool) }

// goaccessUpstream is the port of the Network Dashboard's WebSocket,
// replaceable in tests.
var goaccessUpstream = func() (int, int, string) { return webToolUpstream(goaccess.Tool) }

// glancesUpstream is the System Dashboard's port, replaceable in tests.
var glancesUpstream = func() (int, int, string) { return webToolUpstream(glances.Tool) }

// traefikUpstream is the port of Traefik's dashboard while Traefik is the
// configured proxy, replaceable in tests.
var traefikUpstream = func() (int, int, string) {
	proxyType, err := proxy.DetectProxyType()
	if err != nil {
		return 0, http.StatusNotFound, "No reverse proxy is configured, so there is no Traefik dashboard. Choose Traefik on the dashboard's Plugins page, or with `" + core.CommandForCLI + " system plugins proxy configure --type traefik`."
	}
	if proxyType != "traefik" {
		return 0, http.StatusNotFound, fmt.Sprintf("The configured reverse proxy is %s; only Traefik has a dashboard.", proxyType)
	}
	return proxy.TraefikDashboardPort(), 0, ""
}

// traefikAPIURLRegex matches where the page of Traefik's dashboard tells
// its script the API's path (window.APIUrl, "/api/" with Traefik's default
// base path). The dashboard has no notion of a prefix in front of it (its
// api.basePath option cannot be used with api.insecure), so the page served
// here names the API under the prefix instead.
var traefikAPIURLRegex = regexp.MustCompile(`window\.APIUrl\s*=\s*"[^"]*"`)

// rewriteTraefikIndex points the dashboard page's API path under the prefix.
func rewriteTraefikIndex(res *http.Response) error {
	if res.Request.URL.Path != "/dashboard/" || res.Header.Get("Content-Encoding") != "" ||
		!strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
		return nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	_ = res.Body.Close()
	if err != nil {
		return err
	}
	if !traefikAPIURLRegex.Match(body) {
		core.ZLog.Debug().Msg("Traefik's dashboard page names no window.APIUrl; served unchanged")
	}
	body = traefikAPIURLRegex.ReplaceAll(body, []byte(`window.APIUrl = "`+core.TraefikDashboardBasePath+`/api/"`))
	res.Body = io.NopCloser(bytes.NewReader(body))
	res.ContentLength = int64(len(body))
	res.Header.Set("Content-Length", strconv.Itoa(len(body)))
	return nil
}

// glancesWrites are what the System Dashboard's page may ask for besides
// reading: to show more about one process, and to clear its own list of
// warnings. Neither changes anything on the machine.
var glancesWrites = regexp.MustCompile(`^` + core.GlancesBasePath + `/api/\d+/(processes/extended/(\d+|disable)|events/clear/(warning|all))$`)

// proxiedTools are the tools the dashboard serves, by prefix.
var proxiedTools = []*proxiedTool{
	{name: "Dozzle", prefix: core.DozzleBasePath, upstream: func() (int, int, string) { return dozzleUpstream() }},
	{name: core.GoAccessTitle, prefix: core.GoAccessBasePath, upstream: func() (int, int, string) { return goaccessUpstream() },
		page: serveNetworkDashboard, sub: goaccess.SocketPath, origin: core.GoAccessOrigin},
	{name: core.GlancesTitle, prefix: core.GlancesBasePath, upstream: func() (int, int, string) { return glancesUpstream() },
		host: core.ToolHost, writes: glancesWrites},
	{name: "Traefik's dashboard", prefix: core.TraefikDashboardBasePath, strip: true, index: "/dashboard/",
		upstream: func() (int, int, string) { return traefikUpstream() }, modify: rewriteTraefikIndex},
}

// proxiedToolFor is the tool a request path belongs to, nil for any other.
func proxiedToolFor(path string) *proxiedTool {
	for _, t := range proxiedTools {
		if path == t.prefix || strings.HasPrefix(path, t.prefix+"/") {
			return t
		}
	}
	return nil
}

// toolTransport reaches the tools: loopback only, never through an HTTP
// proxy from the environment.
var toolTransport http.RoundTripper = &http.Transport{
	Proxy:                 nil,
	DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	MaxIdleConns:          20,
	IdleConnTimeout:       90 * time.Second,
	ResponseHeaderTimeout: 2 * time.Minute,
}

// toolUnauthorized answers a request for a tool without a valid dashboard
// session: a page that sends the browser to the dashboard's sign-in.
func toolUnauthorized(c *marten.Ctx, t *proxiedTool, why string) error {
	c.Writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.Writer.Header().Set("Cache-Control", "no-store")
	c.Status(http.StatusUnauthorized)
	_, err := c.Writer.Write([]byte("<!DOCTYPE html><html><head><meta charset=\"utf-8\"><title>Sign in to " + core.NameCLI +
		"</title></head><body><p>" + why + " " + t.name + " is served by the " + core.NameCLI + " dashboard and needs its session.</p>" +
		"<p><a href=\"/\">Open the dashboard and sign in</a>, then open " + t.name + " again from its Plugins page.</p></body></html>"))
	return err
}

// toolPlain answers with a plain-text message.
func toolPlain(c *marten.Ctx, status int, msg string) error {
	c.Writer.Header().Set("Content-Type", "text/plain; charset=utf-8")
	c.Writer.Header().Set("Cache-Control", "no-store")
	c.Status(status)
	_, err := c.Writer.Write([]byte(msg + "\n"))
	return err
}

// toolProxy serves the proxied tools; every other request goes on. It runs
// after authentication, which covers the tools' paths too.
func toolProxy(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		t := proxiedToolFor(c.Request.URL.Path)
		if t == nil {
			return next(c)
		}
		return serveTool(c, t)
	}
}

// streamRequest reports whether a request opens a long-lived stream (server
// sent events or a WebSocket).
func streamRequest(r *http.Request) bool {
	return strings.Contains(r.Header.Get("Accept"), "text/event-stream") || r.Header.Get("Upgrade") != ""
}

func serveTool(c *marten.Ctx, t *proxiedTool) (err error) {
	r := c.Request
	path := r.URL.Path
	// the tool's start page; the query is dropped (it may carry the token)
	if path == t.prefix || (t.index != "" && path == t.prefix+"/") {
		target := t.prefix + "/"
		if t.index != "" {
			target = t.prefix + t.index
		}
		c.Writer.Header().Set("Location", target)
		c.Status(http.StatusFound)
		return nil
	}
	recordActivity()
	if t.page != nil && path == t.prefix+"/" {
		return t.page(c)
	}
	if t.sub != "" && path != t.sub {
		return toolPlain(c, http.StatusNotFound, t.name+" has no such page.")
	}
	if t.writes != nil && r.Method != http.MethodGet && r.Method != http.MethodHead && !(r.Method == http.MethodPost && t.writes.MatchString(path)) {
		return toolPlain(c, http.StatusMethodNotAllowed, t.name+" only shows; it takes no changes.")
	}
	port, status, why := t.upstream()
	if status != 0 {
		core.ZLog.Debug().Str("tool", t.name).Int("status", status).Msg("Proxied tool not available: " + why)
		return toolPlain(c, status, why)
	}
	target := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))}

	stream := streamRequest(r)
	if stream || r.Header.Get("Sec-Fetch-Dest") == "document" {
		kind := "page"
		if stream {
			kind = "stream"
		}
		core.ZLog.Debug().Str("tool", t.name).Str("kind", kind).Str("path", path).Int("port", port).Msg("Proxying to " + t.name)
	}
	if stream {
		// an open stream is the dashboard in use: no idle shutdown meanwhile
		defer trackActiveOp()()
	}
	// A failed copy of a streamed body (the browser left, the tool stopped)
	// ends the response with http.ErrAbortHandler; the connection is gone
	// either way, so it ends here rather than in the JSON panic handler.
	defer func() {
		if v := recover(); v != nil {
			if v != http.ErrAbortHandler { // a panic value, compared as net/http does
				panic(v)
			}
			core.ZLog.Debug().Str("tool", t.name).Str("path", path).Msg("Proxied response ended early")
			err = nil
		}
	}()

	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			if t.strip {
				pr.Out.URL.Path = strings.TrimPrefix(pr.In.URL.Path, t.prefix)
				pr.Out.URL.RawPath = ""
				pr.Out.Header.Set("X-Forwarded-Prefix", t.prefix)
				// the page Traefik's dashboard gets rewritten must come plain
				pr.Out.Header.Del("Accept-Encoding")
			} else {
				pr.Out.Header.Del("X-Forwarded-Prefix")
			}
			// the Host the browser used: the tools' same-origin checks
			// (Dozzle's WebSocket) compare it with the Origin
			pr.Out.Host = pr.In.Host
			if t.host != "" {
				pr.Out.Host = t.host
			}
			pr.SetXForwarded()
			stripDashboardCredentials(pr.Out)
			if t.origin != "" {
				pr.Out.Header.Set("Origin", t.origin)
			}
		},
		Transport:     toolTransport,
		FlushInterval: -1, // every write goes out at once: log streams
		ModifyResponse: func(res *http.Response) error {
			dropSessionCookie(res.Header)
			if t.strip {
				if loc := res.Header.Get("Location"); strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") &&
					loc != t.prefix && !strings.HasPrefix(loc, t.prefix+"/") {
					res.Header.Set("Location", t.prefix+loc)
				}
			}
			if t.modify != nil {
				return t.modify(res)
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, req *http.Request, errProxy error) {
			if urlErr, ok := errors.AsType[*url.Error](errProxy); ok {
				errProxy = urlErr.Err // without the URL
			}
			if errors.Is(errProxy, context.Canceled) {
				core.ZLog.Debug().Str("tool", t.name).Str("path", req.URL.Path).Msg("Proxied request cancelled by the browser")
				return
			}
			core.ZLog.Warn().Err(errProxy).Str("tool", t.name).Str("path", path).Int("port", port).Msg("The dashboard could not reach " + t.name)
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte(fmt.Sprintf("%s is not answering on 127.0.0.1:%d. Is it running? Start it on the dashboard's Plugins page.\n", t.name, port)))
		},
	}
	rp.ServeHTTP(c.Writer, r)
	return nil
}

// sessionCookieName is the dashboard's session cookie (handleExchangeToken).
const sessionCookieName = "chemorc_session"

// stripDashboardCredentials takes the dashboard's credentials off a request
// that goes to a proxied tool: the Authorization header, the session cookie
// and the token query parameter.
func stripDashboardCredentials(out *http.Request) {
	out.Header.Del("Authorization")
	out.Header.Del(core.GUIRequestHeader)
	if cookies := out.Cookies(); len(cookies) > 0 {
		out.Header.Del("Cookie")
		for _, ck := range cookies {
			if ck.Name != sessionCookieName {
				out.AddCookie(ck)
			}
		}
	}
	if q := out.URL.Query(); q.Has("token") || (out.URL.Path == goaccess.SocketPath && q.Has("key")) {
		q.Del("token")
		if out.URL.Path == goaccess.SocketPath {
			q.Del("key") // the Network Dashboard socket's key is the dashboard's, not the tool's
		}
		out.URL.RawQuery = q.Encode()
	}
}

// dropSessionCookie removes a Set-Cookie of the dashboard's session cookie
// from a tool's response: a tool can't replace the dashboard's session.
func dropSessionCookie(h http.Header) {
	kept := h.Values("Set-Cookie")[:0:0]
	for _, v := range h.Values("Set-Cookie") {
		name, _, _ := strings.Cut(v, "=")
		if strings.TrimSpace(name) != sessionCookieName {
			kept = append(kept, v)
		}
	}
	h.Del("Set-Cookie")
	for _, v := range kept {
		h.Add("Set-Cookie", v)
	}
}
