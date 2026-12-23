## chemOrc

CLI for Chemotion ELN

### Synopsis

Chemotion ELN is an Electronic Lab Notebook solution.
Developed for researchers, the software aims to work for you.
See, https://www.chemotion.net.

```
chemOrc [flags]
```

### Options

```
      --accept-rootful-docker[=true|false]   accept the risk of a Docker engine that runs as root (sticky - persists to chem_orc.yml once passed; --accept-rootful-docker=false takes it back): on Linux, root in a container is then root on the machine, and chemOrc refuses to act unless you accept that. Docker's rootless mode, and Docker Desktop, need no acceptance: https://docs.docker.com/engine/security/rootless/
      --accessible[=true|false]              accessible mode (sticky - persists to chem_orc.yml once passed; --accessible=false turns it off): a marker before each menu item for what it does, a colour-blind-safe palette, and plain prompts for screen readers. It turns on by itself, for that run only, on a terminal without colour (NO_COLOR, TERM=dumb)
      --airgap[=true|false]                  mark this installation as air-gapped (sticky - persists to chem_orc.yml once passed, even on the very first run): chemOrc will refuse to contact the outside world on every future invocation, with or without this flag
      --cli[=true|false]                     start with the text menu, not the dashboard (without a command, chemOrc opens the dashboard where a display exists, else the text menu; this flag stores the text menu, chemOrc gui the dashboard)
  -d, --debug[=true|false]                   enable logging of debug messages
      --dry-run[=true|false]                 show what commands would be executed without running them
  -h, --help[=true|false]                    help for chemOrc
  -q, --quiet[=true|false]                   use chemOrc in scripted mode i.e. without an interactive prompt
  -i, --selected-instance string             select an existing instance of Chemotion ELN when starting chemOrc
```

### SEE ALSO

* [chemOrc gui](chemOrc_gui.md)	 - Manage GUI server and client tunnels for Chemotion ELN
* [chemOrc instance](chemOrc_instance.md)	 - Act on the chosen instance of Chemotion ELN (-i): check, back up, change settings, upgrade, maintain; or make a new one, also by duplicating this one
* [chemOrc off](chemOrc_off.md)	 - Stop the selected instance of Chemotion ELN
* [chemOrc on](chemOrc_on.md)	 - Start the selected instance of Chemotion ELN
* [chemOrc restart](chemOrc_restart.md)	 - Restart the selected instance of Chemotion ELN
* [chemOrc switch](chemOrc_switch.md)	 - Switch to an instance of Chemotion ELN
* [chemOrc system](chemOrc_system.md)	 - Act on the whole chemOrc installation: instances, checks and the log, plug-ins, history, telemetry, completion with Tab, maintenance

