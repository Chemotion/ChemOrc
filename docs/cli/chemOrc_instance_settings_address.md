## chemOrc instance settings address

Change the address (URL) the instance is reached at, and whether the reverse proxy routes it

### Synopsis

Change the address of an instance, e.g. when it moves to another host name or
gets one: `address https://eln.example.org`. The new address is saved in chem_orc.yml and in
the instance's compose.orc.yml (its PUBLIC_URL; behind the managed reverse proxy that is
the proxy's public address), and the proxy's configuration follows. A localhost address
carries the instance's port. A running instance reads the new address when it restarts: chemOrc
asks whether to restart it now (--restart does it without asking, also in quiet mode).

The managed reverse proxy routes every instance with a public host name; --no-route keeps this one
out of it (it is reached at its own port, at its address) and --route routes it again. Either
flag alone leaves the address as it is; asked interactively, the question comes after the address
when a proxy is set up.

```
chemOrc instance settings address [<url>] [flags]
```

### Options

```
  -h, --help[=true|false]       help for address
  -n, --name string             Name of the instance
      --no-route[=true|false]   Keep the instance out of the reverse proxy: it is reached at its own port
      --restart[=true|false]    Restart the instance afterwards if it is running, so that it uses the new address (default: ask, or no in quiet mode)
      --route[=true|false]      Route the instance through the reverse proxy (the default for an address with a public host name)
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

