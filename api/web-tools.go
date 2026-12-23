package api

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"maps"
	"net"
	"net/http"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/Chemotion/chemOrc/engine/glances"
	"github.com/Chemotion/chemOrc/engine/goaccess"
	"github.com/Chemotion/chemOrc/engine/webtool"
	"github.com/gomarten/marten"
)

// The plugins that are web tools (engine/webtool) have the same endpoints,
// /api/system/<name>/status, start, stop and configure; only the settings
// differ.

// handleWebToolStatus answers with the tool's status and where it is.
// defaultPort: the dashboard's form starts from it, never from its own copy.
// port: where the tool is published on this machine's loopback address (0
// while it isn't configured). path: where this server serves it
// (tool-proxy.go), which the dashboard's link points at. details, when set,
// adds the tool's own settings.
func handleWebToolStatus(t *webtool.Tool, details func() marten.M) marten.Handler {
	return func(c *marten.Ctx) error {
		status, err := t.Status()
		if err != nil {
			return c.ServerError(err.Error())
		}
		answer := marten.M{"status": status, "defaultPort": t.DefaultPort, "port": t.Port(), "path": t.BasePath + "/"}
		if details != nil {
			maps.Copy(answer, details())
		}
		return c.OK(answer)
	}
}

// handleWebToolAction runs one action (start, stop) of a tool, one at a
// time.
func handleWebToolAction(action func() error) marten.Handler {
	return func(c *marten.Ctx) error {
		if err := action(); err != nil {
			return c.ServerError(err.Error())
		}
		return c.OK(marten.M{"status": "success"})
	}
}

// configureWebTool stores a tool's settings with write, for the port asked
// for (0: the one it has, else the first free one), and starts a running one
// again, which is what applies them.
func configureWebTool(c *marten.Ctx, t *webtool.Tool, port int, write func(port int) error) error {
	if port == 0 {
		port = t.Port()
	}
	if port == 0 {
		var err error
		if port, err = t.FreePort(); err != nil {
			return c.ServerError(err.Error())
		}
	}
	status, errStatus := t.Status()
	running := errStatus == nil && status == "Running"
	// webtool.CheckPort lets a running tool keep its own port.
	if err := t.CheckPort(port); err != nil {
		return c.BadRequest(err.Error())
	}
	saved := t.Save()
	if err := write(port); err != nil {
		return c.ServerError(err.Error())
	}
	if running {
		if err := t.RestartKeeping(saved); err != nil {
			return c.ServerError(err.Error())
		}
	}
	return c.JSON(http.StatusOK, marten.M{"status": "success", "restarted": running})
}

func handleConfigureDozzle(c *marten.Ctx) error {
	var req struct {
		Port         int  `json:"port"`
		ScopeChemOrc bool `json:"scopeChemOrc"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	return configureWebTool(c, dozzle.Tool, req.Port, func(port int) error { return dozzle.ConfigureDozzle(port, req.ScopeChemOrc) })
}

func handleConfigureGoAccess(c *marten.Ctx) error {
	// anonymize: absent keeps what is configured (at first: on)
	var req struct {
		Port      int   `json:"port"`
		Anonymize *bool `json:"anonymize"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if !goaccess.Tool.Configured() && !core.ProxyCompanion.IsConfigured() {
		return c.BadRequest(goaccess.ErrNeedsProxy.Error())
	}
	anonymize := goaccess.Anonymizes()
	if req.Anonymize != nil {
		anonymize = *req.Anonymize
	}
	return configureWebTool(c, goaccess.Tool, req.Port, func(port int) error { return goaccess.Configure(port, anonymize) })
}

func handleConfigureGlances(c *marten.Ctx) error {
	var req struct {
		Port int `json:"port"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	return configureWebTool(c, glances.Tool, req.Port, glances.Configure)
}

// serveNetworkDashboard answers for the Network Dashboard's page, which is a
// file GoAccess writes; only its WebSocket goes to the container. While
// there is nothing to show it says what is missing, and looks again by
// itself.
func serveNetworkDashboard(c *marten.Ctx) error {
	title := core.GoAccessTitle
	port, status, why := webToolUpstream(goaccess.Tool)
	if status != 0 {
		return toolPlain(c, status, why)
	}
	conn, errDial := net.DialTimeout("tcp", net.JoinHostPort(core.LoopbackAddress, strconv.Itoa(port)), time.Second)
	if errDial == nil {
		_ = conn.Close()
	}
	if state, err := goaccess.Tool.Status(); errDial != nil && err == nil && state == "Stopped" {
		return toolPlain(c, http.StatusServiceUnavailable, fmt.Sprintf("The %s is stopped. Start it on the dashboard's Plugins page, or with `%s system plugins goaccess start`.", title, core.CommandForCLI))
	}
	if !goaccess.HasVisits() {
		return toolWaiting(c, title, "Waiting for a reverse proxy: its visits appear here once one runs and somebody visits.")
	}
	page, err := goaccess.Report(goaccessSocketKey())
	if err != nil {
		core.ZLog.Debug().Err(err).Msg("The " + title + " has no page yet")
		return toolWaiting(c, title, "The "+title+" is starting.")
	}
	c.Writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.Writer.Header().Set("Cache-Control", "no-store")
	// The page is built from the access log, which anyone on the internet
	// writes to. It runs sandboxed, in an origin of its own: should a line
	// ever get script into it, that script can't use the dashboard's session.
	c.Writer.Header().Set("Content-Security-Policy", "sandbox allow-scripts allow-downloads; frame-ancestors 'none'; object-src 'none'; base-uri 'self'")
	c.Status(http.StatusOK)
	_, err = c.Writer.Write(page)
	return err
}

// goaccessSocketKey opens the Network Dashboard's live figures to its
// sandboxed page, which has no session: a random key, written into the page,
// good for that one socket only, and only while the dashboard's token is
// valid. A new token makes a new key (setToken).
func goaccessSocketKey() string {
	if k, _ := goaccessKey.Load().(string); k != "" {
		return k
	}
	k := newSocketKey()
	goaccessKey.CompareAndSwap(nil, k)
	k, _ = goaccessKey.Load().(string)
	return k
}

var goaccessKey atomic.Value // string

// renewGoAccessKey replaces the key (a new token was set).
func renewGoAccessKey() { goaccessKey.Store(newSocketKey()) }

func newSocketKey() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand doesn't fail on supported systems
	}
	return hex.EncodeToString(b)
}

// isGoAccessSocket: the Network Dashboard's socket, asked with its key.
func isGoAccessSocket(r *http.Request) bool {
	if r.URL.Path != goaccess.SocketPath {
		return false
	}
	key := r.URL.Query().Get("key")
	return key != "" && subtle.ConstantTimeCompare([]byte(key), []byte(goaccessSocketKey())) == 1
}

// toolWaiting is a page that says what a tool waits for, and loads itself
// again every few seconds.
func toolWaiting(c *marten.Ctx, title, text string) error {
	c.Writer.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.Writer.Header().Set("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	_, err := c.Writer.Write([]byte("<!DOCTYPE html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta http-equiv=\"refresh\" content=\"5\"><title>" + title +
		"</title></head><body style=\"font-family: sans-serif; margin: 3rem\"><h1>" + title + "</h1><p>" + text + "</p></body></html>"))
	return err
}

// webToolUpstream is the published port of a configured tool (its compose
// file), else the status and the message to answer with.
func webToolUpstream(t *webtool.Tool) (port, status int, why string) {
	configure := fmt.Sprintf("`%s system plugins %s configure`", core.CommandForCLI, t.Companion.Name)
	if !t.Configured() {
		return 0, http.StatusNotFound, fmt.Sprintf("%s is not configured. Set it up on the dashboard's Plugins page, or with %s.", t.Title, configure)
	}
	if port = t.Port(); port <= 0 {
		return 0, http.StatusServiceUnavailable, fmt.Sprintf("The port of %s could not be read from its compose file. Configure it again (%s).", t.Title, configure)
	}
	return port, 0, ""
}
