## chemOrc system maintain parcel export

Build an air-gap parcel (Docker images) from a parcel request or a compose/version spec

### Synopsis

Build an air-gap parcel on a network-connected machine. With --request, from the
parcel request an air-gapped host wrote (`system maintain parcel request`): exactly the
images it names, for its platform; the request must come from the same chemOrc
version. Without it, every image of the compose file given by --use, for --platform
(default: the platform of this machine's Docker engine). Either way the parcel also
carries the helper images chemOrc runs itself (snapshots, archives, file copies).

```
chemOrc system maintain parcel export [flags]
```

### Options

```
      --format string       Format of the parcel: tar.gz (compressed) or tar (default: tar.gz, or tar if the name of the file ends with .tar)
  -h, --help[=true|false]   help for export
      --out string          Output parcel file path
      --platform string     Platform of the images (linux/amd64 or linux/arm64; default: that of this machine's Docker engine)
      --request string      Parcel request file from the air-gapped host: export exactly its images, for its platform
      --use string          Compose file to export the images of: "embedded" for the one built into chemOrc (ELN 4.0.2, needs no network), or a path or URL of your own (default "embedded")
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

