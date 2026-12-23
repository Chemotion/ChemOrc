## chemOrc instance settings services version

Give one service another image the service matrix allows (eln and worker together)

### Synopsis

Give one service another image, one that the service matrix allows for the instance's
ELN release, named as an image or by its product or tag version (e.g. 1.6.0). eln and
worker move together; db and dbupgrade change only with a full ELN upgrade.

The image is pulled (air-gapped: it must already be on the host, e.g. from
`system maintain parcel load`), compose.orc.yml is written again and only that
service is recreated if the instance runs. If it doesn't get healthy, it goes back to
the image it ran before on its own; eln and worker stay on the new one, since it may
have changed the database. A snapshot is taken before eln and worker change; the other
services hold no data and get none. --unsupported pins an image outside the matrix
(asked interactively).

```
chemOrc instance settings services version <service> <image-or-version> [flags]
```

### Options

```
  -h, --help[=true|false]          help for version
  -n, --name string                Name of the instance
      --unsupported[=true|false]   Accept an image outside the service matrix (logged; default: ask, or refuse in quiet mode)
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

* [chemOrc instance settings services](chemOrc_instance_settings_services.md)	 - Manage modular services (enable/disable) for an instance

