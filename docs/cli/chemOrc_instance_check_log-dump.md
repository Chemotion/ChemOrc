## chemOrc instance check log-dump

Dump all logs of an instance into a timestamped archive file

### Synopsis

Dump all logs of an instance into a timestamped archive file (logs-<instance>-<time>.tar.gz) in the current folder: the containers' output, the ELN's own log files, and chemOrc's log logs/chem_orc.log with its rotated files. logs/chem_orc.log covers every instance of this work folder, not only the dumped one, so the archive is readable only by you: check it before you share it.

```
chemOrc instance check log-dump [flags]
```

### Options

```
  -h, --help[=true|false]   help for log-dump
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

* [chemOrc instance check](chemOrc_instance_check.md)	 - Look at the instance: its status, its logs, whether its backups read back intact

