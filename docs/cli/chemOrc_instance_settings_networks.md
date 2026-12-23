## chemOrc instance settings networks

Put the services on one shared network (default) or on one network per link

### Synopsis

Put the services of an instance on one shared network (shared, the default: as the
ELN release's compose.yml does), or give each pair of services that talk to each other a
network of their own (per-link).

With per-link, a service reaches only the services it needs: eln and worker reach the
database, spectra, the converter, Ketcher and Indigo; eln also pdftext; spectra reaches
msconvert. The database, Ketcher, Indigo, pdftext and msconvert get no internet access;
eln, worker, spectra (NMR prediction) and the converter keep it. A compromised companion
service can then reach far less. Each instance uses about eight Docker networks instead
of one: with Docker's default address pools (room for about 30 networks) set
default-address-pools in Docker's daemon.json before you switch it on for many instances.
A network or network_mode your compose.override.yml sets for a service is in the way:
per-link is refused while one is tagged !override or !reset.

Containers take the change when they are created again: chemOrc asks whether to restart
a running instance (--restart does it without asking, also in quiet mode).

```
chemOrc instance settings networks [flags]
```

### Options

```
  -h, --help[=true|false]   help for networks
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
* [chemOrc instance settings networks per-link](chemOrc_instance_settings_networks_per-link.md)	 - Give each pair of services that talk a network of their own
* [chemOrc instance settings networks shared](chemOrc_instance_settings_networks_shared.md)	 - Put all services on the one network of compose.yml (the default)

