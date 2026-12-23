## chemOrc instance new from-backup

Restore an instance of chemOrc from backup files, or rebuild a site from its copied backups (--scan)

### Synopsis

Restore one instance from named backup files (--db, --data; the rest of their snapshot set is found next to them), or, with --snapshot-location <location>, rebuild the instances whose snapshots are at a remote place, the same way, or, with --archive-location <location>, rebuild the instances whose archives are in a bucket or on a server (their password, and logins in files, are asked for: --storage-logins-file, --storage-key-file, --archive-password-file, or all taken from a copy of the old installation's chem_orc.credentials given with --credentials-file; the archives stay there and the new instance goes on using them), or, with --scan <folder>, rebuild the instances whose backups were copied into that folder from another machine (instances/<name>/backup and instances/<name>/archive, opened with the password in the folder's chem_orc.credentials or in the copy given with --credentials-file, or chemCLI 0.2's backup.sql.gz and backup.data.tar.gz): each under its own name, address and port, from its newest full snapshot (or the one chosen), from its newest archive when no snapshot survived. Each is started and checked; one summary at the end. Quiet mode needs --instances and the answers (--copy-backups or --leave-backups, --recreate-schedules or --skip-schedules).

```
chemOrc instance new from-backup [flags]
```

### Options

```
      --address string                    Web-address (or hostname) for accessing the instance (default "http://localhost")
      --adopt-installation[=true|false]   Take over the identity of the installation that made the backup (into an empty work folder only; asked otherwise, never done in quiet mode without this)
      --archive-location string           Rebuild the instances whose archives are at this location (a bucket or server, restic's way: s3:https://host/bucket/folder); with --storage-logins-file, --storage-key-file and --archive-password-file, else asked
      --archive-password-file string      A file whose first line is the password of the restic repository at the place (the instance's archive password)
      --copy-backups[=true|false]         With --scan: copy the backups found into the new instances
      --credentials-file string           A copy of the chem_orc.credentials of the installation that made the backups: the logins of their remote places, the archive passwords and the backup keys; read for this run only
      --data string                       Absolute path to the database backup file (e.g. /my/path/backup.data.tar.gz)
      --db string                         Absolute path to the database backup file (e.g. /my/path/backup.sql.gz)
      --folder string                     Path to the snapshot's instance folder archive (.folder.tar.gz: compose files, .env, shared/, services/); by default the one next to --db
  -h, --help[=true|false]                 help for from-backup
      --instances string                  With --scan: the instances to rebuild, comma-separated (quiet mode needs it)
      --key-file string                   A backup key file (age identity) for encrypted snapshots whose key is not in chem_orc.credentials; used for this run only (more keys are asked for)
      --leave-backups[=true|false]        With --scan: leave the backups found where they are
  -n, --name string                       Name for the new instance (default "must.be.given")
      --recreate-schedules[=true|false]   With --scan: set up the backup schedules the backups record again
      --scan string                       Rebuild the instances whose backups were copied into this folder (instances/<name>/backup and archive, or chemCLI 0.2's backup files), each under its own name and address
      --secrets string                    Path to the snapshot's .secrets.env (OTP_SECRET_KEY etc.); by default the one next to --db is used. Without it users lose their two-factor authentication
      --settings string                   Path to the snapshot's settings (.settings.yml: services, networks, configuration); by default the one next to --db
      --skip-schedules[=true|false]       With --scan: don't set up the recorded backup schedules
      --snapshot-location string          Rebuild the instances whose snapshots are at this remote place (instance settings backups snapshots), each from its newest full snapshot there (or the one chosen); with the same login flags as --archive-location
      --start[=true|false]                Start the new instance after a successful restore (default: ask, or no in quiet mode)
      --storage-key-file string           The key file of the storage (an SSH private key, a Google service account file); its content is stored
      --storage-logins-file string        A file of NAME=value lines with the logins of the storage (# comments and blank lines are ignored); read by chemOrc itself
      --suffix string                     An assigned suffix, instead of a random one (default: random). Use only if necessary.
      --use string                        Compose file to create the instance with: "embedded" for the one built into chemOrc (ELN 4.0.2, needs no network), or a path or URL of your own; without --use, the backup's own when it has one (default "embedded")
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

* [chemOrc instance new](chemOrc_instance_new.md)	 - Create a new instance: fresh, from a backup or as a duplicate of an existing one (to restore an existing instance, or roll back an upgrade, use `instance backup restore`)

