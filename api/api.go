package api

import (
	"bufio"
	"bytes"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/Chemotion/chemOrc/engine/glances"
	"github.com/Chemotion/chemOrc/engine/goaccess"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/gomarten/marten"
	"github.com/gomarten/marten/middleware"
	"github.com/rs/zerolog"
)

// FrontendDistFS is set by the main package to serve static files
var FrontendDistFS embed.FS

// reqIDKey is where requestLog keeps the request's id in the marten context.
const reqIDKey = "chemorc.req"

// requestLog gives every request a reference and writes one line for it.
//
// The reference: a short id (`req`), returned as "<run>/<req>" in the
// RefHeader header and as `ref` in a JSON error body, which the dashboard
// shows with the error. A mutating request is an operation (the gate below
// makes the id current), so the lines written while it runs carry it as `op`.
//
// The line: method, path, status and duration — never the query string,
// which can carry the token. A failed /api request (status 400 and above,
// except 401, 409 and 429, which are logged where they are decided or are
// routine) is at info; every other request at trace, written only with
// --debug and dropped when the log rotates.
func requestLog(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		start := time.Now()
		id := core.NewOpID()
		ref := core.RunID() + "/" + id
		c.Set(reqIDKey, id)
		c.Writer.Header().Set(core.RefHeader, ref)
		// a proxied tool's error bodies are its own (and may be streamed)
		rw := &refWriter{ResponseWriter: c.Writer, ref: ref, api: strings.HasPrefix(c.Request.URL.Path, "/api")}
		c.Writer = rw
		err := next(c)
		status := c.StatusCode()
		if status == 0 {
			status = rw.status // written past marten: a proxied tool's response
		}
		if status == 0 {
			status = http.StatusOK
		}
		level := zerolog.TraceLevel
		if status >= http.StatusBadRequest && strings.HasPrefix(c.Request.URL.Path, "/api") &&
			status != http.StatusUnauthorized && status != http.StatusConflict && status != http.StatusTooManyRequests {
			level = zerolog.InfoLevel
		}
		core.ZLog.WithLevel(level).Err(err).Str("req", id).Str("method", c.Request.Method).Str("path", c.Request.URL.Path).
			Int("status", status).Int64("duration_ms", time.Since(start).Milliseconds()).Msg("GUI request")
		return err
	}
}

// recoverRequest turns a panic of a handler (an engine failure included) into
// a 500 JSON answer. It logs through chemOrc's own logger, which keeps the
// log file's mode and drops secrets, and it never puts a secret in the answer.
func recoverRequest(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) (err error) {
		defer func() {
			r := recover()
			if r == nil {
				return
			}
			if r == http.ErrAbortHandler {
				panic(r) // the server cuts the answer off
			}
			text := core.RedactSecrets(fmt.Sprint(r))
			if fatal := core.FatalToError(r); fatal != nil {
				text = core.RedactSecrets(fatal.Error())
			}
			core.ZLog.Error().Str("method", c.Request.Method).Str("path", c.Request.URL.Path).Str("panic", text).
				Bytes("stack", debug.Stack()).Msg("A request panicked")
			err = c.JSON(http.StatusInternalServerError, marten.M{"error": "internal server error", "message": text})
		}()
		return next(c)
	}
}

// refWriter puts the request's reference into a JSON error body: the first
// write of a response with status 400 or above that is one JSON object gets
// `"ref":"<run>/<req>"` as its first member, and `"cancelled":true` when it
// tells of a cancelled download (marten's c.JSON and the raw
// error writes in this package write the body in one call); only for /api
// requests. It passes Flush and Hijack through (streamed output, the
// console's WebSocket, the proxied tools).
type refWriter struct {
	http.ResponseWriter
	ref     string
	api     bool
	status  int
	written bool
}

func (w *refWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *refWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	if !w.written {
		w.written = true
		if w.api && w.status >= http.StatusBadRequest {
			out := body
			if bytes.Contains(body, []byte(core.ErrPullCancelled.Error())) {
				if marked, ok := jsonWithMember(body, "cancelled", true); ok {
					out = marked
				}
			}
			if withRef, ok := jsonWithMember(out, "ref", w.ref); ok {
				if _, err := w.ResponseWriter.Write(withRef); err != nil {
					return 0, err
				}
				return len(body), nil
			}
		}
	}
	return w.ResponseWriter.Write(body)
}

func (w *refWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *refWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if hijacker, ok := w.ResponseWriter.(http.Hijacker); ok {
		return hijacker.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// FlushError is Flush for http.ResponseController, which then learns of a
// client that is gone.
func (w *refWriter) FlushError() error {
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the server's writer.
func (w *refWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// jsonWithMember is body, one JSON object without the member name, with it
// added as its first one; ok is false for any other body.
func jsonWithMember(body []byte, name string, value any) ([]byte, bool) {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) < 2 || trimmed[0] != '{' || !json.Valid(trimmed) {
		return nil, false
	}
	var members map[string]json.RawMessage
	if json.Unmarshal(trimmed, &members) != nil {
		return nil, false
	}
	if _, has := members[name]; has {
		return nil, false
	}
	quoted, _ := json.Marshal(value)
	member := append(append([]byte(`{"`+name+`":`), quoted...), ',')
	rest := bytes.TrimSpace(trimmed[1:])
	if len(rest) > 0 && rest[0] == '}' {
		member[len(member)-1] = '}'
		rest = rest[1:]
	}
	out := append(member, rest...)
	if bytes.HasSuffix(body, []byte("\n")) {
		out = append(out, '\n')
	}
	return out, true
}

// bodyLimitFor is the most a request's body may hold: none for what is not
// the API, and none for the two uploads (a file into an instance, which may
// be large, and patches, which keep a limit of their own); any other route,
// multipart or not, has the API's limit.
func bodyLimitFor(r *http.Request) int64 {
	path := strings.TrimSuffix(r.URL.Path, "/") // the router takes both
	switch {
	case !strings.HasPrefix(path, "/api"):
		return 0
	case strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") && isUploadPath(path):
		return 0
	case path == "/api/auth/exchange":
		return core.APIAuthBodyMaxBytes
	case path == "/api/workspace/file":
		return core.APIFileSaveMaxBytes
	case path == "/api/system/sign-in/shibboleth/idp", path == "/api/system/sign-in/shibboleth/idp/check":
		return core.APIIdpBodyMaxBytes
	}
	return core.APIBodyMaxBytes
}

// historyBeforeAction and historyRecord are the history's steps around a
// dashboard operation; variables for tests.
var (
	historyBeforeAction = history.HistoryBeforeAction
	historyRecord       = history.HistoryRecord
)

// streamFailedKey marks a streamed operation that failed (its answer is
// still 200).
const streamFailedKey = "streamFailed"

// isUploadPath: /api/instances/<name>/copy/in or …/patches/add.
func isUploadPath(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 5 || parts[0] != "api" || parts[1] != "instances" {
		return false
	}
	return parts[3]+"/"+parts[4] == "copy/in" || parts[3]+"/"+parts[4] == "patches/add"
}

// limitBody caps how much of a request's body is ever read.
func limitBody(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		if limit := bodyLimitFor(c.Request); limit > 0 && c.Request.Body != nil {
			c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		}
		return next(c)
	}
}

// NewServer configures and returns the Marten HTTP router
func NewServer() *marten.App {
	app := marten.New()

	app.Use(requestLog)
	app.Use(recoverRequest)
	app.Use(middleware.SecureDefault)
	// every check below asks for a path's prefix: only plain paths get there
	app.Use(plainPathOnly)
	// own origin, Host and CSRF-header checks (csrf.go), before authentication
	app.Use(requestGuard)
	app.Use(limitBody)

	// API Token Authentication middleware to protect endpoints from CSRF and CSWSH
	app.Use(requireToken)

	// Dozzle and Traefik's dashboard under the dashboard's origin
	// (tool-proxy.go), once authenticated.
	app.Use(toolProxy)

	// An instance below ELN 4 may only be upgraded, stopped, backed up or
	// removed (eln-guard.go); refused before the operation gate.
	app.Use(elnGuard)

	// Middleware to track user activity
	app.Use(trackActivity)

	// ?dry-run=true: this request runs dry, the gate's bookkeeping included;
	// requests answered meanwhile don't (handlers.go).
	app.Use(dryRunPerRequest)

	// Single-operation gate: one mutating request at a time (see operations.go).
	// Reads (GET), preflight, auth exchange and shutdown are exempt — reads
	// must always stay live so the dashboard doesn't freeze while a long
	// operation (start/stop/upgrade/...) streams. This gate exists to keep
	// mutating docker operations from overlapping each other; it is NOT what
	// protects core.Conf from concurrent access (that's SafeViper, see
	// core/safe-viper.go — a RWMutex scoped to the actual Conf access, not to
	// whole-request duration, so a slow read does not block unrelated
	// requests; gating GETs too would make the dashboard report "connection
	// lost" while one slow read runs).
	app.Use(operationGate)

	// API router/group
	api := app.Group("/api")

	registerBasicRoutes(api)
	registerSystemRoutes(api)
	registerSignInRoutes(api)
	registerCompanionRoutes(api)
	registerMaintenanceRoutes(api)
	registerAllInstancesRoutes(api)
	registerInstanceRoutes(api)
	registerSiteRoutes(api)
	registerInstanceSettingsRoutes(api)
	registerBackupRoutes(api)
	registerConfigRoutes(api)
	registerWorkspaceRoutes(api)
	registerUserRoutes(api)

	// If FrontendDistFS is set and contains files, register fallback handler for static files
	subFS, err := fs.Sub(FrontendDistFS, "frontend/dist")
	if err == nil {
		if _, errOpen := subFS.Open("index.html"); errOpen == nil {
			app.NotFound(staticOrIndex(subFS))
		}
	}

	return app
}

// requireToken lets a request to /api or a proxied tool through only with the dashboard's
// token or session (after the lockout and the expiry), and answers /api/shutdown.
func requireToken(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		if APIToken == "" || c.Request.Method == "OPTIONS" {
			return next(c)
		}

		path := c.Request.URL.Path
		// the proxied tools (tool-proxy.go) need the session too
		tool := proxiedToolFor(path)
		if (!strings.HasPrefix(path, "/api") && tool == nil) || path == "/api/auth/exchange" {
			// static assets are public; the exchange handler does its own
			// lockout/expiry checks
			return next(c)
		}

		// Lockout and expiry come first for every /api path, shutdown
		// included: checking a token before them let /api/shutdown answer
		// a correct guess during a lockout, an unlimited-rate oracle.
		ip := clientIP(c.Request.RemoteAddr)
		if authLocked(ip) {
			if tool != nil {
				return toolPlain(c, http.StatusTooManyRequests, "Too many failed authentication attempts; try again later.")
			}
			rawJSONError(c, http.StatusTooManyRequests, `{"error":"Too many failed authentication attempts; try again later"}`)
			return nil
		}
		if tokenExpired() {
			if tool != nil {
				return toolUnauthorized(c, tool, "The dashboard's session token has expired; restart the GUI server.")
			}
			rawJSONError(c, 401, `{"error":"Unauthorized: session token expired; restart the GUI server"}`)
			return nil
		}
		// the sandboxed Network Dashboard's socket has its own key
		// (after the lockout and the expiry, like everything else)
		if isGoAccessSocket(c.Request) {
			return next(c)
		}

		token, authorized := presentedToken(c)
		if !authorized {
			if tool != nil {
				// A tool's page (a log stream reconnecting, say) keeps
				// asking with a stale cookie after the dashboard
				// restarted: counted as failures, it would lock its own
				// user out. Only a token guess counts; the session id is
				// 128 random bits.
				if token != "" {
					recordAuthFailure(ip)
				}
				return toolUnauthorized(c, tool, "You are not signed in to the dashboard.")
			}
			// Only a presented token is a guess. A page that loads
			// before its user signs in asks several things at once
			// with no token at all; counting those locked the user
			// out before they could type the token.
			if token != "" {
				recordAuthFailure(ip)
			}
			rawJSONError(c, 401, `{"error":"Unauthorized: Invalid API Token"}`)
			return nil
		}
		resetAuthFailures(ip)

		if path == "/api/shutdown" {
			return answerShutdown(c)
		}
		return next(c)
	}
}

// presentedToken is the token a request presents, and whether it is the
// pairing token or the session id. Bearer and query carry the pairing token;
// the cookie carries the distinct session id issued at /api/auth/exchange (a
// client that only exchanged the pairing token has nothing else after a
// reload, and Logout relies on /api/shutdown).
func presentedToken(c *marten.Ctx) (token string, authorized bool) {
	authHeader := c.Request.Header.Get("Authorization")
	if after, ok := strings.CutPrefix(authHeader, "Bearer "); ok {
		token = after
	}
	if token == "" {
		token = c.Request.URL.Query().Get("token")
	}
	authorized = token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(APIToken)) == 1
	if session := currentSessionCookieToken(); !authorized && session != "" {
		// the page that just signed in sends the session id as a
		// bearer too: some browsers keep no Secure cookie of a local
		// http address
		authorized = token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(session)) == 1
		if cookie, err := c.Request.Cookie("chemorc_session"); !authorized && err == nil {
			authorized = subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(session)) == 1
		}
	}
	return token, authorized
}

// answerShutdown ends the dashboard on its own POST to /api/shutdown.
func answerShutdown(c *marten.Ctx) error {
	// only the dashboard's own POST: a link or an image on
	// another local page can't end the dashboard
	if c.Request.Method != http.MethodPost {
		return c.JSON(http.StatusMethodNotAllowed, marten.M{"error": "shutdown needs a POST"})
	}
	core.ZBoth.Warn().Msg("Shutdown requested via API. Shutting down chemOrc server gracefully...")
	go func() {
		time.Sleep(100 * time.Millisecond)
		// Shutdown makes ListenAndServe return ErrServerClosed, so
		// Start() returns nil and the caller's deferred cleanups run
		// (no os.Exit — that would skip them).
		Shutdown()
	}()
	return c.JSON(http.StatusOK, marten.M{"status": "shutting down"})
}

// trackActivity records user activity for every request but the reconnect ping.
func trackActivity(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		path := c.Request.URL.Path

		// Exclude reconnect ping (/api/instances)
		if path != "/api/instances" {
			recordActivity()
		}
		return next(c)
	}
}

// operationGate lets one mutating request run at a time (see NewServer and operations.go).
func operationGate(next marten.Handler) marten.Handler {
	return func(c *marten.Ctx) error {
		method := c.Request.Method
		path := c.Request.URL.Path
		if !strings.HasPrefix(path, "/api") || method == "GET" || method == "HEAD" || method == "OPTIONS" || gateExempt(path) {
			return next(c)
		}
		release, ok := beginTitledOperation(method+" "+path, operationTitle(method, path))
		if !ok {
			return busyAnswer(c, method, path)
		}
		label := method + " " + path
		// The request is the operation: every line written while it
		// runs carries its id as `op` (actions inside: `parent_op`).
		// A concurrent GET's lines can carry it too (a known limit).
		popOp := core.PushOp(c.GetString(reqIDKey))
		defer popOp()
		// History of chemOrc's files (no-op while it is off): hand
		// edits first, then this operation's own changes, recorded
		// before the operation releases the gate.
		// The gate and the lock are released even when what follows
		// panics, the history's own step included: deferred first,
		// released last.
		defer release()
		historyBeforeAction(historyIfaceGUI)
		var errNext error
		defer func() {
			// A panic is recorded as a failure, then goes on to the
			// server's recovery, which answers the request.
			r := recover()
			// The proxy follows changed instances (see proxy.RefreshProxy).
			proxy.RefreshProxy()
			// a streamed operation answers 200 and says in its last
			// line whether it worked (markStreamFailed)
			failed := r != nil || errNext != nil || c.StatusCode() >= 400 || c.GetBool(streamFailedKey)
			historyRecord(label, historyIfaceGUI, failed)
			if r != nil {
				panic(r)
			}
		}()
		errNext = next(c)
		return errNext
	}
}

// registerBasicRoutes registers the operation, sign-in exchange and instance list routes.
func registerBasicRoutes(api *marten.Group) {
	// GET /api/operations/current -> the operation currently holding the gate, if any
	api.GET("/operations/current", handleCurrentOperation)

	// POST /api/operations/current/cancel-pull -> stop the download it runs
	api.POST("/operations/current/cancel-pull", handleCancelPull)

	// GET /api/instances -> list of all instances
	api.GET("/instances", handleListInstances)

	// POST /api/auth/exchange -> exchange one-time token for httpOnly session cookie
	api.POST("/auth/exchange", handleExchangeToken)
	api.POST("/auth/login-code", handleLoginCode)

	// GET /api/instances/selected -> get active instance name
	api.GET("/instances/selected/name", handleGetSelectedInstance)

	// POST /api/instances/:name/switch -> switch active instance
	api.POST("/instances/:name/switch", handleSwitchInstance)

	// POST /api/instances -> create new instance
	api.POST("/instances", handleCreateInstance)

	// GET|POST /api/instances/:name/setup -> the download of the images of a created instance: its state; run it again
	api.GET("/instances/:name/setup", handleSetupState)
	api.POST("/instances/:name/setup", handleSetupRetry)

	// GET /api/system/help-links -> where the dashboard's Help page leads (no Docker needed)
	api.GET("/system/help-links", handleHelpLinks)

	// GET /api/system/optional-services -> the services a new instance can be made without, with what they are for
	api.GET("/system/optional-services", handleOptionalServices)

	// DELETE /api/instances/:name -> remove instance (the selected one may go: another is selected after it succeeded)
	api.DELETE("/instances/:name", handleDeleteInstance)
}

// registerSystemRoutes registers the routes of the host, chemOrc itself, its log, credentials and proxy.
func registerSystemRoutes(api *marten.Group) {
	// GET /api/system/info -> host statistics
	api.GET("/system/info", handleGetSystemInfo)
	// GET /api/system/chemorc-update -> is a newer chemOrc released
	api.GET("/system/chemorc-update", handleChemOrcUpdateCheck)
	// GET /api/system/overview -> every instance at a glance: status, address, optional services, backups, patches
	api.GET("/system/overview", handleGetOverview)
	// POST /api/system/chemorc-update -> replace chemOrc with it, restart
	api.POST("/system/chemorc-update", handleChemOrcUpdate)

	// GET /api/system/compose-sources?for=new|upgrade&instance= -> the compose files an instance can be created or upgraded with
	api.GET("/system/compose-sources", handleGetComposeSources)

	// POST /api/system/client-log -> an error the dashboard's page met, into the log
	api.POST("/system/client-log", handleClientLog)

	// GET /api/system/addresses -> {addresses: [{host, port, who, for, without,
	// when, off}], airgapped}: the internet addresses chemOrc and the ELN contact
	api.GET("/system/addresses", handleGetAddresses)
	// POST /api/system/addresses/test {instance} -> {addresses: [... status, text,
	// from], summary}: tries each address once; refused when air-gapped
	api.POST("/system/addresses/test", handleTestAddresses)
	// GET /api/system/log -> the filtered log (run, op, instance, level, since, limit)
	api.GET("/system/log", handleGetLog)

	// GET /api/system/credentials -> whether a copy of the credentials file is kept (no secret)
	api.GET("/system/credentials", handleGetCredentialsStatus)
	// POST /api/system/credentials/download -> the credentials file as a download; never logged. Not a GET: a page of
	// another local program could make the browser download it, with the session's cookie.
	api.POST("/system/credentials/download", handleDownloadCredentials)
	// GET /api/system/credentials/kept -> {kept: [{key, stamp, places, backupKeys, hasPassword, backupsKept}]}: entries of removed instances, no secret
	api.GET("/system/credentials/kept", handleGetKeptCredentials)
	// POST /api/system/credentials/forget {key} -> drops that entry (404 none, 400 an instance's, 409 backups kept here need it)
	api.POST("/system/credentials/forget", handleForgetCredentials)
	// POST /api/system/credentials/acknowledge {version} -> a copy of that version is kept elsewhere
	api.POST("/system/credentials/acknowledge", handleAcknowledgeCredentials)
	// POST /api/system/cron-failures/clear -> forget the failed scheduled jobs shown
	api.POST("/system/cron-failures/clear", handleClearCronFailures)
	// POST /api/system/known-bad-images/clear -> forget the known-bad image notices shown
	api.POST("/system/known-bad-images/clear", handleClearKnownBadImages)

	// GET /api/system/proxy/status -> proxy status
	api.GET("/system/proxy/status", handleGetProxyStatus)

	// POST /api/system/proxy/start -> start proxy
	api.POST("/system/proxy/start", handleStartProxy)

	// POST /api/system/proxy/stop {force} -> stop proxy; 409 {otherContainers}
	// as for remove
	api.POST("/system/proxy/stop", handleStopProxy)

	// POST /api/system/proxy/remove {force} -> take the proxy away; 409
	// {otherContainers} while containers that are not chemOrc's use Traefik
	// and force is not set
	api.POST("/system/proxy/remove", handleRemoveProxy)

	// POST /api/system/proxy/configure -> configure proxy
	api.POST("/system/proxy/configure", handleConfigureProxy)

	// POST /api/system/address-check {address} -> {ok, reason, publicHost}: whether the web
	// address is one an instance may have (core.AddressValidate); for a form
	// that checks as the address is typed. Stores nothing.
	api.POST("/system/address-check", handleCheckAddress)

	// POST /api/system/proxy/certificate/check {certificate, key, chain} -> what
	// the certificate is and what browsers will complain about; 400 when the
	// proxy can't use it. Stores nothing.
	api.POST("/system/proxy/certificate/check", handleCheckProxyCertificate)
}

// registerSignInRoutes registers the routes of the guided Shibboleth and OpenID Connect sign-in.
func registerSignInRoutes(api *marten.Group) {
	// The guided Shibboleth setup (engine/signin/shibboleth-setup.go).
	// GET /api/system/sign-in/shibboleth -> its steps, and those of each instance
	api.GET("/system/sign-in/shibboleth", handleGetShibboleth)
	// POST /api/system/sign-in/shibboleth/idp/check {source | content} -> what the
	// IdP's metadata says, or 400 with the reason it can't be used. Stores nothing.
	api.POST("/system/sign-in/shibboleth/idp/check", handleCheckIdp)
	// POST /api/system/sign-in/shibboleth/apache {apache, elsewhere} -> the Apache
	// the browsers reach; {restartInstances}
	api.POST("/system/sign-in/shibboleth/apache", handleShibbolethApache)
	// POST /api/system/sign-in/shibboleth/off -> take Shibboleth off the Apache;
	// {stillOn}: the instances whose ELN still shows the button
	api.POST("/system/sign-in/shibboleth/off", handleShibbolethOff)
	// POST /api/system/sign-in/shibboleth/idp {source | content, contact, keyBits} -> make
	// the proxy an Apache with Shibboleth for this IdP and start it, or make the
	// files for an Apache of the institution
	api.POST("/system/sign-in/shibboleth/idp", handleSetIdp)
	// GET /api/instances/:name/sign-in/shibboleth/metadata -> the SP metadata, as a file for the IdP
	api.GET("/instances/:name/sign-in/shibboleth/metadata", handleGetSPMetadata)
	// POST /api/instances/:name/sign-in/shibboleth/registration {state: sent | confirmed | ""}
	api.POST("/instances/:name/sign-in/shibboleth/registration", handleShibbolethRegistration)
	// POST /api/instances/:name/sign-in/shibboleth {enable, label, uid, email, first_name, last_name}
	api.POST("/instances/:name/sign-in/shibboleth", handleShibbolethSignIn)
	// POST /api/instances/:name/sign-in/shibboleth/app-id {appId}
	api.POST("/instances/:name/sign-in/shibboleth/app-id", handleShibbolethAppID)
	// POST /api/instances/:name/sign-in/shibboleth/check -> {checks: [{title, ok, text}]}
	api.POST("/instances/:name/sign-in/shibboleth/check", handleCheckShibboleth)

	// The guided OpenID Connect sign-in (engine/signin/oidc-setup.go). The client secret
	// comes only in the body of a request, and is in no answer.
	// GET /api/system/sign-in/oidc -> its steps and texts for each instance
	api.GET("/system/sign-in/oidc", handleGetOIDC)
	// POST /api/instances/:name/sign-in/oidc {label, issuer, clientId, secret} ->
	// {changed}; an empty secret keeps the stored one
	api.POST("/instances/:name/sign-in/oidc", handleOIDCSignIn)
	// POST /api/instances/:name/sign-in/oidc/disable -> {changed}
	api.POST("/instances/:name/sign-in/oidc/disable", handleOIDCDisable)
	// POST /api/instances/:name/sign-in/oidc/test -> {checks: [{title, ok, text}]}
	api.POST("/instances/:name/sign-in/oidc/test", handleOIDCTest)
}

// registerCompanionRoutes registers the routes of Dozzle, the Network Dashboard and the System Dashboard.
func registerCompanionRoutes(api *marten.Group) {
	// GET /api/system/dozzle/status -> dozzle status
	api.GET("/system/dozzle/status", handleWebToolStatus(dozzle.Tool, nil))

	// POST /api/system/dozzle/start -> start dozzle
	api.POST("/system/dozzle/start", handleWebToolAction(dozzle.Tool.Start))

	// POST /api/system/dozzle/stop -> stop dozzle
	api.POST("/system/dozzle/stop", handleWebToolAction(dozzle.Tool.Stop))

	// POST /api/system/dozzle/configure -> configure dozzle
	api.POST("/system/dozzle/configure", handleConfigureDozzle)

	// The Network Dashboard (GoAccess), with the same four endpoints
	api.GET("/system/goaccess/status", handleWebToolStatus(goaccess.Tool, func() marten.M { return marten.M{"anonymize": goaccess.Anonymizes()} }))
	api.POST("/system/goaccess/start", handleWebToolAction(goaccess.Tool.Start))
	api.POST("/system/goaccess/stop", handleWebToolAction(goaccess.Tool.Stop))
	api.POST("/system/goaccess/configure", handleConfigureGoAccess)

	// The System Dashboard (Glances), likewise
	api.GET("/system/glances/status", handleWebToolStatus(glances.Tool, func() marten.M { return marten.M{"limited": glances.Limited()} }))
	api.POST("/system/glances/start", handleWebToolAction(glances.Tool.Start))
	api.POST("/system/glances/stop", handleWebToolAction(glances.Tool.Stop))
	api.POST("/system/glances/configure", handleConfigureGlances)
}

// registerMaintenanceRoutes registers the routes of telemetry, alerts and cleanup.
func registerMaintenanceRoutes(api *marten.Group) {
	// GET /api/system/telemetry -> state and the report that would be sent
	api.GET("/system/telemetry", handleGetTelemetry)

	// POST /api/system/telemetry/enable -> agree to the monthly report
	api.POST("/system/telemetry/enable", handleEnableTelemetry)

	// POST /api/system/telemetry/disable -> withdraw (sends the notice)
	api.POST("/system/telemetry/disable", handleDisableTelemetry)

	// POST /api/system/telemetry/register -> send an e-mail address, alone, for the mailing list
	api.POST("/system/telemetry/register", handleRegisterMailingList)

	// GET /api/system/alerts -> {status, sources}: where alerts about failed scheduled jobs go, and the e-mail settings of the ELNs to start from (no secret)
	api.GET("/system/alerts", handleGetAlerts)
	// POST /api/system/alerts/mail {to, from, host, port, security, username, password, passwordFrom} -> {status, credentials}; alerts by e-mail; passwordFrom is an instance whose ELN has the password
	api.POST("/system/alerts/mail", handleSetAlertMail)
	// POST /api/system/alerts/webhook {url} -> alerts to a webhook
	api.POST("/system/alerts/webhook", handleSetAlertWebhook)
	// POST /api/system/alerts/remove {way: mail|webhook} -> stop them
	api.POST("/system/alerts/remove", handleRemoveAlert)
	// POST /api/system/alerts/test -> send a test alert: {sent: [way], problem}
	api.POST("/system/alerts/test", handleTestAlerts)

	// GET /api/system/cleanup/stale -> list stale resources
	api.GET("/system/cleanup/stale", handleListStaleResources)

	// POST /api/system/cleanup/prune -> prune stale resources ({"ids": [...]}: only those of the shown IDs that are still stale; no ids: all)
	api.POST("/system/cleanup/prune", handlePruneStaleResources)

	// GET /api/system/cleanup/images -> image cleanup candidates (tracked, untracked, kept)
	api.GET("/system/cleanup/images", handleListImageCandidates)

	// GET /api/system/cleanup/retired -> the retired instances, with the space removing them frees
	api.GET("/system/cleanup/retired", handleListRetired)

	// POST /api/system/cleanup/images/remove -> remove the images named by ID ({"ids": [...]})
	api.POST("/system/cleanup/images/remove", handleRemoveImages)
}

// registerAllInstancesRoutes registers restore by replacement and the backups of all instances.
func registerAllInstancesRoutes(api *marten.Group) {
	// POST /api/instances/:name/replace -> restore by replacement:
	// a full snapshot (stamp) or an archive (archiveId) becomes a new
	// instance in place of this one, which is retired
	api.POST("/instances/:name/replace", handleReplaceInstance)

	// GET /api/system/backups/schedule -> the "all instances" backup schedule
	api.GET("/system/backups/schedule", handleGetAllInstancesSchedule)

	// POST /api/system/backups/schedule -> turn jobs of the "all instances" backup schedule off
	api.POST("/system/backups/schedule", handleSetAllInstancesSchedule)

	// POST /api/system/backups/run -> snapshot or archive every instance ({"job": ...})
	api.POST("/system/backups/run", handleRunAllInstances)
}

// registerInstanceRoutes registers the routes that run, patch, back up, copy and inspect an instance.
func registerInstanceRoutes(api *marten.Group) {
	// GET /api/instances/:name -> get instance status
	api.GET("/instances/:name", handleGetInstance)

	// POST /api/instances/:name/start -> start instance
	api.POST("/instances/:name/start", handleStartInstance)

	// POST /api/instances/:name/stop -> stop instance
	api.POST("/instances/:name/stop", handleStopInstance)

	// POST /api/instances/:name/restart -> restart instance
	api.POST("/instances/:name/restart", handleRestartInstance)

	// GET /api/instances/:name/ping -> ping instance
	api.GET("/instances/:name/ping", handlePingInstance)

	// POST /api/instances/:name/reset -> reset the ELN's code (the app volume), data stays
	api.POST("/instances/:name/reset", handleResetInstance)

	// GET /api/instances/:name/patches -> the patches of the instance (`chemotion patch list`)
	api.GET("/instances/:name/patches", handleListPatches)

	// POST /api/instances/:name/patches/add -> add patches (JSON path or repoUrl+shas, or uploaded files)
	api.POST("/instances/:name/patches/add", handleAddPatch)

	// GET /api/instances/:name/patches/available -> the feed patches for the instance (tree)
	api.GET("/instances/:name/patches/available", handleAvailablePatches)

	// POST /api/instances/:name/patches/feed -> apply a feed patch with what it requires
	api.POST("/instances/:name/patches/feed", handleAddFeedPatch)

	// POST /api/instances/:name/patches/revert -> revert one patch
	api.POST("/instances/:name/patches/revert", handleRevertPatch)

	// POST /api/instances/:name/patches/reset -> remove all patches
	api.POST("/instances/:name/patches/reset", handleResetPatches)

	// POST /api/instances/:name/patches/restart -> restart eln and worker to apply patch changes
	api.POST("/instances/:name/patches/restart", handleRestartAfterPatch)

	// POST /api/instances/:name/backup -> take a snapshot or make an archive
	// ({type, portion, verify}); it goes to the remote place of its kind too
	api.POST("/instances/:name/backup", handleBackupInstance)

	// POST /api/instances/from-backup -> a new instance from backup files (`instance new from-backup`), named by givenName in the body
	api.POST("/instances/from-backup", handleRestoreInstance)

	// POST /api/instances/:name/duplicate -> duplicate instance
	api.POST("/instances/:name/duplicate", handleDuplicateInstance)

	// POST /api/instances/:name/upgrade -> upgrade instance ({"use", "action", "startAfter", "noBackup"})
	api.POST("/instances/:name/upgrade", handleUpgradeInstance)

	// POST /api/instances/:name/copy/in -> upload/copy file into instance
	api.POST("/instances/:name/copy/in", handleUploadFile)

	// GET /api/instances/:name/copy/out -> download/copy file out of instance
	api.GET("/instances/:name/copy/out", handleDownloadFile)

	// GET /api/instances/:name/logs -> get service logs
	api.GET("/instances/:name/logs", handleGetServiceLogs)

	// GET /api/instances/:name/logs/dump -> download logs dump
	api.GET("/instances/:name/logs/dump", handleDownloadLogsDump)

	// GET /api/instances/:name/services -> list instance services and status
	api.GET("/instances/:name/services", handleListServices)

	// GET /api/instances/:name/parcel-request/targets -> the ELN versions a parcel request can name
	api.GET("/instances/:name/parcel-request/targets", handleParcelRequestTargets)
	// GET /api/instances/:name/parcel-request?eln_version= -> the parcel request file (`system maintain parcel request`)
	api.GET("/instances/:name/parcel-request", handleParcelRequest)

	// GET /api/instances/:name/console/ws -> websocket console attachment
	api.GET("/instances/:name/console/ws", handleConsoleWebSocket)

	// POST /api/instances/:name/services/:service/toggle -> toggle (enable/disable) an instance service
	api.POST("/instances/:name/services/:service/toggle", handleToggleService)
	// POST /api/instances/:name/services/:service/source -> {source: here|elsewhere|off, address}: where the ELN gets a service
	api.POST("/instances/:name/services/:service/source", handleServiceSource)
	// POST /api/instances/:name/services/sources -> {services: {<service>: {source, address}}}: the same for several, all or none
	api.POST("/instances/:name/services/sources", handleServiceSources)
	// POST /api/instances/:name/services/:service/check -> {address}: asks a server whether it is the service; changes nothing
	api.POST("/instances/:name/services/:service/check", handleServiceCheck)
	// POST /api/instances/:name/services/:service/version -> {target, unsupported}: another image for one service
	api.POST("/instances/:name/services/:service/version", handleServiceVersion)
	// POST /api/instances/:name/services/:service/rollback -> back to previous_image
	api.POST("/instances/:name/services/:service/rollback", handleServiceRollback)
}

// registerSiteRoutes registers the routes of parcels, onboarding, the support bundle, recovery and history.
func registerSiteRoutes(api *marten.Group) {
	// Air-gap parcels (`system maintain parcel`; the request is under /instances/:name/parcel-request).
	// The files are paths on this machine: a parcel is too big to upload.
	api.GET("/system/parcel/download", handleDownloadParcel)
	api.POST("/system/parcel/load", handleLoadParcel)
	api.POST("/system/parcel/import", handleImportParcel)
	api.POST("/system/parcel/export", handleExportParcel)
	api.POST("/system/parcel/image", handleExportImageParcel)
	api.POST("/instances/:name/parcel/upgrade", handleUpgradeFromParcel)

	// The onboarding before the first instance (engine/onboarding.go):
	// GET -> its steps and whether to offer it; POST /:step {"choice": "do"|"skip"}
	// (step: history, dozzle, proxy (skip only), or all (skip only: "Set up later")).
	api.GET("/system/onboarding", handleGetOnboarding)
	api.POST("/system/onboarding/:step", handleOnboardingStep)

	// GET /api/system/support-bundle -> `system maintain support-bundle` as a download
	api.GET("/system/support-bundle", handleDownloadSupportBundle)

	// Whole-site recovery (`instance new from-backup --scan`, `--archive-location`):
	// GET /api/system/recovery/storages -> the storages an archive location can be at, for the form
	api.GET("/system/recovery/storages", handleRecoveryStorages)
	// POST /api/system/recovery/scan -> {folder} or {kind, location, variables, keyFile, password}: the instances found, nothing changed
	api.POST("/system/recovery/scan", handleRecoveryScan)
	// POST /api/system/recovery/run -> the same place again, with {instances, stamps, recreateSchedules, copyBackups, keyPaths, adoptInstallation}
	api.POST("/system/recovery/run", handleRecoveryRun)

	// The history of chemOrc's own files (`system history`)
	api.GET("/system/history", handleGetHistory)
	api.GET("/system/history/show", handleShowHistory)
	api.GET("/system/history/diff", handleDiffHistory)
	api.POST("/system/history/enable", handleEnableHistory)
	api.POST("/system/history/disable", handleDisableHistory)
	api.POST("/system/history/prune", handlePruneHistory)
	api.POST("/system/history/restore", handleRestoreHistory)
}

// registerInstanceSettingsRoutes registers the routes of an instance's address, health, privileges and networks.
func registerInstanceSettingsRoutes(api *marten.Group) {
	// GET /api/instances/:name/address -> the address the instance is reached at
	api.GET("/instances/:name/address", handleGetAddress)

	// POST /api/instances/:name/address -> {address}: change it (`instance settings address`)
	api.POST("/instances/:name/address", handleSetAddress)
	// POST /api/instances/:name/proxy-routing {routed} -> the address answer:
	// route the instance through chemOrc's reverse proxy, or keep it out
	// (`instance settings address --route`, `--no-route`); a running instance needs a restart
	api.POST("/instances/:name/proxy-routing", handleSetProxyRouting)

	// GET /api/instances/:name/health -> services, background jobs, disk, and the problems found (`instance check status`)
	api.GET("/instances/:name/health", handleGetHealth)

	// GET /api/instances/:name/privileges -> minimal or standard (instances.<name>.privileges; the keys in compose.orc.yml)
	api.GET("/instances/:name/privileges", handleGetPrivileges)

	// POST /api/instances/:name/privileges -> {level: minimal|standard}: record it and write compose.orc.yml
	api.POST("/instances/:name/privileges", handleSetPrivileges)

	// GET /api/instances/:name/networks -> shared or per-link (instances.<name>.networks)
	api.GET("/instances/:name/networks", handleGetNetworks)

	// POST /api/instances/:name/networks -> {mode: shared|per-link}: switch and write compose.orc.yml
	api.POST("/instances/:name/networks", handleSetNetworks)
}

// registerBackupRoutes registers the routes of an instance's backups and their places.
func registerBackupRoutes(api *marten.Group) {
	// GET /api/instances/:name/backups -> get list of backups with retention info
	// (?type=archive: the restic snapshots; ?type=restorable: the complete
	// snapshots a rollback can restore, newest first; ?type=remote-snapshot,
	// remote-archive: what is at the remote place of the kind)
	api.GET("/instances/:name/backups", handleGetBackups)

	// GET /api/instances/:name/backups/verify -> the recorded results of the last verifications, by key
	api.GET("/instances/:name/backups/verify", handleGetBackupVerifications)

	// POST /api/instances/:name/backups/verify -> {target}: read a snapshot set or the archive through; the result
	api.POST("/instances/:name/backups/verify", handleVerifyBackup)

	// POST /api/instances/:name/backups/prune -> prune older backups matching retention policy
	api.POST("/instances/:name/backups/prune", handlePruneBackups)

	// GET /api/instances/:name/backups/schedule -> get backup schedule configuration
	api.GET("/instances/:name/backups/schedule", handleGetBackupSchedule)

	// POST /api/instances/:name/backups/schedule -> set backup schedule configuration
	api.POST("/instances/:name/backups/schedule", handleSetBackupSchedule)

	// GET /api/instances/:name/backups/retention?place= -> what a prune of the place keeps (default snapshot-local), whether it is its own, and the defaults
	api.GET("/instances/:name/backups/retention", handleGetBackupRetention)

	// POST /api/instances/:name/backups/retention?place= -> {keepDays, keepWeekly, keepMonthly}
	api.POST("/instances/:name/backups/retention", handleSetBackupRetention)

	// GET /api/instances/:name/backups/encryption -> on or off, the key id, whether the key is here, the key-loss warning
	api.GET("/instances/:name/backups/encryption", handleGetBackupEncryption)

	// POST /api/instances/:name/backups/encryption -> {enabled, newKey, iUnderstandKeyLoss}: switch it on or off
	api.POST("/instances/:name/backups/encryption", handleSetBackupEncryption)

	// GET /api/instances/:name/backups/location?kind= -> where the snapshots or archives (the default) are, and the storages to choose from
	api.GET("/instances/:name/backups/location", handleGetPlace)

	// POST /api/instances/:name/backups/location/test -> {kind, location, variables, keyFile, password}: try it, change nothing
	api.POST("/instances/:name/backups/location/test", handleTestPlace)

	// POST /api/instances/:name/backups/location -> the same, with takeOver and local: keep the snapshots or archives there; 409 + confirm when they are another instance's
	api.POST("/instances/:name/backups/location", handleSetPlace)

	// DELETE /api/instances/:name/backups/location?kind= -> keep the snapshots or archives in the instance's folder only again
	api.DELETE("/instances/:name/backups/location", handleRemovePlace)

	// POST /api/instances/:name/backups/location/local -> {kind, local}: keep them here and at the remote place, or only there
	api.POST("/instances/:name/backups/location/local", handleSetPlaceKeepLocal)

	// GET /api/instances/:name/backups/folder?kind= -> the folder on this computer of the snapshots or archives (the default), whether it is chosen, what it holds
	api.GET("/instances/:name/backups/folder", handleGetLocalFolder)

	// POST /api/instances/:name/backups/folder/check -> {kind, path}: try the folder, say what moves and the warnings; change nothing
	api.POST("/instances/:name/backups/folder/check", handleCheckLocalFolder)

	// POST /api/instances/:name/backups/folder -> {kind, path ("" for the instance's own), move}: keep them there, moving them; 409 + confirm "move" with the change when move is not set
	api.POST("/instances/:name/backups/folder", handleSetLocalFolder)
}

// registerConfigRoutes registers the routes of an instance's configuration files and settings.
func registerConfigRoutes(api *marten.Group) {
	// GET /api/instances/:name/configs -> list the editable configuration files (the files of the optional services, .env and the welcome message) and their status
	api.GET("/instances/:name/configs", handleListConfigs)

	// GET /api/instances/:name/configs/file -> get content of a configuration file
	api.GET("/instances/:name/configs/file", handleGetConfig)

	// POST /api/instances/:name/configs/file -> save a configuration file
	api.POST("/instances/:name/configs/file", handleSaveConfig)

	// DELETE /api/instances/:name/configs/file -> delete a configuration file
	api.DELETE("/instances/:name/configs/file", handleDeleteConfig)

	// GET /api/instances/:name/config/:kind -> get structured config (one of
	// spectra/converter/ketcher_service/indigo_service/sds_text_service/env;
	// any other kind is a 400)
	api.GET("/instances/:name/config/:kind", handleGetStructuredConfig)

	// GET /api/instances/:name/env-settings -> the known settings of .env in
	// groups, each with its title, explanation, allowed values and what the
	// file has now (never a password), and warnings about what doesn't fit
	api.GET("/instances/:name/env-settings", handleGetEnvSettings)

	// POST /api/instances/:name/env-settings -> {values: {NAME: value}} save
	// several of them; nothing is saved when one can't be used (400)
	api.POST("/instances/:name/env-settings", handleSetEnvSettings)

	// POST /api/instances/:name/env-settings/test-mail -> {to, values} send a
	// test e-mail with the saved mail settings and the values given over them;
	// nothing is saved. 422 with the reason when it was not sent
	api.POST("/instances/:name/env-settings/test-mail", handleTestMail)

	// GET /api/instances/:name/config/:kind/sections -> {"shared": {...},
	// "production": {...}}: a YAML file's two sections side by side (.env: 400)
	api.GET("/instances/:name/config/:kind/sections", handleGetConfigSections)

	// GET /api/instances/:name/config/:kind/image-keys -> {"keys": [...],
	// "shared": [...], "production": [...]}: the keys the image's own file has,
	// in all and per section (the others have nothing to be reset to)
	api.GET("/instances/:name/config/:kind/image-keys", handleGetImageKeys)

	// POST /api/instances/:name/config/:kind -> {key, value, section?} set one
	// key within a structured config kind, in a chosen section (shared or
	// production; a bad section is a 400)
	api.POST("/instances/:name/config/:kind", handleSetStructuredConfig)

	// DELETE /api/instances/:name/config/:kind?key=<dottedKey>[&section=<name>]
	// -> give one key of a structured config kind the image's value back, in
	// all sections or only the one named
	api.DELETE("/instances/:name/config/:kind", handleDeleteStructuredConfig)
}

// registerWorkspaceRoutes registers the routes of the files in the work folder.
func registerWorkspaceRoutes(api *marten.Group) {
	// GET /api/workspace/files -> list all files in workspace (an instance folder's entries carry "instance", the name the copy routes take)
	api.GET("/workspace/files", handleListWorkspaceFiles)

	// GET /api/workspace/file -> get content of a workspace file
	api.GET("/workspace/file", handleGetWorkspaceFile)

	// POST /api/workspace/file -> save a workspace file
	api.POST("/workspace/file", handleSaveWorkspaceFile)
}

// registerUserRoutes registers the routes of an instance's users.
func registerUserRoutes(api *marten.Group) {
	// GET /api/instances/:name/users -> list users
	api.GET("/instances/:name/users", handleListUsers)

	// POST /api/instances/:name/users -> create user
	api.POST("/instances/:name/users", handleCreateUser)

	// The :user of the routes below is the email address or the abbreviation
	// of an existing user (an address when it has an "@"); 404 when no user
	// of the instance has it, 409 with the "matches" when several do.
	//
	// GET /api/instances/:name/users/:user -> get user details
	api.GET("/instances/:name/users/:user", handleGetUserDetails)

	// PUT /api/instances/:name/users/:user -> update user details
	api.PUT("/instances/:name/users/:user", handleUpdateUser)

	// POST /api/instances/:name/users/:user/unlock -> unlock user
	api.POST("/instances/:name/users/:user/unlock", handleUnlockUser)
	// POST /api/instances/:name/users/:user/reset-2fa -> switch off two-factor sign-in
	api.POST("/instances/:name/users/:user/reset-2fa", handleResetTwoFactor)

	// DELETE /api/instances/:name/users/:user -> delete user
	api.DELETE("/instances/:name/users/:user", handleDeleteUser)
}

// staticOrIndex serves a file of the dashboard, and the start page for any
// other address (the page's own routes): never a folder's listing, and the
// request it was given is left as it was.
func staticOrIndex(site fs.FS) func(c *marten.Ctx) error {
	fileServer := http.FileServer(http.FS(site))
	return func(c *marten.Ctx) error {
		if strings.HasPrefix(c.Request.URL.Path, "/api") {
			return c.NotFound("API endpoint not found")
		}
		name := strings.TrimPrefix(c.Request.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		req := c.Request
		if info, err := fs.Stat(site, name); err != nil || info.IsDir() {
			// the page's own routes, and a folder: the start page
			req = c.Request.Clone(c.Request.Context())
			req.URL.Path = "/"
		}
		fileServer.ServeHTTP(c.Writer, req)
		return nil
	}
}

// rawJSONError answers status with a JSON body written as it is, for the
// places that answer before any handler (the guards of the server).
func rawJSONError(c *marten.Ctx, status int, body string) {
	c.Writer.Header().Set("Content-Type", "application/json")
	c.Status(status)
	_, _ = c.Writer.Write([]byte(body))
}
