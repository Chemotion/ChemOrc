## chemOrc instance backup list

List the snapshots and restic archives of an instance, here or at their remote places, marked KEEP or PRUNE (deletes nothing)

### Synopsis

Lists the snapshots and restic archives of an instance, marked KEEP or PRUNE by the retention of their place; it deletes nothing. When a kind has a remote place, each backup also says where it is: "here and there", or, at the place (--remote), "there only". A full snapshot set or an archive on this computer that is not at the place yet is marked NOT YET SENT: the next run of its kind sends it. A database-only snapshot is never sent.

```
chemOrc instance backup list [flags]
```

### Options

```
  -h, --help[=true|false]     help for list
  -n, --name string           Name of the instance
      --remote[=true|false]   list what is at the remote places of the snapshots and archives (instance settings backups) instead of what is here
      --type string           List only this type of backups ('snapshot' or 'archive'; default: both)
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

