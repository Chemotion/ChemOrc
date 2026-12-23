## chemOrc instance settings patch

Patch the ELN code of an instance (`chemotion patch` in the image)

### Synopsis

Patch the ELN code of an instance with commits from a chemotion_ELN repository, or
with `git format-patch` files, without a new image. It runs the image's own
`chemotion patch` (ELN 4.0 and later).

Patches live in the instance's app volume: a restart keeps them, an upgrade (new image)
or `instance maintain reset` drops them, and backups do not contain them: add them again
after going back to a snapshot. A change takes effect when eln and worker start again,
which runs the patch's migrations and recompiles the assets (several minutes).
Each add, revert and reset takes a snapshot first. Patches that change dependencies
(Gemfile, package.json, yarn.lock) need a new image and are refused.

The maintainers publish fixes between ELN releases in the patch feed: `available` lists
those for an instance, `add --feed <id>` applies one with what it requires. Patches added
from a file or a commit are local patches: chemOrc records them and warns before mixing them
with feed patches, but does not check whether they fit together.

```
chemOrc instance settings patch [flags]
```

### Options

```
  -h, --help[=true|false]   help for patch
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
* [chemOrc instance settings patch add](chemOrc_instance_settings_patch_add.md)	 - Add patches: from the feed, commits of a repository, or git format-patch files
* [chemOrc instance settings patch available](chemOrc_instance_settings_patch_available.md)	 - List the patches of the feed for an instance, as a dependency tree
* [chemOrc instance settings patch list](chemOrc_instance_settings_patch_list.md)	 - List the patches of an instance
* [chemOrc instance settings patch reset](chemOrc_instance_settings_patch_reset.md)	 - Remove all patches (back to the release)
* [chemOrc instance settings patch revert](chemOrc_instance_settings_patch_revert.md)	 - Revert a patch

