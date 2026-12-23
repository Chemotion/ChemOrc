## chemOrc instance backup restore

Restore an instance from a full snapshot or an archive: a new instance replaces it, the old one is kept, retired

### Synopsis

Restore an instance by replacement: the old instance is turned off and kept as retired-<name>-<YYYYMMDD>, untouched; a new instance, with a new suffix, is made from the snapshot and takes over its address and port (and, if you agree, its name, backups and schedules). Without a stamp, the newest full snapshot is restored: this is also how a failed upgrade is rolled back. Any failure undoes everything. Database-only snapshots (--db-only) can't be restored. With --remote the snapshot or archive comes from the remote place of its kind (`instance backup list --remote`).

```
chemOrc instance backup restore [<stamp> | <archive id>] [flags]
```

### Options

```
      --drop-schedules[=true|false]   Drop the backup schedules (the retired instance keeps none)
  -h, --help[=true|false]             help for restore
      --keep-backups[=true|false]     Leave the backups with the retired instance
      --keep-retired[=true|false]     Keep the old instance, retired and off
      --key-file string               A backup key file (age identity) for encrypted snapshots whose key is not in chem_orc.credentials; used for this run only (more keys are asked for)
      --move-backups[=true|false]     Move the backups (snapshots, archive, password) to the new instance
      --move-schedules[=true|false]   Move the backup schedules to the new instance
  -n, --name string                   Name of the instance to restore (default: the selected one)
      --new-name string               The new instance's name, when it doesn't take the old one's
      --remote[=true|false]           Restore from the remote place of the snapshots or archives (instance settings backups): the snapshot is fetched first, or the archive made into one; see instance backup list --remote
      --remove-retired[=true|false]   Remove the old instance once the new one runs
      --take-name[=true|false]        The new instance takes the old one's name (quiet mode: this or --new-name)
      --type string                   Without a target: restore from a 'snapshot' (the newest full one in quiet mode) or an 'archive' (quiet mode: give the archive's ID as the argument)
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

