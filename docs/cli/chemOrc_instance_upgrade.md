## chemOrc instance upgrade

Upgrade (the selected) instance of chemOrc

```
chemOrc instance upgrade [flags]
```

### Options

```
  -h, --help[=true|false]           help for upgrade
      --no-backup[=true|false]      In quiet mode, upgrade without taking a snapshot first (by default a quiet upgrade snapshots the stopped instance first)
      --prepare[=true|false]        Pull the images and take a snapshot, don't do the upgrade (the dashboard's preparation); finish later with --upgrade-only
      --pull-only[=true|false]      Pull image for use in upgrade, don't do the upgrade
      --start[=true|false]          Start the instance once it is upgraded (default: ask, or don't in quiet mode)
      --upgrade-only[=true|false]   Do the upgrade without pulling or taking a snapshot (after --prepare); the instance must be off
      --use string                  Compose file to upgrade to: "embedded" for the one built into chemOrc (ELN 4.0.2, needs no network), or a path or URL of your own (default "embedded")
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

* [chemOrc instance](chemOrc_instance.md)	 - Act on the chosen instance of Chemotion ELN (-i): check, back up, change settings, upgrade, maintain; or make a new one, also by duplicating this one

