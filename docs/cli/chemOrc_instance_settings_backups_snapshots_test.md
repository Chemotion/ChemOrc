## chemOrc instance settings backups snapshots test

Try a remote place for the snapshots of an instance, or the one set, and change nothing

### Synopsis

Try the location with the same input as `set` (or, without any of its flags, the location stored) and say what is there. Nothing is stored and nothing is written at the location.

```
chemOrc instance settings backups snapshots test [flags]
```

### Options

```
      --archive-password-file string   A file whose first line is the password of the restic repository at the place (the instance's archive password)
  -h, --help[=true|false]              help for test
      --location string                The remote place of the snapshots, restic's way: s3:https://host/bucket/folder, sftp://user@host//path, rest:https://host/folder, azure:container:/folder, gs:bucket:/folder, b2:bucket:folder, swift:container:/folder
  -n, --name string                    Name of the instance
      --storage-key-file string        The key file of the storage (an SSH private key, a Google service account file); its content is stored
      --storage-logins-file string     A file of NAME=value lines with the logins of the storage (# comments and blank lines are ignored); read by chemOrc itself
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

* [chemOrc instance settings backups snapshots](chemOrc_instance_settings_backups_snapshots.md)	 - Keep the snapshots of an instance on this computer, at a remote place (a bucket, another server), or both

