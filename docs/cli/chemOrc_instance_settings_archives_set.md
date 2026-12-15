## chemOrc instance settings archives set

Keep the archives of an instance in a bucket or on another server

### Synopsis

Choose the storage, its location and logins (asked for, or given with --location, --credentials-file and --storage-key-file), which are tried before anything is stored. Where archives exist already, their password is asked for (--archive-password-file); archives of another instance there are taken over only when confirmed (--take-over). The archives made so far stay in the instance's folder. Quiet mode needs everything from flags.

```
chemOrc instance settings archives set [flags]
```

### Options

```
      --archive-password-file string   A file whose first line is the password of archives that are there already
      --credentials-file string        A file of NAME=value lines with the logins of the storage (# comments and blank lines are ignored); read by chemOrc itself
  -h, --help[=true|false]              help for set
      --location string                The place of the archives, restic's way: s3:https://host/bucket/folder, sftp://user@host//path, rest:https://host/folder, azure:container:/folder, gs:bucket:/folder, b2:bucket:folder, swift:container:/folder
  -n, --name string                    Name of the instance
      --storage-key-file string        The key file of the storage (an SSH private key, a Google service account file); its content is stored
      --take-over[=true|false]         Accept archives of another instance at the location as this instance's (quiet mode refuses them without it)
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

