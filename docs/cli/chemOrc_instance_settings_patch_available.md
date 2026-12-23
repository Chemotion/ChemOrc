## chemOrc instance settings patch available

List the patches of the feed for an instance, as a dependency tree

### Synopsis

List the patches the maintainers published in the ELN patch feed for an instance:
those that apply to its ELN version and that it lacks or has at an older version, and those
it has. Each patch is indented under the patches it requires. With --all it also lists
private, superseded, withdrawn and inapplicable patches, each with the reason.

It downloads the feed's index first; offline (or air-gapped) it uses the last copy. On an
air-gapped installation, --from reads a copy of the feed from a folder. While the feed
has published no index yet it says so; that is no error.

```
chemOrc instance settings patch available [flags]
```

### Options

```
      --all[=true|false]    Also list private, superseded, withdrawn and inapplicable patches, with the reason
      --from string         Read the feed from this folder (a copy of index.yml and the patch files, for air-gapped installations)
  -h, --help[=true|false]   help for available
  -n, --name string         Name of the instance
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

* [chemOrc instance settings patch](chemOrc_instance_settings_patch.md)	 - Patch the ELN code of an instance (`chemotion patch` in the image)

