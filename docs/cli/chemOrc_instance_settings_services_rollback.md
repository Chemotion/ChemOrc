## chemOrc instance settings services rollback

Give one service back the image it ran before its last change

### Synopsis

Give one service back the image it ran before its last version change
(previous_image in chem_orc.yml), the same way `version` changes it: pulled
(air-gapped: from the host), recreated, checked for health and put back if it isn't (eln and worker: after a
snapshot, and never put back on their own).

```
chemOrc instance settings services rollback <service> [flags]
```

### Options

```
  -h, --help[=true|false]          help for rollback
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

