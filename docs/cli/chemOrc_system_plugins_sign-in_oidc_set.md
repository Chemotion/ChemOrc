## chemOrc system plugins sign-in oidc set

Save the OpenID Connect sign-in in the ELN and switch it on

### Synopsis

Read the provider's description from its issuer address, check that the ELN can work with it, and save the
sign-in in the ELN: --issuer (an https address), --client-id and the client secret, both from the provider, and --label, the
name on the button ("Login with <label>"). What is not given stays as it is. The client secret is asked for
without showing it, or read from the first line of the file given with --secret-file. It is never a
flag, and left empty it stays as it is. Other sign-in services stay as they are. The ELN reads the setting when it starts, so
the instance has to restart; you are asked.

```
chemOrc system plugins sign-in oidc set [flags]
```

### Options

```
      --client-id string     Client ID the provider gave the ELN
  -h, --help[=true|false]    help for set
      --issuer string        Issuer of the provider: an https address
      --label string         Name on the button: it reads "Login with <label>"
  -n, --name string          Name of the instance
      --secret-file string   File whose first line is the client secret (else asked for without showing it; empty keeps the saved one)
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

* [chemOrc system plugins sign-in oidc](chemOrc_system_plugins_sign-in_oidc.md)	 - Set up the OpenID Connect sign-in step by step: register the ELN, save the sign-in, test it

