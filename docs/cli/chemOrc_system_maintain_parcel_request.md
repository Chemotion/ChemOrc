## chemOrc system maintain parcel request

Write a parcel request: the images one instance of this host needs

### Synopsis

Write a parcel request on the air-gapped host: a small YAML file that names the
chemOrc version, the instance, its services that run with their exact images
(pins of `instance settings services version` included), the target ELN version and
the platform of this host's Docker engine. Carry it to a network-connected machine
and run `system maintain parcel export --request <file>` there, with the same chemOrc
version: the parcel then carries exactly these images, for this platform.

The target ELN version is this chemOrc's own (for `parcel upgrade`) unless
--eln-version names the version the instance runs now (to bring back its images
with `parcel load`). The file holds no secrets.

```
chemOrc system maintain parcel request [flags]
```

### Options

```
      --eln-version string   ELN version the parcel brings (default: this chemOrc's, 4.0.2; or the version the instance runs now)
      --format string        Format the parcel shall have: tar.gz (compressed) or tar (default: the exporting machine decides)
  -h, --help[=true|false]    help for request
  -n, --name string          Name of the instance the parcel is for (defaults to the selected instance)
      --out string           Path of the request file (default: <instance>.parcel-request.yml)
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

* [chemOrc system maintain parcel](chemOrc_system_maintain_parcel.md)	 - Build and use air-gap transfer parcels (Docker images for one instance); Beta

