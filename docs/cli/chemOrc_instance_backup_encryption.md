## chemOrc instance backup encryption

Encrypt the snapshot sets of an instance (off by default), and export its key

### Synopsis

Encrypt the snapshot sets of an instance with age. This switch is for snapshot sets. Restic archives (`instance backup archive`) are always encrypted by restic; their password is their key. Encrypted backups can only be restored with their key, which is kept in chem_orc.credentials. If the key is lost, the backups are lost — nobody, including the chemOrc developers, can recover them. Keep a copy of chem_orc.credentials somewhere safe, apart from the backups.

```
chemOrc instance backup encryption [flags]
```

### Options

```
  -h, --help[=true|false]   help for encryption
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
* [chemOrc instance backup encryption key](chemOrc_instance_backup_encryption_key.md)	 - Export the backup key of an instance
* [chemOrc instance backup encryption off](chemOrc_instance_backup_encryption_off.md)	 - Stop encrypting the new snapshots of an instance (the encrypted ones stay restorable with their key)
* [chemOrc instance backup encryption on](chemOrc_instance_backup_encryption_on.md)	 - Encrypt the new snapshots of an instance (with its key; a new key the first time or with --new-key)
* [chemOrc instance backup encryption status](chemOrc_instance_backup_encryption_status.md)	 - Show whether new snapshots of an instance are encrypted, and with which key

