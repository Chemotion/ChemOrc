## chemOrc instance settings archives local

Keep the archives of an instance in its folder again

### Synopsis

The archives at the bucket or server stay there; chemOrc no longer lists or prunes them. The stored logins are removed. New archives go into the instance's folder.

```
chemOrc instance settings archives local [flags]
```

### Options

```
  -h, --help[=true|false]   help for local
  -n, --name string         Name of the instance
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

* [chemOrc instance settings archives](chemOrc_instance_settings_archives.md)	 - Keep the archives of an instance in a bucket or on another server instead of its folder

