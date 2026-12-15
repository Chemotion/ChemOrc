## chemOrc system maintain cleanup

Remove stale Docker containers, volumes, networks and images

### Synopsis

Remove stale Docker containers, volumes and networks of this installation,
then suggest removing the retired instances (those a restore replaced),
with the space it frees, then offer the Chemotion images no container uses: this installation's
images that nothing references any more (selected), and Chemotion images
this installation didn't use (not selected; a warning before the final yes).
Images are removed only interactively: quiet mode lists none and removes
none, --dry-run lists them without removing.

```
chemOrc system maintain cleanup [flags]
```

### Options

```
      --force[=true|false]   Remove the stale containers, volumes and networks without asking (required in quiet mode; never images)
  -h, --help[=true|false]    help for cleanup
```

### Options inherited from parent commands

```
      --accessible[=true|false]    accessible mode (sticky - persists to chem_orc.yml once passed; --accessible=false turns it off): a marker before each menu item for what it does, a colour-blind-safe palette, and plain prompts for screen readers. It turns on by itself, for that run only, on a terminal without colour (NO_COLOR, TERM=dumb)
      --airgap[=true|false]        mark this installation as air-gapped (sticky - persists to chem_orc.yml once passed, even on the very first run): chemOrc will refuse to contact the outside world on every future invocation, with or without this flag
  -d, --debug[=true|false]         enable logging of debug messages
      --dry-run[=true|false]       show what commands would be executed without running them
  -q, --quiet[=true|false]         use chemOrc in scripted mode i.e. without an interactive prompt
  -i, --selected-instance string   select an existing instance of Chemotion ELN when starting chemOrc
```

### SEE ALSO

* [chemOrc system maintain](chemOrc_system_maintain.md)	 - Clean up, update chemOrc, move parcels, edit its files or uninstall it

