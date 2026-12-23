## chemOrc instance settings config

Manage configuration files for an instance

```
chemOrc instance settings config [flags]
```

### Options

```
  -h, --help[=true|false]   help for config
  -n, --name string         Name of the instance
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
* [chemOrc instance settings config delete](chemOrc_instance_settings_config_delete.md)	 - Give an instance the eln image's own config file back
* [chemOrc instance settings config list](chemOrc_instance_settings_config_list.md)	 - List the ELN config files chemOrc edits and whether the instance has its own copy
* [chemOrc instance settings config set](chemOrc_instance_settings_config_set.md)	 - Set one key of an ELN config file, starting from the instance's copy or the image's file
* [chemOrc instance settings config test-mail](chemOrc_instance_settings_config_test-mail.md)	 - Send a test e-mail with the instance's saved mail settings
* [chemOrc instance settings config view](chemOrc_instance_settings_config_view.md)	 - View an ELN config file: the settings the ELN reads

