## chemOrc instance backup snapshot

Take a full snapshot of an instance of Chemotion ELN (database, data, its folder and settings), or with --db-only just its database

### Synopsis

Takes a snapshot of the instance into its backup folder. When the snapshots have a remote place (instance settings backups snapshots), a full snapshot goes there too: the set taken here is sent, together with every full set here that an earlier run could not send. Kept only at the remote place, a set is removed here once it is sent. A database-only snapshot stays here. Nothing is pruned: each place has a prune of its own.

```
chemOrc instance backup snapshot [flags]
```

### Options

```
      --all-instances[=true|false]   snapshot every instance (but retired ones), one after the other, with one summary
      --db-only[=true|false]         snapshot only the database (with its keys): quick, for manual use; it can't be restored on its own
  -h, --help[=true|false]            help for snapshot
      --verify[=true|false]          read the new snapshot through at once (as instance check backups does); a damaged set makes the command fail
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

