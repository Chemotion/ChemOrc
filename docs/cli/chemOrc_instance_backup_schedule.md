## chemOrc instance backup schedule

View or set when backups and prunes run, and what a prune keeps

```
chemOrc instance backup schedule [flags]
```

### Options

```
      --all-instances[=true|false]       set the one schedule that backs up every instance (but retired ones), one after the other, with one summary
      --archive string                   restic archive periodicity: disabled|hourly|daily|weekly|monthly
      --default-retention[=true|false]   retention: go back to the defaults (--keep-* flags given apply on top)
  -h, --help[=true|false]                help for schedule
      --keep-days string                 retention: snapshots and archives kept, all of them, for this many days
      --keep-monthly string              retention: monthly snapshots and archives kept (one per month, the newest months)
      --keep-weekly string               retention: snapshots and archives kept per week, up to 30 days
  -n, --name string                      Name of the instance
      --prune string                     prune periodicity: disabled|hourly|daily|weekly|monthly
      --snapshot string                  snapshot periodicity: disabled|hourly|daily|weekly|monthly
      --verify[=true|false]              run each scheduled snapshot with --verify, so it reads itself through (--verify=false takes it off); needs a snapshot schedule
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

