## chemOrc system maintain

Clean up, update chemOrc, move parcels, edit its files or uninstall it

```
chemOrc system maintain [flags]
```

### Options

```
  -h, --help[=true|false]   help for maintain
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

* [chemOrc system](chemOrc_system.md)	 - Act on the whole chemOrc installation: instances, checks and the log, plug-ins, history, telemetry, completion with Tab, maintenance
* [chemOrc system maintain cleanup](chemOrc_system_maintain_cleanup.md)	 - Remove stale Docker containers, volumes, networks and images
* [chemOrc system maintain credentials](chemOrc_system_maintain_credentials.md)	 - Keep a copy of chem_orc.credentials, which opens the backups
* [chemOrc system maintain files](chemOrc_system_maintain_files.md)	 - Explore and edit files in the workspace directory
* [chemOrc system maintain parcel](chemOrc_system_maintain_parcel.md)	 - Build and use air-gap transfer parcels (Docker images for one instance); Beta
* [chemOrc system maintain support-bundle](chemOrc_system_maintain_support-bundle.md)	 - Put what is needed to diagnose a problem into one archive, secrets removed
* [chemOrc system maintain uninstall](chemOrc_system_maintain_uninstall.md)	 - uninstall chemOrc completely
* [chemOrc system maintain update](chemOrc_system_maintain_update.md)	 - Update chemOrc itself

