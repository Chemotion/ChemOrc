## chemOrc gui

Manage GUI server and client tunnels for Chemotion ELN

```
chemOrc gui [flags]
```

### Options

```
  -h, --help[=true|false]       help for gui
      --insecure[=true|false]   listen on all network addresses instead of this machine only (needs --token or CHEMORC_SERVER_TOKEN; the dashboard is then served unencrypted: prefer gui connect, an SSH tunnel)
  -p, --port int                Port to run the GUI server on (default 24366)
      --token string            explicit session token (min. 16 characters); required with --insecure. Other users of this machine can read it in the process list: better set the environment variable CHEMORC_SERVER_TOKEN
```

### Options inherited from parent commands

```
      --accept-rootful-docker[=true|false]   accept the risk of a Docker engine that runs as root (sticky - persists to chem_orc.yml once passed; --accept-rootful-docker=false takes it back): on Linux, root in a container is then root on the machine, and chemOrc refuses to act unless you accept that. Docker's rootless mode, and Docker Desktop, need no acceptance: https://docs.docker.com/engine/security/rootless/
      --accessible[=true|false]              accessible mode (sticky - persists to chem_orc.yml once passed; --accessible=false turns it off): a marker before each menu item for what it does, a colour-blind-safe palette, and plain prompts for screen readers. It turns on by itself, for that run only, on a terminal without colour (NO_COLOR, TERM=dumb)
      --airgap[=true|false]                  mark this installation as air-gapped (sticky - persists to chem_orc.yml once passed, even on the very first run): chemOrc will refuse to contact the outside world on every future invocation, with or without this flag
      --cli[=true|false]                     start with the text menu, not the dashboard (without a command, chemOrc opens the dashboard where a display exists, else the text menu; this flag stores the text menu, chemOrc gui the dashboard)
  -d, --debug[=true|false]                   enable logging of debug messages
      --dry-run[=true|false]                 show what commands would be executed without running them
  -q, --quiet[=true|false]                   use chemOrc in scripted mode i.e. without an interactive prompt
  -i, --selected-instance string             select an existing instance of Chemotion ELN when starting chemOrc
```

### SEE ALSO

* [chemOrc](chemOrc.md)	 - CLI for Chemotion ELN
* [chemOrc gui connect](chemOrc_gui_connect.md)	 - Establish an SSH port-forwarding connection to a headless GUI server
* [chemOrc gui headless](chemOrc_gui_headless.md)	 - Start GUI server headlessly and print connection instructions to the terminal

