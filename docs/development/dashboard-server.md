# The dashboard: server and page

The server behind the dashboard, with its operations and sign-in, and the Svelte page.

## The GUI server: idle-shutdown, session state, and the single-operation gate

The GUI's HTTP layer (`api/api.go`, built on Marten) is **not a standing service**.
It starts only when `chemOrc gui` or `chemOrc gui headless` runs, binds to
`127.0.0.1` by default, and shuts itself down automatically:

- **Idle-shutdown** (`api/api-lifecycle.go`'s `startIdleMonitor`) — a 10-second ticker checks
  time since `lastActivity` (bumped by a request-tracking middleware on every
  `/api/*` request except the `/api/instances` reconnect-ping poll, and by
  `trackActiveOp`/`recordActivity` around long-running operations) plus whether any
  operation is currently tracked as active (`activeOps` — a request that started
  before the idle window closed keeps the server alive even if it's still running).
  After 5 minutes idle with nothing active, `Shutdown()` is called (`idleShutdownDue`); `gui headless` starts the
  server with `api.StartHeadless`, which runs no idle monitor at all. Disabled
  entirely when the global log level is debug or lower (`--debug` sets trace), so a developer actively
  working against the server doesn't get kicked.
- **`Shutdown()`** (`api/api-lifecycle.go`; a call before the server listens, e.g. a
  signal during startup, is remembered and `Start` then returns at once) calls
  `srv.Shutdown(ctx)` with a 5s drain timeout rather than
  `os.Exit` — this makes `ListenAndServe` return `http.ErrServerClosed` (mapped to
  `nil`), so `api.Start`'s caller (`cli/gui.go`'s `RunE`) returns normally and every
  deferred cleanup (the GUI lock file, `gui_state` removal — see below) still runs.
  It's the single shutdown path used by the idle monitor, `/api/shutdown`, and the
  CLI's own `SIGINT`/`SIGTERM` handler.
- **GUI process lock** (`core.AcquireGUILock`, `core/file-lock.go`) — a
  non-blocking OS file lock on `.chem_orc.lock`, preventing two GUI server
  instances from being started against the same working directory concurrently.
  **CLI commands that may change `chem_orc.yml` take the same lock** for their whole
  run (`core.AcquireConfigLock`, from `cli/config-lock.go`'s `lockConfigFor` in the root
  pre-run, before the `menuDepth` guard so menu-dispatched commands are checked too;
  released when the top-level `Execute` returns). Reason: the dashboard loads
  `chem_orc.yml` once and writes its whole in-memory copy back on every change, so a
  concurrent CLI change would be silently undone. Commands are writers unless marked
  `readOnly` where they are defined (`cli/command-traits.go`; `TestCommandTraitsSnapshot`
  lists the traits of every command); `gui`/`gui headless`
  take the lock themselves (through `AcquireConfigLock`, so `HoldsConfigLock` is true in
  the dashboard process); dry runs don't lock. `WriteConfig` itself refuses
  (`ErrConfigLocked`) while another process holds the lock, so no path can undo the
  dashboard's copy; bookkeeping that runs in every command (`AutoCheckUpdate`,
  `WriteConfigIfUnlocked`) just skips its write then.
- **A configuration that changed meanwhile** — a menu may stay open for hours, and a
  scheduled backup may wait for a restore to finish. Once the locks are held,
  `RefreshConfig` compares the file with what this process last read or wrote
  (`SafeViper.ChangedOnDisk`) and reads it again when it is another one; a command picked
  from a menu whose instance is gone ends there. `WriteConfig` without the lock refuses
  to write an old copy over a newer file. The file itself is replaced whole
  (`WriteFileAtomic`), as are the state file and the compose files chemOrc writes.
- **Operation lock** (`core.AcquireOpsLock`, `core/ops-lock.go`, file
  `.chem_orc.ops.lock`) — held while chemOrc changes Docker state or instance files: by
  every config-changing CLI command for its whole run (taken in `lockConfigFor` after
  the config lock, waiting up to `core.OpsLockWait`), and by the dashboard per
  operation (`beginOperation`, no wait: the frontend shows "busy"). The backup commands
  cron runs (marked `backupJob`: `instance backup snapshot`, `instance backup archive`, `instance backup prune`)
  are allowed to run without the config lock while the dashboard holds it, and rely on
  the operation lock alone; that's why it's separate from `.chem_orc.lock`. It's one lock
  per folder, not per instance: simpler, and a backup at worst waits for an action on
  another instance. The workspace API refuses to save `chem_orc.yml` (403 — not 409, which the frontend reserves for "another operation is running") for
  the same reason.
- **Secrets in files and logs** — `chem_orc.yml` can hold the GUI session token
  (`gui_state`) and holds the installation key, so every writer leaves it and its
  `chem_orc.debug.yml` copy at mode `0600`
  (`core.PrivateFileMode`/`core.RestrictToOwner`; `os.WriteFile` and Viper only apply a
  mode when they *create* a file, hence the explicit chmod). Messages that must show the
  user a token (dashboard URL, headless connect command) go through
  `core.InfoWithSecret`: full text on the console, `<redacted>` in `logs/chem_orc.log` — which
  the dashboard's system maintain files view serves.
- **`core/gui-state.go`** — `gui headless` writes its port and current session
  token into a `gui_state` section of the shared `~/.chemorc_state` file (mode
  `0600` on the whole file, since it can hold a token — see `core/chemorc-state.go`;
  it is a section, so that another service can have its own in the same file). This exists specifically so `gui connect`
  (the SSH-tunnel client, `cli/gui-connect.go`) can resolve an active session with a fixed
  `cat "$HOME/.chemorc_state"` over SSH — the previous approach used
  `pgrep`/`pwdx` process discovery, which was fragile, Linux-only, and could match
  any unrelated process whose command line happened to contain "headless". The
  same `gui_state` block is also mirrored into `chem_orc.yml` for older/alternate
  discovery, and both are cleaned up via `core.ClearGUIState()`/
  `core.RemoveGUIStateFile()` on normal shutdown *and* at the start of the next
  `gui headless` run (in case the previous run was `SIGKILL`ed and never got to
  clean up). `ClearGUIState` takes the same write-lock `WriteConfig` uses, since a raw
  read/modify/write of the config file would race concurrent config writes from
  other requests.

### The single-operation gate (`api/operations.go`)

The GUI is deliberately single-operation: **every mutating `/api` request** must
acquire a process-wide gate (a buffered `chan struct{}` of size 1) before its
handler runs; a second mutating request arriving while one is in flight gets an
immediate `409 Conflict` with `{"status":"busy","operation":"<method> <path>"}`
rather than queueing. The frontend responds by showing a blocking overlay instead of
allowing concurrent docker operations to race each other. `GET`s and `OPTIONS` are exempt, and
so are the requests in `gateExemptPaths` and `gateExemptPrefixes` (signing in, shutting
down, cancelling a download, acknowledging a notice, the onboarding's answers), so status reads
and login stay live while a long operation (start/stop/upgrade/restore, ...) streams its output to
another tab. `GET /api/operations/current` lets a client (e.g. after a page reload)
discover an in-flight operation instead of assuming none is running.

The same answer says what the operation is doing, for the page that waits: `title` (from
`operationTitles`, by route; `TestEveryOperationHasATitle` wants one for every changing route),
`step`, `done` of `total`, `seconds` since it started, and `lines`, the end of what its Docker
commands printed (without secrets). Core feeds it through `core/progress.go`: a
`TimeStep` is a step, a loop over equal things calls `ProgressCount` (which is a message in the
CLI as well), and `CallVirtualizerDir` passes on the output. The dashboard asks once a second
(`operation-progress.svelte.js`) and shows it in `OperationProgress.svelte`.

**Downloads of images** (`core/pull-watch.go`) have no time limit, but every `docker pull`
and `compose pull` that goes through `CallVirtualizerDir` is watched:

- After `PullStallAfter` without progress one warning says so (console and log) and the download
  goes on. Progress is a line it has not printed before; spinners and running times don't count,
  unpacking always does. `docker pull` says how far a layer is only on a terminal, so it gets one of
  its own, and what it draws becomes plain lines.
- Ctrl-C, `SIGTERM`, or `POST /operations/current/cancel-pull` (outside the gate, since it ends what
  holds it) interrupts the Docker command, and kills it after `PullCancelGrace`. The result is
  `ErrPullCancelled`. Whoever pulls must stop there: the CLI then ends with "Cancelled.", the API's
  error has `"cancelled": true`.
- Pull before you change anything, so that a cancel leaves everything as it was. `compose up` would
  download missing images itself, half-way through its work: call `PullMissing` before it.

`GET /operations/current` has `pulling` (the button **Cancel pull** shows) and `notice` (the
standstill).

**Setup after the request** (`api/instance-setup.go`). `POST /instances` with `"background": true`
makes the instance with `NewInstance.DeferSetup` (everything but the download of the images and
`compose up --no-start`), answers, and starts a goroutine that asks for the gate like a request
would (it waits while another operation holds it), runs `engine.InstanceSetup` (pull the missing
images, make the containers) and, if `"start"` is true, `engine.InstanceStart` (absent, the
instance stays off: the dashboard never asks for the start). An `"admin"` account is kept in
memory (`adminSetups`) and applied with the user update of the default admin once the instance
has started from this server, at the end of the setup with `"start"`, else by a background job
after the first `POST :i/start` or `restart` (`afterStartFromDashboard`, which waits for the gate
and never fails the start); it is reported as `admin`/`adminError` of the setup state, dropped
with the instance, and gone with a server restart. Its state
(`waiting`, `downloading`, `starting`, `failed` with the error, else `none`) is kept in memory and
read with `GET /instances/{name}/setup`; `POST` on the same path runs it again after a failure. The
progress is the one of `/operations/current`. A dashboard that stops meanwhile loses the state, not
the instance: turning it on downloads what is missing. A dry run describes the setup and starts no
goroutine. Services left out (`"skipServices"`) are made like services turned off later, so their
images are never asked for.

This gate is a *separate concern* from `SafeViper` ([Global state](architecture.md#global-state-coreconf-workdir-and-why-safeviper-exists)) — it exists to keep two
docker-affecting operations from overlapping each other, not to protect `Conf`
itself. Wrapping every `/api` request (including GETs) in the gate for its entire
duration would cause the "connection lost" problem described in [Global state](architecture.md#global-state-coreconf-workdir-and-why-safeviper-exists), so the gate
covers mutations only and `SafeViper` protects `Conf` directly.

The same middleware records each operation in the history of chemOrc's files (see
"History of chemOrc's files" in [Execution and error-handling conventions](architecture.md#execution-and-error-handling-conventions)): `history.HistoryBeforeAction` once the gate is
held, `history.HistoryRecord` just before it is released.

### Auth: four-word tokens, session cookies, and the `/api/shutdown` fallback

`api/token.go` generates the pairing token: **four dash-linked words** drawn from the
embedded EFF Short Wordlist (`api/wordlist.txt`, CC-BY 3.0 — stripped of its
original dice-roll indices and of "yo-yo", whose dash broke the four-word shape; 1295
words, guarded by `TestWordlistHasNoSeparatorsOrDuplicates`) via `crypto/rand`
rejection sampling (no modulo bias), e.g. `acid-zoom-crane-jolt` (~41 bits of entropy). `GenerateToken` **fails
outright** if the system RNG is unavailable rather than falling back to anything
weaker/guessable. The token can instead be pre-set by an operator via
`--token`/`SetToken` (minimum 16 characters) — required if the server is
listening on all addresses (`--insecure`; `api.Start` refuses a non-loopback host unless the
token was given explicitly — tracked in `tokenExplicit`, since a generated four-word
token is itself always 16+ characters and a length check alone never fired). Tokens expire after `TokenTTL` (24h) — `tokenExpired()`
rejects them regardless of validity once that TTL has passed, so a long-forgotten
headless server session token isn't valid forever.

Every `/api/*` request (except `/api/auth/exchange` itself and the CORS preflight)
must present the token (or the session id) as `Authorization: Bearer <token>` or `?token=` —
**or** a valid session cookie. `POST /api/auth/exchange` (`handleExchangeToken`) is how a
browser gets the cookie: given the raw token in the request body, it validates it,
then issues a **separate, independently-random session id** (`sessionCookieToken`,
16 random bytes) as an `httpOnly`, `SameSite=Strict` cookie named `chemorc_session`.
The answer carries the same id (`session`): the page keeps it in memory and sends it as a
bearer, as some browsers store no `Secure` cookie of a local http address.
This is deliberately decoupled from the pairing token itself — a leaked cookie must
not disclose the reusable token, and vice versa. From the browser side
(`frontend/src/App.svelte`): the dashboard opens with `?token=<four-word-token>` in
the URL, exchanges it for the cookie on mount, then immediately strips the token
from the URL bar (`history.replaceState`) so it's never persisted in browser
history/bookmarks — every request after that authenticates with the session id, never with the token.

**Login code** (`api/login-code.go`): `gui` and `gui connect` start the browser with a
one-time code in place of the token, as a command line can be read by every user of the
machine. `NewLoginCode` makes it (128 random bits, `LoginCodeTTL`, one at a time),
`POST /api/auth/login-code` hands one to a client that has the token (`gui connect`), and
`/api/auth/exchange` takes it once. It is no credential anywhere else. For the same reason the
server's token can come from `CHEMORC_SERVER_TOKEN` (`ServerTokenEnv`), which chemOrc removes
from its environment once read.

**Per-IP lockout** (`api/token.go`): each IP has a budget of 10 auth failures per
minute; using it up locks the IP out for 30 s, doubling with each further lockout up
to 15 min, and the escalation is forgotten after an hour without a lockout. Lockout
and token expiry are checked before any token comparison on every `/api` path,
`/api/shutdown` included (comparing first would let a correct guess shut the
server down even during a lockout — an unlimited-rate oracle). This is a hard
cooldown rather than a per-request sleep because a sleep-based throttle is trivially
bypassed by concurrent requests. It is a per-minute budget, not a "reset after 5 s
without a failure" decay, because an attacker could pace around such a decay (9
guesses, a 5 s pause, repeat) without ever being locked out. The budget also covers
a stale browser tab retrying its ~10 s status poll with an old token: it makes 6
failures a minute and never locks the user out of their own dashboard (if
failures never expired, such a tab would re-arm a near-maximum lockout forever).

**`/api/shutdown`** accepts `Authorization: Bearer`/`?token=` against `APIToken`, as
every other endpoint does, and **also** the session cookie as a fallback authorization
path. The fallback exists to support the GUI's "Logout" button
(`frontend/src/lib/state/session.js`'s `logout`): logout is implemented as killing the
whole chemOrc server process (the same graceful `Shutdown()` path a `Ctrl-C` on the server uses; `gui connect`'s Ctrl-C does not call it), and a client that only ever exchanged its one-time token (the
common case — the raw token is stripped from the URL immediately after exchange and
never otherwise persisted) has no Bearer/query token left to send after a page
reload, only the httpOnly cookie the browser still holds. Without this fallback,
Logout would be unusable after any reload.

### Origin/CORS and CSWSH

`requestGuard` (`api/csrf.go`, modelled on ChemDesktop's `WithCSRFGuard`) runs before
authentication on every request, so a refused request never counts as a failed login:

- **Exact own origin.** An `Origin` header must name the origin the request was sent
  to (`http(s)://` + the `Host` header); anything else gets `403`, and no CORS header
  is ever granted. Every port of `localhost` is a different origin: a page on another
  local port (an ELN, Dozzle, a dev server) must not drive the dashboard, and the
  `SameSite=Strict` cookie doesn't stop it (sites ignore ports). The WebSocket
  console upgrader (`api/instance-console-pty.go`) uses the same check (CSWSH). Requests
  without `Origin` (curl, `gui connect`) pass. "Own origin" is the `Host` rather than
  the bound address because the browser may reach the server through an SSH tunnel
  or the vite dev proxy on another port (the dev proxy therefore keeps the browser's
  `Host`, `changeOrigin: false`).
- **Host.** While bound to loopback, the `Host` must be a loopback name
  (`localhost`, `127.0.0.1`, `[::1]`, any port) — against DNS rebinding.
- **CSRF header.** With a token set, a state-changing `/api` request (not GET/HEAD)
  needs `X-Requested-With: chemOrc` (`core.GUIRequestHeader`; the dashboard adds it to
  every API call, `frontend/src/lib/util/api-headers.js`) or a Bearer token: a form post or
  `no-cors` fetch can't add either, and the session cookie alone isn't enough.
- **Headers.** `X-Frame-Options: DENY`, `frame-ancestors 'none'`,
  `Referrer-Policy: no-referrer` (the first page load carries `?token=`), and
  `Cache-Control: no-store` on `/api`.

### Proxied tools: the web plugins and Traefik's dashboard

`api/tool-proxy.go` serves the local web tools under the dashboard's own origin with
`net/http/httputil.ReverseProxy`, so a browser that reaches the dashboard (locally, on a
headless server's address, or through `gui connect`'s one tunnel) reaches them too:

- **`/dozzle/`** → `127.0.0.1:<Dozzle's port>` (read from its compose file, as
  `webtool.Tool.Port` does). Dozzle's compose file sets `DOZZLE_BASE=/dozzle`
  (`core.DozzleBasePath`; Dozzle mounts its whole router, pages, assets, API and
  streams under it), so the path goes upstream unchanged. Dozzle publishes on `127.0.0.1`
  only.
- **`/goaccess/`** is the report page GoAccess writes (`goaccess/report/index.html`), served as a
  file by `serveNetworkDashboard` with one change: the address of its WebSocket becomes a
  JavaScript expression of the browser's own address, so it works behind `gui connect` and HTTPS.
  Only `/goaccess/ws` goes to `127.0.0.1:<port>`, with the Origin `core.GoAccessOrigin`, the only
  one GoAccess accepts (`--origin`). Until there is something to show, the page says what is
  missing (a proxy, a visit) and loads itself again.
- **`/glances/`** → `127.0.0.1:<port>`; Glances serves under that prefix itself (`url_prefix`). It answers
  the host `core.ToolHost` only (`webui_allowed_hosts`), which the proxy sends in place of the
  browser's. Only `GET` and `HEAD` go through, and the `POST`s of its page that change nothing on the
  machine (`glancesWrites`).
- **`/traefik/`** → `127.0.0.1:proxy.TraefikDashboardPort`, only while Traefik is the
  configured proxy (`DetectProxyType`, a file read). Traefik's `api.basePath` cannot be
  combined with `api.insecure`, so the prefix is stripped instead and sent as
  `X-Forwarded-Prefix` (Traefik's `/` redirect honours it); the proxy also puts it in front
  of any other root-relative `Location`, sends `/traefik/` itself to `/traefik/dashboard/`,
  and rewrites the dashboard page's `window.APIUrl` (Traefik's own `"/api/"`) to
  `/traefik/api/` (the page's assets are relative and its router uses the URL hash, so
  nothing else names a path).
- The upstreams are fixed (`dozzleUpstream`/`traefikUpstream`, also the tests' seams): host
  `127.0.0.1`, a port chemOrc configured; nothing in a request chooses the target. The
  transport ignores HTTP proxy variables.
- **Authentication**: the auth middleware covers both prefixes like `/api` (pairing token
  as Bearer or `?token=`, or the `chemorc_session` cookie, which has `Path=/` and so
  comes along in a new tab opened from the dashboard). A tool request without it gets
  `401` with a page that links to the dashboard's sign-in. Only a presented token counts
  as a failed login there: a Dozzle tab keeps reconnecting with a stale cookie after the
  dashboard restarted, and must not lock its own user out (the cookie's session id is
  128 random bits, nothing to guess). The guard's own-origin and Host checks apply
  unchanged; the CSRF header is required only under `/api` (Dozzle's own scripts don't
  send it; a cross-site form can't carry the `SameSite=Strict` cookie).
- **Credentials stay here**: `Authorization`, the chemOrc request header, the session
  cookie and `?token=` are removed before a request goes upstream, and a `Set-Cookie` of
  `chemorc_session` from a tool is dropped. The browser's `Host` is kept (Dozzle's
  WebSocket checks `Origin` against it).
- **Streams**: `FlushInterval: -1` writes every chunk through at once (Dozzle's logs and
  events are server-sent events); WebSocket upgrades (Dozzle's shell, when enabled) go
  through `ReverseProxy`'s upgrade handling, which reaches the connection through
  `refWriter`'s `Unwrap`/`Hijack`. An open stream counts as an active operation, so the
  local dashboard's idle shutdown waits for it. `refWriter` adds its `ref` only to `/api`
  bodies; a tool's error bodies stay its own.
- **Answers of its own**: a tool that isn't configured (Dozzle) or isn't the proxy
  (Traefik) gets a plain `404` saying so; one that doesn't answer a plain `502`. Logged:
  each page or stream opened at debug, an unreachable tool at warn (no query, no
  credentials).

## Frontend architecture (Svelte 5 dashboard)

`frontend/` is a Svelte 5 + Vite single-page app, built to a static bundle and
embedded into the Go binary via `main.go`'s `//go:embed all:frontend/dist`
(`api.FrontendDistFS`, served by the `api` package — the frontend never talks to
anything but this same process's REST API and its WebSocket console endpoint).

### Domain state modules: the `create*State`/`create*Controller` pattern

`App.svelte` makes the page: it creates the state modules, starts the dashboard
(`initialize`, `initDashboard`), decides which page is shown and what opening it reads
(`navigateTo`), clears everything at log-out (`clearSessionData`) and lays the page out.
What has a concern of its own is a module in `lib/state/` or `lib/util/`:

| Module | What it holds |
|---|---|
| `feedback.svelte.js` | the green and the red message and whether a request is on its way; its `notify` is what every module reports through |
| `session.js` | the token exchange, log-out, and whether the server answers |
| `api.js` (`lib/state/`) | the dashboard's API client, the only caller of `fetch` (`apiFetch`, `getJSON`, `sendJSON`, `instancePath`): session headers, reachability, the "busy" answer, failed calls to the server's log |
| `operation-watch.svelte.js` | whether an operation holds the page, its own or another session's; hands over the background jobs |
| `operation-progress.svelte.js` | what the running operation is doing |
| `selected-instance.svelte.js` | the instance shown: name, status, and switching to another one |
| `instance-areas.svelte.js` | what the Instance page shows of it: services, configuration files, health, privileges, networks, address |
| `instance-actions.js` | start, stop, create, remove, restore, duplicate, upgrade |
| `instance-setup.svelte.js`, `admin-follow-up.js` | the download of a new instance's images, and its admin account |
| `dialogs.svelte.js` | which dialogs are open and which one Escape closes |
| `instance-forms.svelte.js`, `command-log.svelte.js` | what is typed into the dialogs that act on an instance; the output of a command |
| `host-info.svelte.js`, `credentials-notice.svelte.js` | the host's details and the notices about it |
| `logs-page.svelte.js`, `hash-links.js` | what the Logs page shows, and the links `#logs/…` and `#backups` |
| `run-request.js` (`lib/util/`) | how an action begins and ends: running, the messages cleared, an error shown |
| `system-settings.svelte.js` | the Plugins and Advanced pages, joined from `proxy-settings`, `cleanup`, `telemetry`, `web-tool` and the sign-in guides |
| `system-tools.svelte.js` | the history (Advanced), the support bundle (Help), the parcels (Isolated Installations), the logins removed instances left (Instance) |
| `chemorc-update`, `onboarding`, `workspace`, `users`, `recover-site` (`.svelte.js`) | one page or dialog each |
| `backups.svelte.js` | the Backups page, joined with `backup-schedule`, `backup-retention` and `backup-encryption` |

A switch of the instance numbers itself (`switchRun`), and so does every read of an area
(`createAreaFetcher` in `load-state.svelte.js`): an answer that comes after another instance
was chosen is dropped. App itself uses full Svelte 5 runes (`$state`/`$derived`), without
mixing in the legacy reactive-declaration style.

Every domain follows the same shape: a plain (non-Svelte-file) `.js`/
`.svelte.js` module exporting one factory function:

```js
// frontend/src/lib/state/system-settings.svelte.js
export function createSettingsState({ notify, onInstancesChanged, isReady }) { ... }
// frontend/src/lib/state/instance-actions.js
export function createInstanceActionsController({ notify, bindings, callbacks }) { ... }
```

`App.svelte` calls each factory once at the top level. The `.svelte.js` extension (vs.
plain `.js`) is Svelte 5's convention for a module that itself uses runes (`$state`): such a
module holds its own reactive state and shows it through getters, so its object is passed on
whole and never destructured (that would read the state once). `services-configs.js`,
`privileges.js`, `networks.js`, `instance-actions.js` and `session.js` are plain controllers
(functions + callbacks, no runes of their own) that read and write the state of another
module, or of `App.svelte`, through `bindings`: small getter/setter objects given to the
factory. A module that needs one made later takes a function (`getSelectedInstance`), which
is only called once the page runs.

### Components (`frontend/src/lib/views/*.svelte`, `frontend/src/lib/components/*.svelte`)

View components, one per tab of the rail (`currentPage` in `App.svelte`): `GettingStartedView`
(the first steps of a new installation), `InstanceView`
(the Instance tab: header with the count of services, and the Operations list of `OpEntry`
rows, the `.env` and the welcome message among them, each with an `InfoTip` — an (i) button whose tooltip shows on hover and keyboard focus
and is tied to it by `aria-describedby`), `BackupsPage` (the Backups tab, around
`BackupsView`, whose parts are in `components/backups/`: the status cards, *Back up now*, the list with
one row per backup, and the folded settings; `lib/util/backup-join.js` joins the lists of the two places
and `lib/util/backup-status.js` words the cards and summaries), `ServicesPage` (around `ServicesPanel`: the services and their files), `HelpView` (the links and
`SupportBundlePanel`), `OverviewView` (all instances, see below), `UsersView`, `LogsView` (`ServiceLogs` and
`ChemOrcLog`), `TerminalView`/`TerminalConsole` (the xterm-based PTY console over the
WebSocket endpoint, kept mounted so consoles survive tab switches), `WorkspaceExplorer`/
`WorkspaceFileModal`, `PluginsView` (the proxy, Dozzle, GoAccess, Glances, the alerts and the guides `OidcGuide` and `ShibbolethGuide`), `IsolatedView` (`ParcelRequestCard`, `ParcelPanel`) and `AdvancedView`
(`HistoryPanel`, `CleanupPanel`, `AddressesPanel`, `TelemetryPanel`); `NoInstance` is the empty state of the tabs that need an
instance. Besides them: `ConfigEditorModal`/`YamlEditor`, `NewInstanceModal`/
`NewUserModal`, and `LoginGate` (the token-entry screen shown
whenever the session is invalid, unreachable for 5 minutes, or after logout — see the
`api`-side session design in [Auth](#auth-four-word-tokens-session-cookies-and-the-apishutdown-fallback)). Each is a fairly conventional Svelte
component taking props/callbacks from `App.svelte`; the domain-module split above is
where the actual state/fetch logic lives, not in these files.

**All Instances** reads in two steps. `GET /api/system/overview` (`api/overview.go`) gives every instance at once, sorted by
name: what `GET /api/instances/:name` says, its public address and where its optional services come from
(`engine.ServiceSources`, files only). It looks at `core.OverviewAtOnce` instances at a time, and one that can't be read
stays in the list. The health asks containers and other servers and is slow, so `lib/state/overview.svelte.js` fetches
`GET /api/instances/:name/health` afterwards, four at a time, for the running instances that need no upgrade. It reads again
each minute while the page is open, not while an operation runs, and forgets everything at the log-out.
`lib/util/overview.js` words the rows with the helpers of the Instance page's header, and sorts them. The active users
are part of the health: one query to the database, because starting Rails in every instance each minute would be too much.

**The side bar on a short screen.** Only the brand and the last row (theme, Log Out) are fixed. The pages, the tools and
the host details are in `.rail-scroll` (`app.css`), which closes up below 900 px and scrolls when that is not enough.

Around the pages, `App.svelte` places `Rail`, `Notices` (the messages above the page),
`BlockingOverlays` (the screens that cover it while chemOrc is updated, the server does not
answer or an operation runs) and `Dialogs` (every modal, given the state modules above).

Every modal's `.modal-card` carries `use:modal` (`lib/util/modal.js`): it makes the card a dialog
named by its first heading, moves the focus in, keeps Tab inside and gives the focus back to
what opened it; every close button has an `aria-label`. A new modal does the same.

### Form controls and questions

Nothing the user sees is drawn by the browser in a look or a language of its own:

- **Questions** go through `ask()` and `askText()` (`lib/state/ask.svelte.js`), which show the one card
  in `AskDialog.svelte`. Both return a promise; give the button its verb (`action`) and its role
  (`role`, see below). `confirm()`, `prompt()` and `alert()` are not used.
- **Files** are chosen with `FileField.svelte`. The browser's field lies invisibly over the drawn
  one, so the keyboard, dropping a file and screen readers keep working.
- **What is wrong with a field** (`required`, `min`, `type="email"` and so on) is said below it
  by `lib/util/field-messages.js`, one listener for every form. A form only sets the attributes.
- **Dropdowns, radio buttons, checkboxes, number fields, progress bars, `details` and scrollbars**
  are styled in `app.css` for the bare elements, so a component adds no styles for them. The
  opened list of a dropdown is drawn by chemOrc where the browser allows it; elsewhere it is the
  browser's own in the colours of the theme.

`own-controls.test.js` checks this, and a browser dialog fails every test that uses `e2e/fixtures.js`.

### Button colours

Every button carries `btn` plus one role class, chosen by what the button does, never by
where it sits: `btn-save` (blue: store a setting or a file), `btn-start` (green: start,
create, restore, run; `▶` on the ones that turn something on), `btn-stop` (red: stop,
`■`), `btn-apply` (amber with dark text: change something that is live, turn a feature on
or off), `btn-delete` (red outline: data goes away) and `btn-neutral` (grey: look, cancel,
navigate; `aria-pressed="true"` marks the selected one of a group). The roles and their
per-theme colours are defined once in `frontend/src/lib/design-tokens.css`
(`--btn-<role>-bg|ink|border|hover-bg|hover-ink`), and so is `.instance-name`, the brown
italic every instance name is shown in. Teal is left for links, the focus ring and the
selected item. `button-roles.test.js` checks that each role's text and every instance name
reach WCAG AA contrast (4.5:1) in both themes, and that no component uses the older
`btn-primary`/`btn-secondary`/`btn-danger`/… classes.

### Testing

`frontend/src/App.test.js` and the `*-app.test.js` files beside the page, window or
module they are about (Vitest + `@testing-library/svelte`) drive the real rendered app
against a mocked `window.fetch`, asserting on rendered text/roles and on what gets
POSTed. The mocked server and the ways to the pages are in `frontend/test/app.js`.
Together they are the primary regression suite for both `App.svelte` and the
domain modules together, since most behavior is only meaningful as their
interaction. The `*.spec.js` files in `frontend/e2e/` (Playwright) drive the pages in a
real browser, against the mocked server of `mocks.js`. The `TerminalConsole`'s xterm
renderer needs a real `<canvas>`, which jsdom lacks: `terminal.spec.js` covers it there.
