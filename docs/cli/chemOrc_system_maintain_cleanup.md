## chemOrc system maintain cleanup

Remove stale Docker containers, volumes, networks and images

### Synopsis

Clean up in two steps.

1. Stale Docker resources: one scan lists the stale containers, volumes and
networks of this installation and the Chemotion images no container uses.
The containers, volumes and networks are removed together, after one
question. The images are picked one by one and removed after a question of
their own: this installation's images that nothing references any more are
selected; Chemotion images this installation didn't use are not selected,
with a warning before the final yes. Images are removed only interactively:
quiet mode lists none and removes none, --dry-run lists them without
removing.

2. Retired instances (those a restore replaced): suggest removing them, with
the space it frees; the images only they used are then offered.

```
chemOrc system maintain cleanup [flags]
```

### Options

```
      --force[=true|false]   Remove the stale containers, volumes and networks without asking (required in quiet mode; never images)
  -h, --help[=true|false]    help for cleanup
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

* [chemOrc system maintain](chemOrc_system_maintain.md)	 - Clean up, update chemOrc, move parcels, edit its files or uninstall it

