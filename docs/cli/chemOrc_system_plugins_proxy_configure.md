## chemOrc system plugins proxy configure

Set up reverse proxy parameters

### Synopsis

Set up the reverse proxy: its type, its ports, and where its certificates come
from. Once it is set up, what you don't give stays as it is. The Shibboleth sign-in needs Apache and
has commands of its own (`system plugins sign-in shibboleth`).

```
chemOrc system plugins proxy configure [flags]
```

### Options

```
      --dashboard-port int   Port of Traefik's dashboard on this machine only (only used with --type=traefik; default: the one it has, else the first free one from 24370)
  -h, --help[=true|false]    help for configure
      --http-port int        HTTP port (default 80)
      --https-port int       HTTPS port (default 443)
      --ssl-cert string      File with your own certificate (PEM), for --ssl-type custom; chemOrc checks it and keeps a copy
      --ssl-chain string     File with the intermediate certificates (not needed when they are in the certificate's file)
      --ssl-email string     Your email address for Let's Encrypt, which writes to it about your certificates (required with --ssl-type=letsencrypt)
      --ssl-key string       File with the certificate's private key, without a password (not needed when the key is in the certificate's file)
      --ssl-type string      SSL configuration: none, self-signed, letsencrypt, custom (default "none")
      --type string          Reverse proxy type: nginx, traefik, or apache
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

* [chemOrc system plugins proxy](chemOrc_system_plugins_proxy.md)	 - Manage reverse proxy (Nginx / Traefik / Apache)

