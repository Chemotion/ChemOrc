# The dashboard

```bash
./chemOrc gui                       # start the dashboard, bound to 127.0.0.1:24366, and open your browser
./chemOrc gui --insecure --token <secret of 16+ characters>   # listen on all addresses, unencrypted (requires an explicit strong token); prefer `gui connect`
```

Without `--insecure` the dashboard listens on this machine only. `--insecure` makes it listen on every
network address, **unencrypted** (the token travels in clear text), and then requires an explicit token;
chemOrc warns when it starts that way. To reach a dashboard on another machine, use `gui connect` (an SSH tunnel)
instead.

Every user of the machine can read `--token` in the process list. On a machine you share,
set the environment variable `CHEMORC_SERVER_TOKEN` instead.

**While the dashboard runs, use it for changes.** Commands that only look (`system
instances`, `instance check status`, `instance check logs`, `system maintain files view`, …) work as usual, but a
command that changes chemOrc's configuration (creating, removing or upgrading an
instance, changing services or configs, `on`, `off`, …) refuses with a message saying the
dashboard is running — otherwise the dashboard would overwrite that change with its own
copy of the configuration. Likewise the dashboard won't start while such a command is
still running, and it won't save `chem_orc.yml` from its system maintain files view; stop the
dashboard and use `./chemOrc system maintain files edit chem_orc.yml` instead. Scheduled backups
(`instance backup snapshot`, `instance backup archive`, `instance backup prune`) are the exception: they run
alongside the dashboard, one operation at a time. The dashboard shuts itself down after
5 idle minutes.

## The dashboard's pages

The side bar on the left has one tab per page, in two groups. The first group is headed by the
name of the selected instance (*No instance yet* before there is one) and holds what belongs to
that instance: Instance, Backups, Services, Users, Logs, Consoles, and Help. The second holds the
rest. The square button beside the title makes a new instance (➕); from the second instance on it
is 🔃, which lists the instances to switch to, and **New instance**.

- **Getting started**: the [steps before your first instance](install.md#before-your-first-instance-the-onboarding).
  It is there, and opens by itself, only while there is no instance.
- **Instance**: the selected instance. At the top its status, how many optional services
  are on (a click opens the Services page), how many of its containers run and how old its newest backups are (**Open Backups**
  leads to them); then **Operations**, one list of what you can do to the instance: start, stop
  and restart, ping, upgrade, patches, the address, the settings file `.env`, the
  [welcome message](../instance/eln-settings.md#welcome-message), duplicate and restore from backup. Each entry has a one-line description and an (i) that explains when to use it, what happens,
  what is kept and how to undo it (on hover, or on keyboard focus).
  Where removed instances left logins behind, **Installation — applies to all instances** lists
  them. Below that is **Advanced**: the rarely used settings
  of the instance (minimal privileges, per-link networks). The **Danger zone** is last, at the
  bottom of the page: resetting the ELN's code (the app volume) and removing the instance.
- **Backups**: the backups of the selected instance (the link `#backups` opens this page): whether
  each kind is backed up, with warnings when something is wrong; **Back up now**; one list of the
  backups with a tab for snapshots and one for archives, each row with **Restore**; the folded
  settings (schedule, where and how long the backups are kept, encryption); and the other ways to
  restore. **Snapshot All Instances** and **Archive All Instances** there run once
  for every instance.
- **Services**: a line for each service of the selected instance, with its state. Switch it on or off, or let
  the ELN get it from another server; a running instance takes the changes over with one restart. A line opens
  for the version, the settings file and the logs ([Services](../instance/services.md)).
- **Users**: on an instance that still has the ELN's default admin account (its address and
  password are publicly known), a card **Secure the admin account** comes first: give the
  account your own e-mail address, name and password. The new address takes
  effect at once, and the card goes away. (The New instance form can set the account up when the
  instance is created; this card is where to finish it when that was skipped or did not work.) Then **Statistics** (the table of `instance users list`) and **Management** (create,
  edit, unlock, reset two-factor sign-in, delete; the list shows each abbreviation and has a field to find a user by name,
  email address or abbreviation, and the delete question names the user). The instance must be
  running.
- **Logs**: the instance's service logs (one service or all, live follow, **Dump Logs**) and
  chemOrc's own log, the lines of `system check log`, with an **Error reference** field: paste
  the reference of an error (`1a2b3c4d/5e6f7a`, or the whole "(reference 1a2b3c4d/5e6f7a)") to see
  only its lines. While it is set, **Since** and **Only lines of** are shown disabled and not
  applied, so they cannot hide the lines; **Clear** brings them back. Without lines it says
  "No lines for this reference in chemOrc's log. Older log files may have been removed."
- **Consoles**: a shell, a Rails console and `psql` in the running instance. They keep running
  while you look at other tabs. When the connection to one ends, **Reconnect** starts a new one.
- **Help**: links to Getting Started, to the documentation of chemOrc and of the Chemotion ELN and to the
  [Chemotion helpdesk](https://chemotion.net/helpdesk), and the **Support Bundle**.
- **All Instances**: every instance in one table: its status, address and ELN version, how many of its containers
  run, its active users (signed in within the last six months, of all users), its optional services and the age of its newest full snapshot and archive. What is wrong with an instance
  stands below its row, and **Only what needs attention** hides the others. A click on
  a column's heading sorts by it, a second click turns the order round. A click on an instance, its services
  or its backups switches to it and opens that page. The page reads
  everything again each minute; the health of the instances comes in a few at a time.
- **Workspace File Explorer**: chemOrc's working folder; view and edit files, upload into and
  download from an instance's folder. chemOrc's own backup credentials (`chem_orc.credentials`,
  a snapshot's `.secrets.env`, an exported backup key) are listed with a lock: opening one shows the
  `cat` command that prints it in a terminal on that machine, never its content. The ELN's own
  configuration files are shown and edited as they are.
- **Plugins**: three sections. *Reverse Proxy Settings* has the proxy and, under it, *Sign-in*.
  *Dashboards* has the System Dashboard, the Log Viewer (Dozzle), the Network Dashboard and, while
  Traefik is the proxy, Traefik's dashboard. *Alerts* sends a message when a scheduled job fails
  ([Alerts](../computer/alerts.md)).
- **Isolated Installations (Beta)**: whether this installation is air-gapped, and the path of a parcel
  (`system maintain parcel`), step by step: *This Computer* with buttons for the steps done here (a built
  parcel is downloaded by your browser), and *Remote computer* with the commands for the steps done on the
  other computer; see
  [Isolated installations](../computer/isolated-installations.md).
- **Advanced**: the history of chemOrc's files, the cleanup (stale Docker resources,
  including unused Chemotion images, then retired instances, as `system maintain cleanup`), the
  outgoing addresses and **Telemetry**. Use the history and the cleanup only when Chemotion
  Support suggests it: these operations can break an installation.

Below the pages, **Tools** opens what you have set up, each in a new tab: **Dozzle (Logs)**, the
**Network Dashboard**, the **Traefik Dashboard** (only while Traefik is the proxy) and the **System
Dashboard**. A stopped one is greyed out; start it on the Plugins page.

At the foot of the rail are the host's details, also the Docker mode: `root`, `rootless` or `Docker Desktop`
([Docker as root](../reference/security.md#docker-as-root)). When a newer chemOrc is out, the button
**Update chemOrc to *version*** updates chemOrc from the dashboard ([Updating chemOrc](../computer/maintenance.md#updating-chemorc)).

A button's colour tells what it does: blue saves, green starts or creates (▶ turns an
instance or a plugin on), red stops (■), amber applies a change to something that is
running, a red outline deletes data, and grey only looks, cancels or moves on. Instance
names are shown in brown italics.

## The token / login flow

Starting the GUI prints a URL containing the **session token** — four short, dash-linked
dictionary words, e.g. `?token=acid-zoom-crane-jolt` — and opens your browser. The browser
gets a code in place of the token: it signs in once, within two minutes, so nobody can use it
after reading it in the machine's process list. The browser exchanges the code (or the token,
if you open the printed URL yourself) for an `httpOnly` session cookie on first load and immediately strips the token out of the visible URL
(so it never ends up in your browser history or a bookmark) — from then on, the
dashboard authenticates via that cookie alone.

- If you lose your session (browser cookie cleared, or you open the dashboard URL
  again without the `?token=` in it), the dashboard shows a **login prompt** where you
  can paste the four-word token again — find it in the terminal output where you ran
  `chemOrc gui`. It is deliberately **not** written to `logs/chem_orc.log` (the log shows
  `<redacted>`), and `chem_orc.yml`, which stores it for a headless server, is readable
  by its owner only.
- A session token ends 24 hours after the dashboard was started, also while it is in
  use; a headless server needs restarting then.
- The **Logout** button in the dashboard stops the entire chemOrc server process (the
  same graceful shutdown a `Ctrl-C` on the terminal triggers) — it's a full session
  end, not just a client-side sign-out.
- The dashboard's own idle-shutdown (5 minutes with no browser activity and no
  operation running) will also stop a local `chemOrc gui` on its own; just re-run it
  to start a fresh session. A `gui headless` server never idles out, and a client ending
  `gui connect` (`Ctrl-C`) closes only its own tunnel: the server runs until Logout, or
  `Ctrl-C` / `SIGTERM` where it runs.
- Repeated failed login attempts from the same address are locked out for a
  cooldown period that increases with further failures — this is a defense against
  guessing the token, not an error you should expect to hit in normal use.

To reach the dashboard of another machine, see [Remote access to the dashboard](remote-access.md).
