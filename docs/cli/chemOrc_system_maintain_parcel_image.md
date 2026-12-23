## chemOrc system maintain parcel image

Build an air-gap parcel of one image (a service's other version)

### Synopsis

Build an air-gap parcel that carries one image, e.g. an alternative image of a
service that `instance settings services list` offers. On the air-gapped host,
`system maintain parcel load` loads it and `instance settings services version`
can then use it. Both hosts must run the same chemOrc version.

```
chemOrc system maintain parcel image <image> [flags]
```

### Options

```
      --format string       Format of the parcel: tar.gz (compressed) or tar (default: tar.gz, or tar if the name of the file ends with .tar)
  -h, --help[=true|false]   help for image
      --out string          Output parcel file path
      --platform string     Platform of the images (linux/amd64 or linux/arm64; default: that of this machine's Docker engine)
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

