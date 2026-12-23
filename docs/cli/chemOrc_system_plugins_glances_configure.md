## chemOrc system plugins glances configure

Set up the System Dashboard

### Synopsis

Set up the System Dashboard (Glances): how busy this machine's processor, memory,
disks and network are, which processes and containers run, and what the sensors
say. It only shows; it can't change anything.

chemOrc's dashboard shows it, behind its sign-in. Everyone who can sign in there
sees how the machine's processes were started, which can contain a password.

With Docker Desktop it shows the virtual machine that Docker runs in, and no
network.

```
chemOrc system plugins glances configure [flags]
```

### Options

```
  -h, --help[=true|false]   help for configure
      --port int            System Dashboard port (on this machine only) (default 24369)
      --pull[=true|false]   Pull the pinned System Dashboard image now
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

* [chemOrc system plugins glances](chemOrc_system_plugins_glances.md)	 - Manage the System Dashboard (Glances): how busy this machine is

