## chemOrc instance users reset-2fa

Switch off a user's two-factor sign-in, for a user who lost the phone

### Synopsis

Switch off the two-factor sign-in of a user who lost the phone. The user signs in with the password only, and can turn two-factor sign-in on again in the profile.

First make sure the request really comes from that person: call them, or see them.

The password does not change, and neither do API tokens or open sessions. If the phone was stolen rather than lost, change the password as well (`instance users update`).

```
chemOrc instance users reset-2fa [flags]
```

### Options

```
      --email string        email address of the user (the same as --user, which also takes the abbreviation)
  -h, --help[=true|false]   help for reset-2fa
      --user string         email address or abbreviation of the user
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

* [chemOrc instance users](chemOrc_instance_users.md)	 - Manage users such as create, update and delete users and unlock them for Chemotion ELN

