## chemOrc system history

Keep a history of chemOrc's own files (off by default)

### Synopsis

Keep a history of chemOrc's own files (chem_orc.yml and the instances' compose files) in a local git repository below the work folder, with one entry per action that changes them. It is not a backup: databases and attachments are not in it. It keeps the secrets in those files (the instances' keys, restic passwords) for as long as it lasts. Needs git.

```
chemOrc system history [flags]
```

### Options

```
  -h, --help[=true|false]   help for history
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

* [chemOrc system](chemOrc_system.md)	 - Act on the whole chemOrc installation: instances, checks and the log, plug-ins, history, telemetry, completion with Tab, maintenance
* [chemOrc system history diff](chemOrc_system_history_diff.md)	 - Show the changes of one record, or between two records
* [chemOrc system history disable](chemOrc_system_history_disable.md)	 - Turn the history off; its repository is kept unless --delete
* [chemOrc system history enable](chemOrc_system_history_enable.md)	 - Turn the history on (needs git) and record the current state
* [chemOrc system history list](chemOrc_system_history_list.md)	 - List the records of the history, newest first (id, date, what changed)
* [chemOrc system history prune](chemOrc_system_history_prune.md)	 - Restart the history at the current state, dropping every older record and the secrets in it
* [chemOrc system history restore](chemOrc_system_history_restore.md)	 - Put chemOrc's files back as they were in a record (files only, not data)
* [chemOrc system history show](chemOrc_system_history_show.md)	 - Show one record of the history and the files it changed

