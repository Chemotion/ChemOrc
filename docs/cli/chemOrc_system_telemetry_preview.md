## chemOrc system telemetry preview

Show the exact report that would be sent now (sends nothing)

### Synopsis

Show the report as it would be sent now. The public key and the nonce are shown as <redacted here> (the report that is sent carries the real values), and the signature headers, which are added when it is sent, are left out. Nothing is sent and nothing is stored. The install id is this installation's id, which exists from the first run; it leaves this machine only in a report, so only with telemetry on.

```
chemOrc system telemetry preview [flags]
```

### Options

```
  -h, --help[=true|false]   help for preview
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

* [chemOrc system telemetry](chemOrc_system_telemetry.md)	 - Report, with your consent, how many instances run and which versions (off by default)

