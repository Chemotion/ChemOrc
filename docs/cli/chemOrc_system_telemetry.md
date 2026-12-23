## chemOrc system telemetry

Report, with your consent, how many instances run and which versions (off by default)

### Synopsis

With your consent chemOrc reports once a month how many instances it manages, their ELN versions, each instance's address and how many users signed in within 6 months in each running instance. No instance names, computer names, user names or e-mail addresses are sent. `preview` shows exactly what would be sent. An air-gapped installation never sends. See https://github.com/Chemotion/chemOrc/blob/main/docs/reference/privacy-telemetry.md.

```
chemOrc system telemetry [flags]
```

### Options

```
  -h, --help[=true|false]   help for telemetry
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

* [chemOrc system](chemOrc_system.md)	 - Act on the whole chemOrc installation: instances, checks and the log, plug-ins, history, telemetry, completion with Tab, maintenance
* [chemOrc system telemetry disable](chemOrc_system_telemetry_disable.md)	 - Stop reporting: sends a withdrawal notice, then turns telemetry off
* [chemOrc system telemetry enable](chemOrc_system_telemetry_enable.md)	 - Agree to the monthly report (makes the install's key, schedules the daily job)
* [chemOrc system telemetry preview](chemOrc_system_telemetry_preview.md)	 - Show the exact report that would be sent now (sends nothing)
* [chemOrc system telemetry register](chemOrc_system_telemetry_register.md)	 - Register an e-mail address for the Chemotion ELN mailing list (optional; sends the address only)
* [chemOrc system telemetry status](chemOrc_system_telemetry_status.md)	 - Show whether telemetry is on and when it last reported

