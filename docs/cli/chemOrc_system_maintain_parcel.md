## chemOrc system maintain parcel

Build and use air-gap transfer parcels (Docker images for one instance); Beta

### Synopsis

Build and use air-gap transfer parcels: the Docker images of one instance, carried to a host
without internet access. The air-gap features are Beta: expect rough edges, and test a parcel
on a spare instance before you rely on it.

```
chemOrc system maintain parcel [flags]
```

### Options

```
  -h, --help[=true|false]   help for parcel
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

* [chemOrc system maintain](chemOrc_system_maintain.md)	 - Clean up, update chemOrc, move parcels, edit its files or uninstall it
* [chemOrc system maintain parcel export](chemOrc_system_maintain_parcel_export.md)	 - Build an air-gap parcel (Docker images) from a parcel request or a compose/version spec
* [chemOrc system maintain parcel image](chemOrc_system_maintain_parcel_image.md)	 - Build an air-gap parcel of one image (a service's other version)
* [chemOrc system maintain parcel import](chemOrc_system_maintain_parcel_import.md)	 - Create a new instance from an air-gap parcel
* [chemOrc system maintain parcel load](chemOrc_system_maintain_parcel_load.md)	 - Load the images of an air-gap parcel, without creating or upgrading an instance
* [chemOrc system maintain parcel request](chemOrc_system_maintain_parcel_request.md)	 - Write a parcel request: the images one instance of this host needs
* [chemOrc system maintain parcel upgrade](chemOrc_system_maintain_parcel_upgrade.md)	 - Upgrade an existing instance from an air-gap parcel

