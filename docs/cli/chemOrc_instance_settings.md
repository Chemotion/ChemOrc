## chemOrc instance settings

Change the instance's configuration files, services, address, privileges, archive storage and ELN patches

```
chemOrc instance settings [flags]
```

### Options

```
  -h, --help[=true|false]   help for settings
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

* [chemOrc instance](chemOrc_instance.md)	 - Act on the chosen instance of Chemotion ELN (-i): check, back up, change settings, upgrade, maintain; or make a new one, also by duplicating this one
* [chemOrc instance settings address](chemOrc_instance_settings_address.md)	 - Change the address (URL) the instance is reached at, and whether the reverse proxy routes it
* [chemOrc instance settings backups](chemOrc_instance_settings_backups.md)	 - Keep the snapshots and the archives of an instance on this computer, at a remote place, or both
* [chemOrc instance settings config](chemOrc_instance_settings_config.md)	 - Manage configuration files for an instance
* [chemOrc instance settings networks](chemOrc_instance_settings_networks.md)	 - Put the services on one shared network (default) or on one network per link
* [chemOrc instance settings patch](chemOrc_instance_settings_patch.md)	 - Patch the ELN code of an instance (`chemotion patch` in the image)
* [chemOrc instance settings privileges](chemOrc_instance_settings_privileges.md)	 - Run the services with minimal Linux privileges, or with the images' own (standard)
* [chemOrc instance settings services](chemOrc_instance_settings_services.md)	 - Manage modular services (enable/disable) for an instance

