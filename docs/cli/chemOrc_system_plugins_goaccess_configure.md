## chemOrc system plugins goaccess configure

Set up the Network Dashboard

### Synopsis

Set up the Network Dashboard (GoAccess): how many people visit the instances,
when, and which pages they open, read from the reverse proxy's log. It needs a
reverse proxy for its first setup (`system plugins proxy configure`), and keeps
working when the proxy's type changes.

The last part of each visitor's address is left out (--full-addresses keeps it).
chemOrc's dashboard shows it, behind its sign-in.

```
chemOrc system plugins goaccess configure [flags]
```

### Options

```
      --full-addresses[=true|false]   Store and show the visitors' full addresses (default: without the last part)
  -h, --help[=true|false]             help for configure
      --port int                      Network Dashboard port (on this machine only) (default 24368)
      --pull[=true|false]             Pull the pinned Network Dashboard image now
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

* [chemOrc system plugins goaccess](chemOrc_system_plugins_goaccess.md)	 - Manage the Network Dashboard (GoAccess): who visits the instances

