## chemOrc instance backup schedule

View or set when backups and the prune of each place run, and what a prune keeps

### Synopsis

The snapshot and archive runs (--snapshot, --archive) each write to every place their kind is kept: on this computer, at the remote place, or both. Each place is pruned by a job of its own (--prune-snapshot-local, --prune-snapshot-remote, --prune-archive-local, --prune-archive-remote), by the place's own retention (--place with the --keep-* flags). A prune turned on in the dashboard starts daily for the snapshots and weekly for the archives: a prune of a restic repository rewrites its packs and is heavy.

```
chemOrc instance backup schedule [flags]
```

### Options

```
      --archive string                   restic archive periodicity: disabled|hourly|daily|weekly|monthly
      --default-retention[=true|false]   retention: go back to the defaults (--keep-* flags given apply on top)
  -h, --help[=true|false]                help for schedule
      --keep-days string                 retention: snapshots and archives kept, all of them, for this many days
      --keep-monthly string              retention: monthly snapshots and archives kept (one per month, the newest months)
      --keep-weekly string               retention: snapshots and archives kept per week, up to 30 days
  -n, --name string                      Name of the instance
      --place string                     the place whose retention the --keep-* flags set: snapshot-local, snapshot-remote, archive-local, archive-remote (default snapshot-local, the retention every place without its own follows)
      --prune-archive-local string       periodicity of the prune of the archives on this computer, by its own retention: disabled|hourly|daily|weekly|monthly
      --prune-archive-remote string      periodicity of the prune of the archives at the remote place, by its own retention: disabled|hourly|daily|weekly|monthly
      --prune-snapshot-local string      periodicity of the prune of the snapshots on this computer, by its own retention: disabled|hourly|daily|weekly|monthly
      --prune-snapshot-remote string     periodicity of the prune of the snapshots at the remote place, by its own retention: disabled|hourly|daily|weekly|monthly
      --snapshot string                  snapshot periodicity: disabled|hourly|daily|weekly|monthly
      --verify[=true|false]              run each scheduled snapshot with --verify, so it reads itself through (--verify=false takes it off); needs a snapshot schedule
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

* [chemOrc instance backup](chemOrc_instance_backup.md)	 - List, create, schedule, prune and restore the backups of an instance

