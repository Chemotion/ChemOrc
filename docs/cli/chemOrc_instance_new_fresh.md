## chemOrc instance new fresh

Create a new instance of Chemotion ELN

```
chemOrc instance new fresh [flags]
```

### Options

```
      --address string               Web-address (or hostname) for accessing the instance (default "http://localhost")
      --admin-email string           E-mail address of the ELN's admin account, set up instead of the default one once the instance has started (with the other --admin-* flags)
      --admin-first-name string      First name of the ELN's admin account
      --admin-last-name string       Last name of the ELN's admin account
      --admin-password-file string   File whose first line is the password of the ELN's admin account (asked for when left out, except in quiet mode)
  -h, --help[=true|false]            help for fresh
  -n, --name string                  Name for the new instance (default "must.be.given")
      --no-proxy[=true|false]        Keep the instance out of the reverse proxy: it is reached at its own port, also with a public host name (change it later with instance settings address --route)
      --no-start[=true|false]        Create the instance without turning it on once its images are downloaded
      --port int                     Host port for the instance (default: a free one is picked)
      --skip-service strings         Optional service to leave out, with its images not downloaded; it can be switched on later (repeat or comma-separate)
      --use string                   Compose file to create the instance with: "embedded" for the one built into chemOrc (ELN 4.0.2, needs no network), or a path or URL of your own (default "embedded")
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

* [chemOrc instance new](chemOrc_instance_new.md)	 - Create a new instance: fresh, from a backup or as a duplicate of an existing one (to restore an existing instance, or roll back an upgrade, use `instance backup restore`)

