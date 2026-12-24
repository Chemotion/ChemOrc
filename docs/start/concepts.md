# How chemOrc works: instances, commands and files

- **Instance** — one running (or stopped) deployment of Chemotion ELN, with its own
  Docker Compose project, port, access address, and data volumes. You can have several
  instances on one machine (e.g. `prod`, `staging`).
- **The `selected` instance** — most commands act on one instance at a time. If you only
  have one instance, chemOrc always uses it. With more than one, you pick the "selected"
  instance once with `chemOrc switch`, or override it per-command with
  `-i/--selected-instance <name>`.
- **The virtualizer (Docker)** — chemOrc orchestrates Chemotion ELN entirely through
  Docker (`docker compose`). Docker Engine (or Docker Desktop, on Windows/macOS) must
  already be installed and running; chemOrc checks the Docker version at startup and
  refuses to proceed if it's missing, not running, or too old (minimum version enforced
  automatically).
- **Menus vs. subcommands** — every command group also works interactively: running
  `chemOrc`, `chemOrc instance`, `chemOrc system`, or any group such as `chemOrc instance
  backup` with no further arguments shows a menu of the actions available for the current
  state (installed/not installed, running/stopped, ...). Every menu action is a real
  subcommand you can run directly; flags only supply input in scripted mode (`-q`), they
  never replace a subcommand. The menu is a convenience, not a separate feature set. What
  acts on the chosen instance is under `instance`; what acts on the whole installation is
  under `system`:

  ```text
  chemOrc
  ├── on · off · restart · switch
  ├── instance            what acts on the chosen instance (-i), and making a new one
  │   ├── check           status · logs · log-dump · backups
  │   ├── backup          list · snapshot · archive · schedule · prune · restore
  │   │                   · encryption (status · on · off · key export)
  │   ├── settings        config (list · view · set · test-mail · delete) · address
  │   │                   · services (list · enable · disable · version · rollback)
  │   │                   · patch (list · available · add · revert · reset)
  │   │                   · privileges (minimal · standard) · networks (shared · per-link)
  │   │                   · backups (snapshots · archives: show · folder · set · test · both · remote-only · local)
  │   ├── users           list · describe · create · update · unlock · reset-2fa · delete
  │   ├── upgrade
  │   ├── maintain        console (shell · rails · psql) · files (in · out) · reset · remove
  │   └── new             fresh · from-backup · duplicate (local · remote)
  ├── system              what acts on the whole installation
  │   ├── instances
  │   ├── check           info · addresses · log
  │   ├── plugins         proxy · dozzle · goaccess · glances (status · configure · start · stop)
  │   │                   · alerts (status · mail · webhook · test · remove)
  │   │                   · sign-in oidc (show · set · test · disable)
  │   │                   · sign-in shibboleth (status · apache · idp · register · sign-in · app-id · check)
  │   ├── history         list · show · diff · enable · disable · restore · prune
  │   ├── telemetry       status · preview · enable · disable · register
  │   ├── completion      enable · disable
  │   └── maintain        cleanup · update · parcel (request · export · import · upgrade · image · load)
  │                       · files (list · view · edit)
  │                       · credentials (status · copy · acknowledge · forget)
  │                       · support-bundle · uninstall
  └── gui                 gui · connect · headless
  ```

  The colours of the menus and `--accessible` are in [Using the command line](../reference/command-line.md#menu-colours-and---accessible).
- **The GUI dashboard** — `chemOrc gui` starts a local web server and opens a browser
  to a Svelte-based dashboard covering the same operations as the CLI (instance
  lifecycle, backups, users, consoles, services, proxy/log viewer). It is not a
  standing service: it only runs while the `gui`/`gui headless` process is alive, and
  shuts itself down automatically after 5 minutes of inactivity (a `gui headless` server never does).

  **Starting `chemOrc` with no command** opens this dashboard on a machine with a display
  (macOS, Windows, or Linux with `DISPLAY` or `WAYLAND_DISPLAY` set; WSL does not count), and
  the text menu everywhere else. The first start stores that choice in `chem_orc.yml`
  (`cli_state.text_menu`) and later starts follow it (a start without a display, e.g. over ssh,
  still gets the text menu). `chemOrc --cli` starts the text menu and
  stores it for next time; `chemOrc gui` switches the stored choice back to the dashboard. In
  quiet mode, in a dry run and without a terminal the start is unchanged.

## Compose files of an instance

Each instance folder (`instances/<name>-<id>/`) holds its Docker Compose project in
files that Compose merges in this order:

1. `compose.yml`: the compose file of the ELN release, with the instance's port.
   `instance upgrade` replaces it.
2. `compose.orc.yml`: everything chemOrc writes (labels, environment, secrets, volume
   names, services switched off, minimal privileges, and the routing of chemOrc's own
   proxy). chemOrc writes no other compose file.
   chemOrc rewrites it at every start, upgrade and service change, and when its
   proxy starts or stops routing the instance. It holds the instance's secret keys: it
   is readable by you only.
3. `compose.override.yml`: **yours**. chemOrc creates it once, with only an explanation,
   and never writes into it again; as the last file it has the final say. It is readable
   by you only, so it can hold secrets.

What merges how: `labels` and `environment` merge by key, and your values win (setting
`PUBLIC_URL` or `OTP_SECRET_KEY` there overrides chemOrc's). Lists such as `ports`,
`volumes`, `networks`, `cap_add`, `cap_drop` or `security_opt` are appended to; tag one with
`!override` to replace it (`ports: !override [...]`), `!reset []` to empty it, and use
`!reset null` to remove a key. Don't tag the
top-level `networks`, or eln's, this way: it would drop the network `chemorc-proxy` that
chemOrc adds for its proxy, so chemOrc refuses to configure the proxy or to route such
an instance. The folder's `.env`
names the three files (`COMPOSE_FILE`), so `docker compose ps` typed in the folder sees
the same project as chemOrc; other lines you add to `.env` stay. chemOrc itself names
the files on every command and doesn't read `COMPOSE_FILE`: if you change it, chemOrc
sets it back the next time it writes the instance's files, with a warning.

When an instance gets a plain `http://` address on another host than `localhost`, chemOrc
says "Always use HTTPS: set up a proxy (`system plugins proxy`)".

**Clashes between instances.** Before `on` (and `restart`) starts an instance, chemOrc reads
the compose files of every instance in the work folder and names what this one claims that
another claims too: the same Traefik `Host(...)` rule, host port, `container_name`, or the
`name:` of a volume or of a network that is not `external`. Each clash is one warning with
the file, the line and a fix, and the instance starts anyway. One clash stops it: **a named
volume shared with another instance** (two databases would write the same data). Remove the
`name:` from the volume in `compose.override.yml` (Compose then names it after the
instance), or remove the other instance if this one replaces it.
