## chemOrc system maintain credentials forget

Drop the logins and passwords kept of a removed instance

### Synopsis

Drop an entry of chem_orc.credentials that belongs to no instance: what `instance maintain remove --with-backups` kept of an instance's remote places (under <name>.removed-<date>). Without a key the entries are listed (key, the kinds of remote places with their location, the number of backup keys, when it was removed) and you choose one; with a key that one is dropped. Once dropped, chemOrc can no longer open the backups at those places: nothing is deleted there, but without the logins and the archive password nobody can read them. The entry of an instance is refused (use `instance settings backups`), and so is an entry whose backups are kept in a folder here (instances/<key>): delete that folder first. Keep a copy of the file before (`credentials copy`). Quiet mode needs the key and --force.

```
chemOrc system maintain credentials forget [key] [flags]
```

### Options

```
      --force[=true|false]   Forget the entry without asking (required in quiet mode)
  -h, --help[=true|false]    help for forget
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

* [chemOrc system maintain credentials](chemOrc_system_maintain_credentials.md)	 - Keep a copy of chem_orc.credentials, which opens the backups

