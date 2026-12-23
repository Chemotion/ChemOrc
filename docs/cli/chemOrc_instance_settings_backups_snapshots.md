## chemOrc instance settings backups snapshots

Keep the snapshots of an instance on this computer, at a remote place (a bucket, another server), or both

### Synopsis

By default the snapshots (full copies, each restored in one step) of an instance are kept in its folder. They can also, or only, be kept in an S3 bucket, on an SFTP server, a restic REST server, Azure, Google, Backblaze B2 or Swift, so that they survive the machine: one remote place per kind, in a restic repository opened with the instance's archive password. Each run of the kind writes to every place it is kept; each place has its own prune and retention (`instance backup schedule`). Where to log in is stored beside the snapshots, readable by their owner only; it is not in backups, support bundles or the file explorer.

```
chemOrc instance settings backups snapshots [flags]
```

### Options

```
  -h, --help[=true|false]   help for snapshots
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

* [chemOrc instance settings backups](chemOrc_instance_settings_backups.md)	 - Keep the snapshots and the archives of an instance on this computer, at a remote place, or both
* [chemOrc instance settings backups snapshots both](chemOrc_instance_settings_backups_snapshots_both.md)	 - Keep the snapshots of an instance on this computer and at its remote place
* [chemOrc instance settings backups snapshots folder](chemOrc_instance_settings_backups_snapshots_folder.md)	 - Choose the folder on this computer the snapshots of an instance are kept in, and move them there
* [chemOrc instance settings backups snapshots local](chemOrc_instance_settings_backups_snapshots_local.md)	 - Keep the snapshots of an instance only on this computer again
* [chemOrc instance settings backups snapshots remote-only](chemOrc_instance_settings_backups_snapshots_remote-only.md)	 - Keep the snapshots of an instance only at its remote place
* [chemOrc instance settings backups snapshots set](chemOrc_instance_settings_backups_snapshots_set.md)	 - Keep the snapshots of an instance at a remote place: a bucket or another server
* [chemOrc instance settings backups snapshots show](chemOrc_instance_settings_backups_snapshots_show.md)	 - Show where the snapshots of an instance are kept (never the logins)
* [chemOrc instance settings backups snapshots test](chemOrc_instance_settings_backups_snapshots_test.md)	 - Try a remote place for the snapshots of an instance, or the one set, and change nothing

