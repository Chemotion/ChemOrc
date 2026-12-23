## chemOrc system telemetry register

Register an e-mail address for the Chemotion ELN mailing list (optional; sends the address only)

### Synopsis

You can register an e-mail address for the Chemotion ELN mailing list. Only the address is sent, to the chemOrc developers, who add it to the list and do not store it anywhere else. It is not linked to this installation or to telemetry. You unsubscribe through the list itself. Nothing else is sent: no install id, no version, nothing about your instances; it works with telemetry off. chemOrc does not store the address and does not write it to its log. An air-gapped installation cannot register, nor can any while the receiver does not answer yet. If the address cannot be delivered, the command fails and you can run it again later; until an address was delivered, chemOrc also asks again after each upgrade. In quiet mode give the address with --email. See https://github.com/Chemotion/chemOrc/blob/main/docs/reference/privacy-telemetry.md.

```
chemOrc system telemetry register [flags]
```

### Options

```
      --email string        the e-mail address to register (needed in quiet mode); it is sent once and stored nowhere
  -h, --help[=true|false]   help for register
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

