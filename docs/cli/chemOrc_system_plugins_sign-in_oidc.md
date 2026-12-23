## chemOrc system plugins sign-in oidc

Set up the OpenID Connect sign-in step by step: register the ELN, save the sign-in, test it

### Synopsis

Set up OpenID Connect, so that users sign in to the ELN with an account at a provider such as your institution's
login service. The ELN has to be registered with the provider first (that can take days), so the setup is a checklist
that shows where you are, from what is there. There are four steps for each instance: an https address, the
registration, the sign-in in the ELN, the test. This works with any reverse proxy, or none.
Without a subcommand it shows the checklist and a menu whose first entry is the next thing to do.

```
chemOrc system plugins sign-in oidc [flags]
```

### Options

```
  -h, --help[=true|false]   help for oidc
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

* [chemOrc system plugins sign-in](chemOrc_system_plugins_sign-in.md)	 - Set up how users sign in to the ELN with an account elsewhere: OpenID Connect or Shibboleth
* [chemOrc system plugins sign-in oidc disable](chemOrc_system_plugins_sign-in_oidc_disable.md)	 - Switch the OpenID Connect sign-in off; what is saved stays, so that it can be switched on again
* [chemOrc system plugins sign-in oidc set](chemOrc_system_plugins_sign-in_oidc_set.md)	 - Save the OpenID Connect sign-in in the ELN and switch it on
* [chemOrc system plugins sign-in oidc show](chemOrc_system_plugins_sign-in_oidc_show.md)	 - Show the steps of the OpenID Connect sign-in, the return address and the text to send to the provider
* [chemOrc system plugins sign-in oidc test](chemOrc_system_plugins_sign-in_oidc_test.md)	 - Run the checks of the finished OpenID Connect sign-in; fails when one fails

