## chemOrc instance settings privileges

Run the services with minimal Linux privileges, or with the images' own (standard)

### Synopsis

Run the services of an instance with minimal Linux privileges, or with the images'
own settings (standard, the default).

minimal writes into the instance's compose.orc.yml that every service drops all Linux
capabilities, may not gain new ones (no-new-privileges) and gets back only those it was
found to need. Switch it on when you want less exposure, for example after a
vulnerability in one of the images is disclosed. standard takes those keys out again.

Your compose.override.yml is merged last and has the final say. Docker Compose adds the
cap_add, cap_drop and security_opt entries there to chemOrc's: a plain
"cap_add: [NET_ADMIN]" under a service gives it one more capability; to drop fewer or to
lift no-new-privileges, tag the key "!override" (replace the list) or "!reset []" (empty
it). The status names your keys and warns what they take away.

Containers take the change when they are created again: chemOrc asks whether to restart
a running instance (--restart does it without asking, also in quiet mode).

```
chemOrc instance settings privileges [flags]
```

### Options

```
  -h, --help[=true|false]   help for privileges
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

* [chemOrc instance settings](chemOrc_instance_settings.md)	 - Change the instance's configuration files, services, address, privileges, archive storage and ELN patches
* [chemOrc instance settings privileges minimal](chemOrc_instance_settings_privileges_minimal.md)	 - Drop every Linux capability the services don't need (written into compose.orc.yml)
* [chemOrc instance settings privileges standard](chemOrc_instance_settings_privileges_standard.md)	 - Run the services with the images' own privileges (the default)

