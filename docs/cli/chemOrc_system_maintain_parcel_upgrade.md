## chemOrc system maintain parcel upgrade

Upgrade an existing instance from an air-gap parcel

### Synopsis

Upgrade an existing instance with the images of an air-gap parcel; no network
is used. A running instance is turned off for the upgrade, after the parcel is
verified and its images are loaded (a parcel that fails verification leaves the
instance running). Interactively, chemOrc asks before turning the instance
off; in quiet mode it turns it off without asking. Afterwards the instance is
started again with --start (interactively, chemOrc asks).

```
chemOrc system maintain parcel upgrade <parcel-file> [flags]
```

### Options

```
  -h, --help[=true|false]    help for upgrade
  -n, --name string          Name of the instance to upgrade (defaults to the selected instance)
      --start[=true|false]   Start the instance once it is upgraded (default: ask, or don't in quiet mode)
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

* [chemOrc system maintain parcel](chemOrc_system_maintain_parcel.md)	 - Build and use air-gap transfer parcels (Docker images for one instance); Beta

