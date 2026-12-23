## chemOrc instance settings backups archives folder

Choose the folder on this computer the archives of an instance are kept in, and move them there

### Synopsis

By default the archives (the incremental, encrypted restic history) of an instance are kept in its folder. Another folder can hold them instead: on another disk, behind a link, or on a network mount (sshfs, NFS, SMB). It must be empty or hold only this instance's archives, may not be used by another instance or by the other kind of backup, and must be writable by you and by Docker: a short container tries it. The archives there now are moved into the new folder, after a warning that says how much moves and a confirmation (--move in quiet mode). --default goes back to the instance's own folder. Removing the instance or uninstalling chemOrc never touches a folder outside the instance's folder. A network folder works for archives, but a remote place reached over SFTP (`instance settings backups archives set`) is the better choice.

```
chemOrc instance settings backups archives folder [flags]
```

### Options

```
      --default[=true|false]   Keep the archives in the instance's own folder again
  -h, --help[=true|false]      help for folder
      --move[=true|false]      Move the archives there without asking (required in quiet mode when there are any)
  -n, --name string            Name of the instance
      --path string            The folder to keep the archives in, as a full path (made if it doesn't exist); a relative path is taken from the current folder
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

* [chemOrc instance settings backups archives](chemOrc_instance_settings_backups_archives.md)	 - Keep the archives of an instance on this computer, at a remote place (a bucket, another server), or both

