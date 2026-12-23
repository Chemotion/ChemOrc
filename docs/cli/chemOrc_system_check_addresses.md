## chemOrc system check addresses

List the internet addresses the ELN, its services, browsers and chemOrc contact

### Synopsis

List every internet address that the ELN, its services, the users' browsers, chemOrc and Docker
contact, with what each is for and what does not work without it. A site with a strict firewall
allows these. Addresses that an administrator sets up (a mail server, an archive, an identity provider,
data collectors) are not in the list.

With --test, each address is tried once with a plain GET: the ELN's from inside its container, the
spectra service's from its own, chemOrc's and Docker's from this machine (the proxy variables
apply). A browser's address can't be tried from here. Any HTTP answer, also 401, 403 or 404, counts
as reachable. An air-gapped installation refuses the test and contacts nothing.

```
chemOrc system check addresses [flags]
```

### Options

```
  -h, --help[=true|false]   help for addresses
  -n, --name string         Instance to test from (default: the selected one)
      --test[=true|false]   Try each address once and say which can be reached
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

* [chemOrc system check](chemOrc_system_check.md)	 - Look at the installation: the system and Docker, chemOrc's log

