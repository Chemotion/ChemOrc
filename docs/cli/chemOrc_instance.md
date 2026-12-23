## chemOrc instance

Act on the chosen instance of Chemotion ELN (-i): check, back up, change settings, upgrade, maintain; or make a new one, also by duplicating this one

```
chemOrc instance [flags]
```

### Options

```
  -h, --help[=true|false]   help for instance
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

* [chemOrc](chemOrc.md)	 - CLI for Chemotion ELN
* [chemOrc instance backup](chemOrc_instance_backup.md)	 - List, create, schedule, prune and restore the backups of an instance
* [chemOrc instance check](chemOrc_instance_check.md)	 - Look at the instance: its status, its logs, whether its backups read back intact
* [chemOrc instance maintain](chemOrc_instance_maintain.md)	 - Open a console in the instance, copy files in or out, reset the ELN's code (the app volume) or remove it
* [chemOrc instance new](chemOrc_instance_new.md)	 - Create a new instance: fresh, from a backup or as a duplicate of an existing one (to restore an existing instance, or roll back an upgrade, use `instance backup restore`)
* [chemOrc instance settings](chemOrc_instance_settings.md)	 - Change the instance's configuration files, services, address, privileges, archive storage and ELN patches
* [chemOrc instance upgrade](chemOrc_instance_upgrade.md)	 - Upgrade (the selected) instance of chemOrc
* [chemOrc instance users](chemOrc_instance_users.md)	 - Manage users such as create, update and delete users and unlock them for Chemotion ELN

