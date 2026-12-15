## chemOrc instance settings archives

Keep the archives of an instance in a bucket or on another server instead of its folder

### Synopsis

By default the restic archives of an instance are kept in its folder. They can be kept in an S3 bucket, on an SFTP server, a restic REST server, Azure, Google, Backblaze B2 or Swift instead, so that they survive the machine. The snapshots stay in the folder. Where to log in is stored in the archive folder, readable by its owner only; it is not in archives, support bundles or the file explorer.

```
chemOrc instance settings archives [flags]
```

### Options

```
  -h, --help[=true|false]   help for archives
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

* [chemOrc instance settings](chemOrc_instance_settings.md)	 - Change the instance's configuration files, services, address, privileges, archive storage and ELN patches
* [chemOrc instance settings archives local](chemOrc_instance_settings_archives_local.md)	 - Keep the archives of an instance in its folder again
* [chemOrc instance settings archives set](chemOrc_instance_settings_archives_set.md)	 - Keep the archives of an instance in a bucket or on another server
* [chemOrc instance settings archives show](chemOrc_instance_settings_archives_show.md)	 - Show where the archives of an instance are kept (never the logins)
* [chemOrc instance settings archives test](chemOrc_instance_settings_archives_test.md)	 - Try a place for the archives of an instance, or the one set, and change nothing

