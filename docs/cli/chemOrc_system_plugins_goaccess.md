## chemOrc system plugins goaccess

Manage the Network Dashboard (GoAccess): who visits the instances

```
chemOrc system plugins goaccess [flags]
```

### Options

```
  -h, --help[=true|false]   help for goaccess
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

* [chemOrc system plugins](chemOrc_system_plugins.md)	 - The reverse proxy, the log viewer, the Network and the System Dashboard, and how users sign in
* [chemOrc system plugins goaccess configure](chemOrc_system_plugins_goaccess_configure.md)	 - Set up the Network Dashboard
* [chemOrc system plugins goaccess start](chemOrc_system_plugins_goaccess_start.md)	 - Start Network Dashboard service
* [chemOrc system plugins goaccess status](chemOrc_system_plugins_goaccess_status.md)	 - Check Network Dashboard running status
* [chemOrc system plugins goaccess stop](chemOrc_system_plugins_goaccess_stop.md)	 - Stop Network Dashboard service

