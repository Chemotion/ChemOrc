## chemOrc instance settings backups

Keep the snapshots and the archives of an instance on this computer, at a remote place, or both

### Synopsis

Snapshots (full copies, each restored in one step) and archives (the incremental, encrypted restic history) each have a place of their own: this computer, one remote place (an S3 bucket, an SFTP server and others restic knows), or both.

```
chemOrc instance settings backups [flags]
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

* [chemOrc instance settings](chemOrc_instance_settings.md)	 - Change the instance's configuration files, services, address, privileges, archive storage and ELN patches
* [chemOrc instance settings backups archives](chemOrc_instance_settings_backups_archives.md)	 - Keep the archives of an instance on this computer, at a remote place (a bucket, another server), or both
* [chemOrc instance settings backups snapshots](chemOrc_instance_settings_backups_snapshots.md)	 - Keep the snapshots of an instance on this computer, at a remote place (a bucket, another server), or both

