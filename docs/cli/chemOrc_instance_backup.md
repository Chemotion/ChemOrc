## chemOrc instance backup

List, create, schedule, prune and restore the backups of an instance

```
chemOrc instance backup [flags]
```

### Options

```
  -h, --help[=true|false]   help for backup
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
* [chemOrc instance backup archive](chemOrc_instance_backup_archive.md)	 - Create an incremental restic archive of an instance of Chemotion ELN: what a full snapshot holds, deduplicated
* [chemOrc instance backup encryption](chemOrc_instance_backup_encryption.md)	 - Encrypt the snapshot sets of an instance (off by default), and export its key
* [chemOrc instance backup list](chemOrc_instance_backup_list.md)	 - List the snapshots and restic archives of an instance, here or at their remote places, marked KEEP or PRUNE (deletes nothing)
* [chemOrc instance backup prune](chemOrc_instance_backup_prune.md)	 - Apply age-based retention rules to prune older snapshots or restic archives
* [chemOrc instance backup restore](chemOrc_instance_backup_restore.md)	 - Restore an instance from a full snapshot or an archive: a new instance replaces it, the old one is kept, retired
* [chemOrc instance backup schedule](chemOrc_instance_backup_schedule.md)	 - View or set when backups and the prune of each place run, and what a prune keeps
* [chemOrc instance backup snapshot](chemOrc_instance_backup_snapshot.md)	 - Take a full snapshot of an instance of Chemotion ELN (database, data, its folder and settings), or with --db-only just its database

