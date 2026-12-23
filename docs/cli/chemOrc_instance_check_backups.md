## chemOrc instance check backups

Read a snapshot set or the archive through without restoring it, and record whether it is intact

### Synopsis

Reads a backup to its end without restoring anything: a snapshot set's files are decompressed and checked (an encrypted set is decrypted with its key, nothing plain is written), the archive is checked with `restic check` (its structure and index; the data packs are not read back). Without an argument the newest snapshot set is verified (the archive, when there is no snapshot). The result, with its time, is kept beside the backups: `instance backup list` and the dashboard show it. A backup found damaged makes the command fail.

```
chemOrc instance check backups [<stamp> | <archive id>] [flags]
```

### Options

```
  -h, --help[=true|false]   help for backups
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

