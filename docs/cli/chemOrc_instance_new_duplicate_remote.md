## chemOrc instance new duplicate remote

Duplicate an instance of chemOrc onto another host over SSH

```
chemOrc instance new duplicate remote <host> [flags]
```

### Options

```
      --external[=true|false]   Include the instance folder (configuration: .env, shared/, services/) and its configuration keys in the duplicate (asked when not given; included in quiet mode)
  -h, --help[=true|false]       help for remote
      --key-file string         A backup key file (age identity) for encrypted snapshots whose key is not in chem_orc.credentials; used for this run only (more keys are asked for)
  -n, --name string             Name of the source instance to duplicate (default: currently selected instance)
      --remote-address string   Public web address/domain for the duplicate instance on the remote host (required)
      --remote-cli string       The chemOrc executable on the remote host, looked up in the remote PATH unless it is a path (e.g. ./chemOrc inside --remote-dir) (default "chemOrc")
      --remote-dir string       Folder of chemOrc (its chem_orc.yml) on the remote host; ~/ is the remote home (default: the SSH user's home)
      --remote-name string      Name for the duplicate instance on the remote host (default: same as --name)
      --ssh-port string         SSH port for the remote host (default 22)
      --ssh-user string         SSH user for the remote host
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

* [chemOrc instance new duplicate](chemOrc_instance_new_duplicate.md)	 - Duplicate an instance of chemOrc (local/remote)

