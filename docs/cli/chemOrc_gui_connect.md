## chemOrc gui connect

Establish an SSH port-forwarding connection to a headless GUI server

### Synopsis

Establish an SSH port-forwarding connection to a headless GUI server and open the dashboard in your browser.
The tunnel sends keep-alive messages, so a dead link is found within about 30 seconds. When the tunnel is
lost (the network changed, the link died) it says "Connection lost; reconnecting…" and tries again with
growing pauses (1 second, doubling, at most 30 seconds) on the same local port, so the browser's session
goes on, and says "Reconnected." when it is back. A reconnection never asks for a password: it needs a key
or agent login. Ctrl-C ends the connection; the headless server keeps running.

```
chemOrc gui connect <server> [flags]
```

### Options

```
  -h, --help[=true|false]     help for connect
      --local-port int        Local port to run the client GUI proxy on (defaults to the remote GUI port)
      --remote-gui-port int   Loopback port the GUI server is listening on on remote server (optional, resolved via remote chem_orc.yml if empty)
      --ssh-port string       Remote SSH port (default 22) (default "22")
      --ssh-user string       Remote SSH username (optional)
      --token string          One-time connection token (optional, resolved via remote chem_orc.yml if empty)
```

### Options inherited from parent commands

```
      --accept-rootful-docker[=true|false]   accept the risk of a Docker engine that runs as root (sticky - persists to chem_orc.yml once passed; --accept-rootful-docker=false takes it back): on Linux, root in a container is then root on the machine, and chemOrc refuses to act unless you accept that. Docker's rootless mode, and Docker Desktop, need no acceptance: https://docs.docker.com/engine/security/rootless/
      --accessible[=true|false]              accessible mode (sticky - persists to chem_orc.yml once passed; --accessible=false turns it off): a marker before each menu item for what it does, a colour-blind-safe palette, and plain prompts for screen readers. It turns on by itself, for that run only, on a terminal without colour (NO_COLOR, TERM=dumb)
      --airgap[=true|false]                  mark this installation as air-gapped (sticky - persists to chem_orc.yml once passed, even on the very first run): chemOrc will refuse to contact the outside world on every future invocation, with or without this flag
      --cli[=true|false]                     start with the text menu, not the dashboard (without a command, chemOrc opens the dashboard where a display exists, else the text menu; this flag stores the text menu, chemOrc gui the dashboard)
  -d, --debug[=true|false]                   enable logging of debug messages
      --dry-run[=true|false]                 show what commands would be executed without running them
  -p, --port int                             Port to run the GUI server on (default 24366)
  -q, --quiet[=true|false]                   use chemOrc in scripted mode i.e. without an interactive prompt
  -i, --selected-instance string             select an existing instance of Chemotion ELN when starting chemOrc
```

### SEE ALSO

* [chemOrc gui](chemOrc_gui.md)	 - Manage GUI server and client tunnels for Chemotion ELN

