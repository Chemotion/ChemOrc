## chemOrc instance maintain reset

Reset the ELN's code: re-create the app volume from its image; its data stays

### Synopsis

Removes the app volume of the instance (the ELN's code, eln and worker,
and with them any local patches) and re-creates its containers. The ELN's code comes back
from the ELN's image the next time the instance starts. The database, attachments, spectra,
settings, compose files and backups are kept.

The instance must be off (Exited or Created); reset stops nothing itself. You are asked to
type the instance's name to confirm (not in quiet mode). With --dry-run it only says what
it would do.

```
chemOrc instance maintain reset [flags]
```

### Options

```
  -h, --help[=true|false]   help for reset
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

* [chemOrc instance maintain](chemOrc_instance_maintain.md)	 - Open a console in the instance, copy files in or out, reset the ELN's code (the app volume) or remove it

