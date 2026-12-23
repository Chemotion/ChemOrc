## chemOrc system check log

Show chemOrc's own log, filtered, without needing jq

### Synopsis

Show chemOrc's own log (logs/chem_orc.log, logs/chem_orc.warn.log and their rotated, compressed files), oldest line first, as readable lines: time, level, message and the key fields (instance, action, outcome, duration, error, reference, op, run, iface). Every filter given must match: --run and --op take the ids of a reference (`reference 1a2b3c4d/5e6f7a` is --op 1a2b3c4d/5e6f7a, or --run 1a2b3c4d --op 5e6f7a); --op also matches the lines of the operations inside it. --level is the lowest level shown; --since is a duration back from now (90m, 2h, 3d) or a time (2026-12-08 14:30). --json passes the lines through as they were written. The warn file reaches back further than the full log: older warnings and errors are shown too. It reads files only, so it works when chemOrc cannot start normally (no Docker, a broken configuration, the dashboard running). It prints nothing in quiet mode.

```
chemOrc system check log [flags]
```

### Options

```
  -h, --help[=true|false]   help for log
      --instance string     only the lines about this instance
      --json[=true|false]   print the lines as they were written (JSON), for jq and scripts
      --level string        the lowest level shown: trace, debug, info, warn or error
      --limit int           only the newest this many matching lines (default 0: all of them)
      --op string           only the lines of this operation and those inside it (an op id, or a whole reference <run>/<op>)
      --run string          only the lines of this run (the first part of a reference)
      --since string        only newer lines: a duration back from now (90m, 2h, 3d) or a time (2026-12-08 14:30)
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

* [chemOrc system check](chemOrc_system_check.md)	 - Look at the installation: the system and Docker, chemOrc's log

