## chemOrc instance settings backups snapshots local

Keep the snapshots of an instance only on this computer again

### Synopsis

The snapshots at the remote place stay there; chemOrc no longer lists, sends to or prunes them. The stored logins stay in the credentials file under a kept key (`system maintain credentials forget` drops them). New snapshots are kept on this computer (`instance settings backups snapshots folder`). When the snapshots are kept only at the remote place, those there are the only copies: it asks first, and quiet mode needs --force.

```
chemOrc instance settings backups snapshots local [flags]
```

### Options

```
      --force[=true|false]   Go back to this computer without asking (required in quiet mode when the snapshots are kept only at the remote place)
  -h, --help[=true|false]    help for local
  -n, --name string          Name of the instance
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

