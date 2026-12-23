## chemOrc system plugins sign-in shibboleth apache

Choose the Apache the browsers reach, and show the files and commands for one of your institution

### Synopsis

Choose the Apache in front of the ELN. Only Apache can do Shibboleth.
  chemorc         chemOrc's own reverse proxy; it does everything by itself
  own             an Apache of your institution, without Shibboleth: chemOrc makes the files for it
  own-shibboleth  an Apache of your institution that has Shibboleth already
chemOrc never changes an Apache of your institution: it writes the files into the folder shibboleth and shows the
commands to put them in place. --elsewhere says that this Apache runs on another machine or in a container; without
it the port of the ELN is open on this machine only. --show shows the files and commands again.

```
chemOrc system plugins sign-in shibboleth apache [chemorc|own|own-shibboleth] [flags]
```

### Options

```
      --elsewhere[=true|false]   This Apache runs on another machine or in a container
  -h, --help[=true|false]        help for apache
      --show[=true|false]        Show the files and commands for an Apache of your institution again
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

