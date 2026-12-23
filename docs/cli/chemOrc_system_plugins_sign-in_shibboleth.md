## chemOrc system plugins sign-in shibboleth

Set up the Shibboleth sign-in step by step: the Apache, the IdP, the registration, the ELN's button, the test

### Synopsis

Set up Shibboleth, so that users sign in to the ELN with their account at your institution. Registering with
the identity provider (IdP) takes days, so the setup is a checklist that shows where you are, from what is there.
First you choose the Apache the browsers reach: chemOrc's own one, or one of your institution. Then come the steps
to make it ready, and three for each instance (register, sign in, test).
Without a subcommand it shows the checklist and a menu whose first entry is the next thing to do.

```
chemOrc system plugins sign-in shibboleth [flags]
```

### Options

```
  -h, --help[=true|false]   help for shibboleth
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
* [chemOrc system plugins sign-in shibboleth apache](chemOrc_system_plugins_sign-in_shibboleth_apache.md)	 - Choose the Apache the browsers reach, and show the files and commands for one of your institution
* [chemOrc system plugins sign-in shibboleth app-id](chemOrc_system_plugins_sign-in_shibboleth_app-id.md)	 - Change the instance's applicationId, a name only inside the Apache
* [chemOrc system plugins sign-in shibboleth check](chemOrc_system_plugins_sign-in_shibboleth_check.md)	 - Run the checks of the finished setup; fails when one fails
* [chemOrc system plugins sign-in shibboleth idp](chemOrc_system_plugins_sign-in_shibboleth_idp.md)	 - Name your IdP: check its metadata, then use it
* [chemOrc system plugins sign-in shibboleth register](chemOrc_system_plugins_sign-in_shibboleth_register.md)	 - Show what the IdP's people need for the registration, save the metadata file, note how far it is
* [chemOrc system plugins sign-in shibboleth sign-in](chemOrc_system_plugins_sign-in_shibboleth_sign-in.md)	 - Switch the ELN's Shibboleth button on or off, and name it
* [chemOrc system plugins sign-in shibboleth status](chemOrc_system_plugins_sign-in_shibboleth_status.md)	 - Show the checklist of the Shibboleth setup for all instances

