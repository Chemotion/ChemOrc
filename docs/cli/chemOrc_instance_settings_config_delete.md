## chemOrc instance settings config delete

Give an instance the eln image's own config file back

### Synopsis

Give an instance the eln image's own config file back: chemOrc writes the image's file into the app volume (the copy the ELN reads) and removes the instance's copy in shared/pullin. It accepts only the names `instance settings config list` shows: config/<file>.yml (e.g. config/spectra.yml) or .env; any other path is refused. With --key, only that key of a file edited key by key gets the value the image's file has (or goes, when the image's file doesn't have it); the rest of the file stays.

```
chemOrc instance settings config delete [filename] [flags]
```

### Options

```
  -h, --help[=true|false]   help for delete
      --key string          Dotted config key to give the image's value back, leaving the rest of the file intact (files edited key by key only)
  -n, --name string         Name of the instance
      --section string      Section of the file to change: shared (every environment) or production (only what the ELN runs as); without it chemOrc picks the one the ELN reads the key from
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

* [chemOrc instance settings config](chemOrc_instance_settings_config.md)	 - Manage configuration files for an instance

