package api

import (
	"context"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

var (
	lastActivity     = time.Now()
	lastActivityLock sync.Mutex
)

func recordActivity() {
	lastActivityLock.Lock()
	lastActivity = time.Now()
	lastActivityLock.Unlock()
}

var (
	activeOps     int
	activeOpsLock sync.Mutex
)

func trackActiveOp() func() {
	activeOpsLock.Lock()
	activeOps++
	activeOpsLock.Unlock()
	return func() {
		activeOpsLock.Lock()
		activeOps--
		activeOpsLock.Unlock()
		recordActivity()
	}
}

// IdleShutdownAfter is how long a local dashboard may see no activity from
// the browser before it shuts itself down.
const IdleShutdownAfter = 5 * time.Minute

// idleShutdownDue reports whether the idle monitor should stop the server.
// A headless server is never due: it serves remote clients that come and go.
func idleShutdownDue(headless bool, idle time.Duration, hasActiveOps bool) bool {
	return !headless && idle > IdleShutdownAfter && !hasActiveOps
}

// startIdleMonitor watches for the dashboard going quiet until stop is closed
// (the server ended some other way).
func startIdleMonitor(stop <-chan struct{}) {
	// runs off the request path: recover panics so they cannot kill the server
	defer recoverToLog("idle monitor")
	if zerolog.GlobalLevel() <= zerolog.DebugLevel {
		core.ZBoth.Info().Msg("Debug mode active: Security idle timeout disabled.")
		return
	}

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		lastActivityLock.Lock()
		idleDuration := time.Since(lastActivity)
		lastActivityLock.Unlock()

		activeOpsLock.Lock()
		hasActiveOps := activeOps > 0
		activeOpsLock.Unlock()

		if idleShutdownDue(false, idleDuration, hasActiveOps) {
			core.ZBoth.Warn().Msg("No user activity received from frontend for 5 minutes. Shutting down chemOrc server gracefully...")
			// Start() unblocks with ErrServerClosed (mapped to nil); the process
			// then exits through the normal path with deferred cleanups intact.
			Shutdown()
			return
		}
	}
}

// Shutdown gracefully stops the GUI server: in-flight requests get up to 5s to
// drain, then ListenAndServe returns ErrServerClosed and Start() returns nil.
// Callers (idle monitor, /api/shutdown, CLI signal handlers) use this instead of
// os.Exit so deferred cleanups (GUI lock, gui_state removal) always run. Open
// consoles are closed and their processes reaped.
//
// A Shutdown before the server is listening (a signal during startup) is
// remembered: Start then returns without serving.
func Shutdown() {
	srvMu.Lock()
	s := srv
	if s == nil {
		shutdownRequested = true
	}
	srvMu.Unlock()
	if s == nil {
		return
	}
	closeParcelDownloads() // or the server would wait for them
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := s.Shutdown(ctx); err != nil {
		core.ZBoth.Error().Err(err).Msg("Server shutdown failed")
	}
	// consoles are hijacked connections http.Server.Shutdown doesn't close;
	// left alone, their processes would outlive the dashboard
	if n := closeConsoles(consoleReapGrace + time.Second); n > 0 {
		core.ZLog.Info().Int("consoles", n).Msg("Closed the open consoles")
	}
}

// srv is the running server; srvMu guards it and shutdownRequested, since
// Shutdown runs on other goroutines (signal handler, idle monitor).
var (
	srvMu             sync.Mutex
	srv               *http.Server
	shutdownRequested bool
)

// serve listens on addr until Shutdown; it returns nil at once when Shutdown
// was called before it started.
func serve(addr string, handler http.Handler) error {
	return serveAnnounced(addr, handler, nil)
}

// serveAnnounced is serve that calls listening once the address is bound,
// before it accepts the first connection; a bind that fails never calls it.
func serveAnnounced(addr string, handler http.Handler, listening func()) error {
	srvMu.Lock()
	if shutdownRequested {
		shutdownRequested = false
		srvMu.Unlock()
		return nil
	}
	// no read or write timeout: downloads, streams and uploads run long
	s := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: core.APIHeaderTimeout}
	srv = s
	srvMu.Unlock()
	defer func() {
		srvMu.Lock()
		srv = nil
		srvMu.Unlock()
	}()
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	if listening != nil {
		listening()
	}
	err = s.Serve(ln)
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

// Start starts the REST API server on host:port; it shuts down after
// IdleShutdownAfter without dashboard activity.
func Start(host string, port int) error {
	return start(host, port, false, nil)
}

// StartHeadless is Start for a server that outlives its clients (`gui
// headless`): it never shuts down for lack of activity, only on an explicit
// request or a signal. listening, when given, is called once the server has
// bound its address.
func StartHeadless(host string, port int, listening func()) error {
	return start(host, port, true, listening)
}

// dashboardURL is the address the started dashboard answers on, with the
// token: a server on every address (host "") is shown as 0.0.0.0, and an IPv6
// host in brackets.
func dashboardURL(host string, port int, token string) string {
	if host == "" {
		host = "0.0.0.0"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(port)) + "/?token=" + token
}

func start(host string, port int, headless bool, listening func()) error {
	core.SetLogInterface(core.IfaceGUI) // this process now serves the dashboard
	// engine no longer calls os.Exit: logFatal panics a *fatalError, which the
	// RecoverJSON middleware and streamVirtualizerAction recover into a request
	// error, so a engine failure never takes the whole server down.

	// The generated token (~41 bits) is sized for loopback + SSH-tunnel use.
	// Refuse to expose it on a non-loopback interface unless the operator
	// explicitly provided a strong token (--token, >= 16 chars). This
	// must check *where the token came from*: a generated four-word token is
	// itself always >= 16 characters, so a length check alone never fired.
	if !isLoopbackHost(host) && (!tokenExplicit || len(APIToken) < 16) {
		return fmt.Errorf("refusing to listen on all addresses (%q) with a generated token; leave out --insecure and use `gui connect` (SSH tunnel), or provide an explicit token of at least 16 characters with --token", host)
	}

	// The GUI server's entire purpose is serving the dashboard; a binary
	// built without `frontend/dist` present (or with a stale/incomplete one
	// missing index.html — e.g. from an interrupted `vite build`) would
	// otherwise start "successfully" and just silently 404 every page load,
	// with no indication of what's wrong. Fail loudly here instead of
	// leaving NewServer's lenient embedded-FS check (which must stay lenient
	// for the API tests below, which never set FrontendDistFS at all) as the
	// only signal.
	if err := checkEmbeddedFrontend(); err != nil {
		return err
	}

	// Generate the session token (four dash-linked dictionary words) if not pre-set
	if _, err := GenerateToken(); err != nil {
		return err
	}

	core.InfoWithSecret("Starting GUI server on "+dashboardURL(host, port, APIToken), APIToken)

	if !isLoopbackHost(host) {
		core.ZBoth.Warn().Msg("The dashboard is reachable over the network and is not encrypted: anyone on the way can read what is sent, the token included. Leave out --insecure and use `gui connect` (an SSH tunnel) instead.")
	}

	// the matrix may list an image an instance runs as known bad: replace it
	// now and tell the dashboard once (an interactive CLI run says it itself)
	rememberKnownBadImages()

	if headless {
		core.ZLog.Debug().Msg("Headless server: the idle shutdown is off")
	} else {
		stopMonitor := make(chan struct{})
		defer close(stopMonitor)
		go startIdleMonitor(stopMonitor)
	}
	bindHost = host
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	err := serveAnnounced(addr, NewServer(), func() {
		openParcelDownloads()
		if listening != nil {
			listening()
		}
	})
	closeParcelDownloads()
	// an operation that must not be cut off finishes or undoes itself before
	// the process ends
	core.WaitForHeld()
	return err
}

// checkEmbeddedFrontend reports an error unless the embedded FrontendDistFS
// contains a real, complete build (verified by the presence of index.html,
// the one file every SPA build always produces). This is deliberately a hard
// build-tooling error, not a warning: there's no supported "GUI server
// without a dashboard" mode, so a binary that gets this far without one was
// built wrong (frontend/dist missing or stale/partial at `go build` time).
func checkEmbeddedFrontend() error {
	subFS, err := fs.Sub(FrontendDistFS, "frontend/dist")
	if err != nil {
		return fmt.Errorf("this binary was built without frontend/dist present: %w (run `cd frontend && npm ci && npx vite build` before `go build`)", err)
	}
	f, err := subFS.Open("index.html")
	if err != nil {
		return fmt.Errorf("this binary's embedded frontend is incomplete (no index.html found): %w (frontend/dist was stale or partially built when `go build` ran - run `cd frontend && npm ci && npx vite build` first)", err)
	}
	return f.Close()
}
