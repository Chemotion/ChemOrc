# Control flow

> For the full architecture reference (compose file handling, backup/restore,
> the GUI's session/idle-shutdown model, testing conventions, ...), see
> the [developer guide](developer-guide.md). This file stays intentionally short — a couple of
> control-flow notes that don't fit that document's per-subsystem structure.

## Tool Initialization: Flow of Control

1. `func main()` [main.go] — sets `api.FrontendDistFS`/`config.DefaultConfigsFS`
   from the two embedded filesystems, then calls `cli.Execute()`.
2. `init()` [cli/root.go]
   1. `core.InitLog()` [core/initialize.go]
   2. `initFlags()` [cli/initialize.go]
   3. `cobra.OnInitialize(core.InitConf, bindFlags)` [cli/root.go]
      1. `core.InitConf()` [core/initialize.go] — loads/migrates-if-pending
         `chem_orc.yml`, validates it against the embedded JSON Schema
         (`core.ConfigJSONSchema`, `core/initialize.go`).
      2. `bindFlags()` [cli/initialize.go]
   4. `rootCmd.SetVersionTemplate()` [cli/root.go]
3. `cli.Execute()` → `rootCmd.Execute()` [cli/root.go] — runs the matched
   command's `RunE`. `rootCmd`'s own `PersistentPreRunE` fires first for every
   invocation (Cobra's `EnableTraverseRunHooks`), guarded by a `menuDepth`
   check so it only does its real work once per top-level invocation (menu
   re-dispatch re-enters `Execute` and must not repeat it): handles any
   pending config migration, backs up `chem_orc.yml` to `chem_orc.debug.yml`
   and calls `core.LogWhere()` when `--debug` is set, calls
   `core.ConfirmVirtualizer(core.MinimumVirtualizer)`, validates
   `core.CurrentInstance` if `-i` was given, and runs the once-per-24h
   auto-update check.

## SSH access to a remote GUI server

`chemOrc gui headless` + `gui connect` let you run the web dashboard on a remote
server and reach it from your local machine without exposing the dashboard's
HTTP port to the network. This is **not** a custom SSH server — it uses your
own regular SSH client/config (whatever gets you a shell on the remote host
already), the same security boundary a manual `ssh -L` would give you.
`gui connect` forwards the dashboard's port only: the dashboard serves the remote
host's Dozzle and Traefik dashboard at `/dozzle/` and `/traefik/` itself
(`api/tool-proxy.go`), so they need no forward of their own.

```mermaid
sequenceDiagram
    participant Browser as Local Browser
    participant Client as Local chemOrc (gui connect)
    participant SSH as your ssh client (-N -L)
    participant Server as Remote chemOrc (gui headless)

    Note over Client,Server: chem_orc.yml on the remote host already has<br/>the GUI's port + one-time token (gui_state)
    Client->>SSH: ssh -N -L 127.0.0.1:<local>:127.0.0.1:<remote-port> <host>
    Client->>Server: (via the same ssh connection) read chem_orc.yml's<br/>gui_state.port/token if not given as flags
    Client->>Browser: open http://127.0.0.1:<local-port>/?token=<token>
    Browser->>SSH: GET / (through the tunnel)
    SSH->>Server: forwarded to 127.0.0.1:<remote-port>
```

- `cli/ssh-tunnel.go`'s `startSSHTunnel` shells out to the real `ssh`
  binary (`ssh -N -L 127.0.0.1:<local>:127.0.0.1:<remote> <host>`) —
  mockable via the package-level `sshTunnelCommand` var for tests, but a real
  `ssh` process in production. No custom protocol, no bundled SSH server.
- `resolveRemotePort`/token resolution: if not given as flags, `gui connect`
  SSHes into the host with a small remote command to read the port/token
  back out of the remote `chem_orc.yml`'s `gui_state` section (or
  `~/.chemorc_state`, see
  `core/chemorc-state.go`) rather than requiring you to copy them manually.
- The tunnel's local port defaults to the *resolved remote port* (not a fixed
  literal) so the URL printed matches what you'd expect; `gui connect` polls
  the tunnel every 2s to detect the remote server going away (exits the
  client if so). It copies nothing of the remote host: its configuration holds
  passwords, and the dashboard shows it and the log.
- Ctrl-C on the client kills the local tunnel only; the remote headless server
  keeps running (it has no idle-shutdown). The Logout button still stops it
  (`POST /api/shutdown`).

## `instance new duplicate remote`: talking to another chemOrc install, not just a port

Everything above tunnels a *port* on a remote chemOrc process this local one didn't
start and has no control over beyond forwarding traffic to it. `instance new duplicate
remote <host>` (`cli/instance-new-duplicate-remote.go`) is architecturally different: it
treats the remote host as running its own independent chemOrc install, and drives it
directly over the same SSH connection - copying real files to it (`scp`) and running a
real `chemOrc` subcommand on it (`ssh host chemOrc ...`), not just forwarding a socket.

```mermaid
sequenceDiagram
    participant Local as Local chemOrc (duplicate remote)
    participant SSH as your ssh/scp client
    participant Remote as Remote chemOrc host

    Local->>Local: backup.InstanceSnapshot (real local backup)
    Local->>SSH: scp the files of the snapshot set, and compose.yml
    SSH->>Remote: staged under ~/.chemorc_transfer/<name>-<ts>/
    Local->>SSH: ssh host "chemOrc --quiet instance new from-backup --db ... --data ..."
    SSH->>Remote: runs a real chemOrc invocation on that host
    Remote-->>Local: stdout/stderr of the remote restore
    Local->>SSH: ssh host "rm -rf ~/.chemorc_transfer/<name>-<ts>/" (deferred, runs on every exit path)
```

- Reuses `cli/ssh-tunnel.go`'s `runSSHExec` (a one-off non-interactive SSH command,
  the same primitive `resolveRemotePort` above already uses) and a new `scpToRemote`
  helper - no new SSH machinery, just a different use of the existing one.
- The remote command is assembled as **one shell string** for `ssh host <command>`
  (unlike every local `exec.Command` call in this codebase, which is argv-only and
  never shell-parsed) - it necessarily crosses a real shell boundary once it reaches
  the remote host's `sshd`/login shell. Every interpolated value (remote instance
  name, staged file paths, the remote access address) is defensively quoted via
  `core.ShellQuoteArg` (single-quote-wrap, escaping embedded `'`), on top of the usual
  `newInstanceValidate`/`addressValidate` input constraints - defense in depth, not a
  substitute for validation.
- Assumes SSH access to the target host and a working `chemOrc` binary already
  installed there - the same standing assumption `gui connect`
  makes about SSH access, extended one step further to assume the remote
  binary itself, since this path actually invokes it rather than only tunneling to
  something already running.
- The remote staging directory is cleaned up via `defer`, registered right after the
  `mkdir -p` succeeds, so a failed/interrupted transfer doesn't leave a stray backup
  on the remote host indefinitely.

