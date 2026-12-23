## chemOrc system maintain support-bundle

Put what is needed to diagnose a problem into one archive, secrets removed

### Synopsis

Put what is needed to diagnose a problem into one archive (support-bundle-<installation id>-<time>.zip in the current folder, or --output): chemOrc's log logs/chem_orc.log with its rotated files, chem_orc.yml, each instance's compose files and what Docker Compose makes of them, the last lines of each container's log, Docker's version and information, this installation's containers, networks and volumes, the free disk space and the reverse proxy's configuration. Passwords, tokens and keys are replaced by <redacted>; the ELN's own log files, which can hold your users' data, are left out unless --with-pii adds them (the last lines of each). The archive is readable only by you: look through it before you share it.

```
chemOrc system maintain support-bundle [flags]
```

### Options

```
  -h, --help[=true|false]       help for support-bundle
      --output string           the archive to write (default: support-bundle-<installation id>-<time>.zip in the current folder); never overwritten
      --with-pii[=true|false]   also include the last 5000 lines of each of the ELN's own log files, which hold your users' personal data (secrets are still removed)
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

