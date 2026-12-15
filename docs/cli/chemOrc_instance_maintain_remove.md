## chemOrc instance maintain remove

Remove an existing instance of Chemotion ELN

```
chemOrc instance maintain remove [flags]
```

### Options

```
      --force[=true|false]          force remove an instance (very risky)
  -h, --help[=true|false]           help for remove
  -n, --name string                 name of the instance to remove
      --with-backups[=true|false]   also delete the instance's snapshots and archives (interactive only; by default they are kept in instances/<name>.removed-<date>/)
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

* [chemOrc instance maintain](chemOrc_instance_maintain.md)	 - Open a console in the instance, copy files in or out, reset the ELN's code (the app volume) or remove it

