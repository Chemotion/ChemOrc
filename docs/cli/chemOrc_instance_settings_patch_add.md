## chemOrc instance settings patch add

Add patches: from the feed, commits of a repository, or git format-patch files

### Synopsis

Add patches to an instance, in one of three forms:

  add --feed <id>           a patch of the ELN patch feed (see `available`), with the patches
                            it requires; each file's sha256 is checked against the feed's
                            index. Air-gapped: --from <folder> with a copy of the feed
  add <repo-url> <sha>...   commits of a chemotion_ELN repository, by full 40-character
                            SHA; the container fetches them (refused when air-gapped)
  add <file|folder>         a `git format-patch` file, or the *.patch files in a folder
                            (applied in name order); works air-gapped

The last two are local patches: chemOrc records them in chem_orc.yml and, before it puts
local and feed patches together, says so and asks (--local-patches-checked in quiet mode).
A version upgrade of a feed patch, or one that supersedes an applied patch, reverts the old
one first; one snapshot covers the whole change.

```
chemOrc instance settings patch add <repo-url> <sha>... | add <file|folder> | add --feed <id> [flags]
```

### Options

```
      --feed string                          Apply this patch of the ELN patch feed (CP-YYYY-NNNN) with what it requires
      --from string                          With --feed: read the feed from this folder (air-gapped installations)
  -h, --help[=true|false]                    help for add
      --local-patches-checked[=true|false]   Local and feed patches go together: you made sure they work together (default: ask, or stop in quiet mode)
  -n, --name string                          Name of the instance
      --restart[=true|false]                 Restart eln and worker afterwards, so that the change takes effect now (default: ask, or no in quiet mode)
      --with-requires[=true|false]           With --feed: also apply the patches it requires that are missing (default: ask, or stop in quiet mode)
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

