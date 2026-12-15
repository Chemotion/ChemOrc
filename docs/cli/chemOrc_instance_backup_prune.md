## chemOrc instance backup prune

Apply age-based retention rules to prune older snapshots or restic archives

### Synopsis

Apply the instance's retention rules: delete the snapshots, or forget the restic archives,
that are past them. It asks first. Quiet mode can't ask: it prunes only with --force, and
fails without it.

```
chemOrc instance backup prune [flags]
```

### Options

```
      --all-instances[=true|false]   prune every instance (but retired ones), one after the other, with one summary
      --force[=true|false]           Force execution without confirmation prompt
  -h, --help[=true|false]            help for prune
  -n, --name string                  Name of the instance
      --type string                  The type of backups to manage ('snapshot' or 'archive')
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

* [chemOrc instance backup](chemOrc_instance_backup.md)	 - List, create, schedule, prune and restore the backups of an instance

