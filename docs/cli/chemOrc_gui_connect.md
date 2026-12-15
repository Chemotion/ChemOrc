## chemOrc gui connect

Establish an SSH port-forwarding connection to a headless GUI server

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
      --accessible[=true|false]    accessible mode (sticky - persists to chem_orc.yml once passed; --accessible=false turns it off): a marker before each menu item for what it does, a colour-blind-safe palette, and plain prompts for screen readers. It turns on by itself, for that run only, on a terminal without colour (NO_COLOR, TERM=dumb)
      --airgap[=true|false]        mark this installation as air-gapped (sticky - persists to chem_orc.yml once passed, even on the very first run): chemOrc will refuse to contact the outside world on every future invocation, with or without this flag
  -d, --debug[=true|false]         enable logging of debug messages
      --dry-run[=true|false]       show what commands would be executed without running them
  -H, --host string                Host interface to bind the GUI server to (default "127.0.0.1")
  -p, --port int                   Port to run the GUI server on (default 24366)
  -q, --quiet[=true|false]         use chemOrc in scripted mode i.e. without an interactive prompt
  -i, --selected-instance string   select an existing instance of Chemotion ELN when starting chemOrc
      --server-token string        explicit session token (min. 16 characters); required to bind to a non-loopback host. Other users of this machine can read it in the process list: better set the environment variable CHEMORC_SERVER_TOKEN
```

### SEE ALSO

* [chemOrc gui](chemOrc_gui.md)	 - Manage GUI server and client tunnels for Chemotion ELN

