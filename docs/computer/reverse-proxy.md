# Setting up a reverse proxy

A reverse proxy is a program in front of your ELN instances. It answers on the standard web ports
(80 and 443), tells the instances apart by their host name, and gives them HTTPS. With a proxy, each
instance can have an address like `https://eln.example.org`, and the instances' own ports are closed to
other computers. Use one as soon as anyone else uses your ELN.

chemOrc sets up and looks after the proxy: after you add, remove or re-address an instance, it updates
the proxy by itself.

**Before you start**

- Each instance needs its own host name, for example `https://eln.example.org` (see
  [Giving an instance its address](#giving-an-instance-its-address)). A proxy tells instances apart by it.
- Ports 80 and 443 must be free on the server, or you choose others.
- For HTTPS, see [HTTPS with Let's Encrypt or your own certificate](https.md).
- If you run an nginx or Apache of your own already, use
  [your own reverse proxy](own-reverse-proxy.md) instead.

## Choosing nginx, Apache or Traefik

| Proxy | Take it when |
| --- | --- |
| **nginx** | You have no other wish. A plain, common choice. |
| **Apache** | You want sign-in with Shibboleth ([Sign-in with Shibboleth or OpenID Connect](sign-in.md)). Only Apache can do that. |
| **Traefik** | You also run other containers that Traefik should route, by their labels. |

You can change the type later: from nginx to Traefik or Apache directly; from Traefik or Apache to
another type by removing the proxy first (its folder is kept aside) and setting up the new one.

## Steps

1. **Open the Plugins page** in the dashboard and find the reverse proxy.
2. **Choose the type** and the ports (80 and 443 unless you need others).
3. **Choose the SSL mode**: *None (HTTP only)*, *Self-signed*, *Let's Encrypt* or *User-provided
   certificate*. See [HTTPS](https.md). Self-signed is enough to try things out; browsers warn about it.
4. **Save and start the proxy.** chemOrc starts it and routes your instances.
5. **Give each instance its address** (see below), and restart the instances that were running, as
   chemOrc asks.

![The reverse proxy form on the Plugins page, before a proxy is set up](../images/reverse-proxy-form.png)

### Giving an instance its address

On the instance's page, open **Operations** and choose the address operation. Use a full web address
with a host name, for example `https://eln.example.org`. Instances on `localhost` keep their own address
and are not routed.

### The page you see before an instance is routed

While no instance is routed, and for an address that no instance has, every proxy type answers with a
small page that says "Create an ELN instance to continue" and links to the documentation. Its HTTP status is
404. Over HTTPS it comes with the certificate the proxy serves by default (with Let's Encrypt, a self-signed
one), never one of an instance. For an instance that is off or starting, see
[When the ELN is not there](#when-the-eln-is-not-there).

## Taking the proxy away

On the Plugins page, press **Remove** in the proxy's card. chemOrc stops it and moves its folder
aside (`proxy.removed-<YYYYMMDD-HHMMSS>`, with its certificates and logs). Each instance gets its own
address back once it is restarted, which chemOrc offers. The Network Dashboard, which reads the proxy's log,
is stopped. While the proxy handles a Shibboleth sign-in, or an ELN shows the Shibboleth button, chemOrc
refuses: [take Shibboleth off](shibboleth.md#switching-it-off) first, so that the ELN's Shibboleth address is
never reachable without a proxy that guards it.

> ### On the command line
>
> ```bash
> ./chemOrc system plugins proxy configure --type nginx --https-port 443 --ssl-type self-signed
> ./chemOrc system plugins proxy start
> ./chemOrc system plugins proxy status
> ./chemOrc instance settings address https://eln.example.org
> ./chemOrc system plugins proxy remove
> ```
>
> `proxy configure` without flags asks for everything. `--type` takes `nginx`, `traefik` or `apache`.
> With `-q`, give every flag you need. Restart an instance that was running with
> `./chemOrc restart -i <name>`.

## Details

### Addresses and ports

The proxy tells instances apart by host name, so give each instance its own (e.g.
`https://eln.example.org`) as its web address. Once a proxy is configured, such an instance's
`PUBLIC_URL` (the address the ELN builds its links from, also used by NMRium and
ChemDesktop) becomes the proxy's: `https://<host>` with SSL, `http://<host>` without, plus
the port when it isn't 443/80. `system plugins proxy configure` updates it and names the instances
concerned; restart those that are running (`./chemOrc restart -i <name>`).

After a change of the
proxy's type (nginx to Traefik, say), and with a new Traefik, the proxy can't reach them until then;
the command offers to restart them, and so does the Plugins page.

A `PUBLIC_URL`
of your own in an instance's `.env` (`instance settings config set .env`) does not change this: the
ELN uses the one chemOrc sets for the container, and chemOrc warns when the two differ.

Instances on
`localhost` keep their own address and get no proxy entry, and so does an instance kept out of the
proxy on purpose: `instance settings address --no-route` (or `instance new fresh --no-proxy`; in the
dashboard the **Through the reverse proxy** switch under the instance's Address, or the New instance
form) marks it with `no_proxy: true` in `chem_orc.yml`, and it is reached at its own port at the
address it has; `--route` routes it again. A running instance reads the change when it restarts
(the command offers it).

You configure the proxy once: after every command that adds, removes or re-addresses an instance, chemOrc
updates the proxy's configuration and restarts a running proxy if it changed. With SSL, nginx and Apache
redirect plain-HTTP visitors to the HTTPS port you configured.

Long exports, imports and uploads get
through: the proxy waits five minutes for the ELN's answer (Traefik without a limit), and an upload may
take as long as data keeps arriving (with Traefik one hour).

### Traefik's dashboard

Traefik's dashboard is published on
`127.0.0.1` only, on port 24370 (the next free port when that one is taken; never a port of
another plugin), and has no sign-in of its own. Choose another port with
`system plugins proxy configure --dashboard-port`, which also asks for it, or in the Plugins page's
proxy form. chemOrc's dashboard serves it at
`/traefik/` on its own address, behind the dashboard's sign-in: with Traefik configured, the
Plugins page shows an **Open Traefik Dashboard** link (a new tab) under *Dashboards*, *Traefik*, the
same locally and through `gui connect`. With nginx or Apache configured, or no proxy at all,
`/traefik/` says so; with Traefik stopped, it says Traefik's dashboard is not answering.
`system plugins proxy status` prints both addresses. To reach it without the dashboard, forward
the port yourself: `ssh -L 24370:127.0.0.1:24370 <server>` (with the port `proxy status` prints),
then open `http://127.0.0.1:24370/dashboard/`.

### Changing the type

chemOrc changes the proxy from nginx to Traefik or to Apache: run
`system plugins proxy configure` with the new type (the Plugins page: choose it in the proxy form). It
stops nginx and starts the new proxy. Let's Encrypt certificates that are still valid move along: Apache
reads nginx's, and Traefik takes them over and renews them from then on. Every other change (Traefik or Apache to anything else) goes through removing the
proxy: `system plugins proxy remove`, then set up the new one from the start.

### When the changed proxy doesn't start

If the proxy doesn't start with its new settings (its port is taken, say, or its image can't be
downloaded), chemOrc goes back: it writes the settings the proxy last worked with, starts it with
those, and tells you why the new ones failed. This holds for a new type, and for any other change of
the proxy's settings. Remove the cause, then configure the proxy again.

### Your own containers behind chemOrc's Traefik

Traefik also routes containers that are not
chemOrc's, by their labels, while chemOrc manages Traefik itself. A container needs the network and the
label that `system plugins proxy status` prints (the Plugins page shows them in the proxy's card), and
Traefik's usual router labels. For example, with Let's Encrypt:

```yaml
services:
  wiki:
    image: example/wiki
    networks: [chemorc]
    labels:
      - traefik.enable=true
      - net.chemotion.orc.proxy=chemorc-proxy-1a2b3c4d        # as `proxy status` prints it
      - traefik.docker.network=chemorc-proxy-1a2b3c4d-shared  # as `proxy status` prints it
      - traefik.http.routers.wiki.rule=Host(`wiki.example.org`)
      - traefik.http.routers.wiki.entrypoints=websecure
      - traefik.http.routers.wiki.tls.certresolver=myresolver
      - traefik.http.services.wiki.loadbalancer.server.port=8080
networks:
  chemorc:
    name: chemorc-proxy-1a2b3c4d-shared
    external: true
```

With a self-signed certificate or one of your own, use `traefik.http.routers.wiki.tls=true` in place of the `certresolver` label (the certificate must cover the host name); without HTTPS the entry point is `web` and there is no `tls` label. chemOrc never changes such
containers. Before Traefik stops or goes (`proxy stop`, `proxy remove`, uninstalling chemOrc), chemOrc
names them and asks you to type `traefik` to go on; in quiet mode `proxy stop` and `proxy remove` need
`--force` for that. The network and the label are this installation's: they stay as long as the
installation keeps its identity (a site recovery that doesn't take over the old identity gives new ones).

### When the ELN is not there

Visitors see a page that says why, instead of the proxy's error page:

- **switched off**, after `off`;
- **starting**, with what it does at the moment (migrating the database, say);
- **under maintenance**, during an upgrade, a restore, a reset or a change of a service's version;
- **not reachable**, with the advice to tell the administrator, for everything chemOrc did not do
  itself, such as a crash or a restart of the server.

The page reloads by itself until the ELN is back. Programs get the same as JSON (`state`, `title`,
`text`). If chemOrc is interrupted, "starting" and "under maintenance" turn into "not reachable" after 15
minutes. With Traefik a small extra container serves the page. This needs chemOrc's own proxy; with a
proxy of your own, set up its error page there.

### How the proxy reaches the instances

- **The instance's own port is closed to other computers.** An instance the proxy serves
  publishes its port (e.g. 4100) on `127.0.0.1` only, so nobody can go around the proxy,
  its HTTPS and its sign-in. On the server itself, and through an SSH tunnel
  (`ssh -L 4100:127.0.0.1:4100 server`), it still answers. chemOrc writes this in the
  instance's `compose.orc.yml` (`ports: !override` with `127.0.0.1:<port>:4000`);
  `compose.yml` keeps the plain port. When the instance leaves the proxy (its address goes
  back to `localhost`, or the proxy configuration no longer routes it), the port is
  published on all interfaces again. To publish it differently yourself, write
  `ports: !override [...]` for `eln` in the instance's `compose.override.yml`. A change of
  the published port takes effect when the instance restarts.
- **`on` refuses a port that something else already answers.** Before starting a stopped instance,
  chemOrc sends one request to the instance's own published port. If a program answers there
  (Docker Desktop publishes a port another program in WSL already holds, and that program's
  answer would pass the startup check), `on` stops with an error naming the port and the server
  that answered. Stop that program or change the instance's port, then start it again. An
  instance without a published port of its own (reached only through its address) is not probed.
- **Each instance has a network of its own with the proxy**, named
  `chemorc-proxy-<start of the installation id>-<instance folder>`. Only the instance's ELN and the proxy are on it,
  so instances can't reach each other through the proxy's network. The proxy reaches the
  ELN on it directly (nginx and Apache at `<instance folder>-eln:4000`). chemOrc creates
  these networks when the proxy is configured or an instance is added, keeps them while
  the proxy is stopped (so the instances can still start), and removes those no instance
  needs any more once nothing uses them.
- **An instance that runs while you set the proxy up** is joined to its network at once.
  Restart it once (`./chemOrc restart -i <name>`), so its port moves to `127.0.0.1`.

**Traefik and the Docker socket (for administrators).** Traefik finds the instances by
reading Docker's socket (`/var/run/docker.sock`, mounted read-only). Read-only refers to
the file, not to what can be done through it: whoever controls the Traefik container can
use the socket to control Docker, and so the server. Keep Traefik's image up to date. To
narrow this, put a read-only Docker socket proxy (one that allows only the container
and network queries Traefik needs) between Traefik and Docker, through your own
`proxy/compose.yml` changes; nginx and Apache don't use the socket (only certbot's
renewal hook signals the web server through it).
