## chemOrc system maintain credentials

Keep a copy of chem_orc.credentials, which opens the backups

### Synopsis

chem_orc.credentials in the work folder holds what opens the backups of every instance: the remote places with their logins, the archive passwords and the backup keys. Keep a copy of chem_orc.credentials somewhere safe, apart from the backups, and a new copy whenever it changes. Without it the remote places, the archives and the encrypted snapshots cannot be opened: it holds their passwords, logins and keys, and nobody, including the chemOrc developers, can recover them.

```
chemOrc system maintain credentials [flags]
```

### Options

```
  -h, --help[=true|false]   help for credentials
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

* [chemOrc system maintain](chemOrc_system_maintain.md)	 - Clean up, update chemOrc, move parcels, edit its files or uninstall it
* [chemOrc system maintain credentials acknowledge](chemOrc_system_maintain_credentials_acknowledge.md)	 - Record that a copy of the current chem_orc.credentials is kept elsewhere
* [chemOrc system maintain credentials copy](chemOrc_system_maintain_credentials_copy.md)	 - Write a copy of chem_orc.credentials for safekeeping
* [chemOrc system maintain credentials forget](chemOrc_system_maintain_credentials_forget.md)	 - Drop the logins and passwords kept of a removed instance
* [chemOrc system maintain credentials status](chemOrc_system_maintain_credentials_status.md)	 - Say whether a copy of the current chem_orc.credentials is kept

