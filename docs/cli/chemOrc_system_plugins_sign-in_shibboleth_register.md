## chemOrc system plugins sign-in shibboleth register

Show what the IdP's people need for the registration, save the metadata file, note how far it is

### Synopsis

Print the values the IdP's people need and the text of the e-mail to them. --save <file> writes the
metadata file to attach (it asks before it overwrites a file). --state sent, confirmed or none notes how far the
registration is; interactively you are asked.

```
chemOrc system plugins sign-in shibboleth register [flags]
```

### Options

```
  -h, --help[=true|false]   help for register
      --save string         Write the metadata file for the IdP to this file
      --state string        Note how far the registration is: sent, confirmed or none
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

* [chemOrc system plugins sign-in shibboleth](chemOrc_system_plugins_sign-in_shibboleth.md)	 - Set up the Shibboleth sign-in step by step: the Apache, the IdP, the registration, the ELN's button, the test

