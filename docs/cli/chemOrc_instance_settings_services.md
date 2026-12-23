## chemOrc instance settings services

Manage modular services (enable/disable) for an instance

```
chemOrc instance settings services [flags]
```

### Options

```
  -h, --help[=true|false]   help for services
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
* [chemOrc instance settings services address](chemOrc_instance_settings_services_address.md)	 - Let the ELN get a service from another server, or from this instance again
* [chemOrc instance settings services disable](chemOrc_instance_settings_services_disable.md)	 - Disable a service for an instance
* [chemOrc instance settings services enable](chemOrc_instance_settings_services_enable.md)	 - Enable a service for an instance
* [chemOrc instance settings services list](chemOrc_instance_settings_services_list.md)	 - List the services of an instance: on/off, image, allowed versions, pin and state
* [chemOrc instance settings services rollback](chemOrc_instance_settings_services_rollback.md)	 - Give one service back the image it ran before its last change
* [chemOrc instance settings services version](chemOrc_instance_settings_services_version.md)	 - Give one service another image the service matrix allows (eln and worker together)

