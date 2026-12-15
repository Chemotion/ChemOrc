# Chemotion ELN CLI & Dashboard User Guide

This guide walks through installing, running, and managing Chemotion ELN instances with
`chemOrc` — both the command-line interface and the web dashboard it can serve. For the
exhaustive per-command flag reference (every flag on every command, generated directly
from the tool itself), see [`docs/cli/`](cli/README.md). For internal design/architecture,
see [`developer-guide.md`](developer-guide.md). For what chemOrc encrypts and with which
algorithms, see [Security](security.md).

---

## 1. Core concepts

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
  │   │                   · archives (show · set · test · local)
  │   ├── users           list · describe · create · update · unlock · reset-2fa · delete
  │   ├── upgrade
  │   ├── maintain        console (shell · rails · psql) · files (in · out) · reset · remove
  │   └── new             fresh · from-backup · duplicate (local · remote)
  ├── system              what acts on the whole installation
  │   ├── instances
  │   ├── check           info · addresses · log
  │   ├── plugins         proxy · dozzle · goaccess · glances (status · configure · start · stop)
  │   │                   · sign-in oidc (show · set · test · disable)
  │   │                   · sign-in shibboleth (status · apache · idp · register · sign-in · app-id · check)
  │   ├── history         list · show · diff · enable · disable · restore · prune
  │   ├── telemetry       status · preview · enable · disable · register
  │   ├── completion      enable · disable
  │   └── maintain        cleanup · update · parcel (request · export · import · upgrade · image · load)
  │                       · files (list · view · edit) · support-bundle · uninstall
  └── gui                 gui · connect · headless
  ```

  (The colours of the menus and `--accessible` are described below.)
- **The GUI dashboard** — `chemOrc gui` starts a local web server and opens a browser
  to a Svelte-based dashboard covering the same operations as the CLI (instance
  lifecycle, backups, users, consoles, services, proxy/log viewer). It is not a
  standing service: it only runs while the `gui`/`gui headless` process is alive, and
  shuts itself down automatically after 5 minutes of inactivity (a `gui headless` server never does).

### Compose files of an instance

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

### Menu colours and `--accessible`

In the interactive menus every item is shown in a colour that says what it does, so you
can tell a harmless look from a change before you pick it: **blue** items only look and
change nothing (status, logs, lists), **green** ones upgrade or update, **yellow** ones
change something, and **red** ones need your attention because they delete data or are
hard to undo (prune, restore, reset, remove, uninstall). `instance upgrade` is red too for an
instance below ELN 4, which has to be upgraded before chemOrc manages it. The command
lists of `--help` use the same colours on a terminal with colour. Quiet mode (`-q`)
prints nothing, so it has neither.

`--accessible` is for people who can't rely on colour or who use a screen reader. It puts a
marker before each item (`--` looks only, `++` upgrade or update, `??` changes, `!!`
attention), switches to a palette that stays apart for the common kinds of colour
blindness (blue `#0072B2`, bluish green `#009E73`, orange `#E69F00`, vermillion `#D55E00`),
and runs every prompt, choice and the progress spinner in plain mode, without redrawing the
screen. Passing it once stores it in `chem_orc.yml` (`cli_state.accessible`); it stays on
until you pass `--accessible=false`. On a terminal without colour (`NO_COLOR` set, `TERM=dumb`,
or no colour on stdout) chemOrc turns accessible mode on by itself, for that run only, and
does not store it.

### Completing commands with Tab

```bash
./chemOrc system completion enable
```

Open a new terminal afterwards. Then type `./chemOrc`, a space, `inst` and the Tab key: the word
becomes `instance`, and a second Tab lists what can follow: commands, flags (type `-` first), the names of your
instances and their services, and the choices of a flag.

It is switched on for your login shell; name another one if you use it: `enable bash`, `zsh`,
`fish` or `powershell`. It belongs to your user, so once is enough for all folders with a
chemOrc. The program must be called `chemOrc`.

`./chemOrc system completion disable` takes it away again: the script in your configuration folder
(`~/.config`) and the marked lines in your shell's start-up file. The rest of that file stays as it
is.

---

## 2. Installation

### Prerequisites

- Docker Engine (Linux) or Docker Desktop (Windows/macOS), including the `docker
  compose` plugin (not the legacy standalone `docker-compose`). The effective
  requirement is Docker Compose 2.24 or newer (bundled with Docker Desktop releases from early 2024 on, or
  a standalone plugin); chemOrc checks it at startup, together with a Docker Engine of at least
  28.3.3. An instance behind a proxy is reachable on its own
  port from the server itself only, and older Engines don't keep it that way: 28.0.0 stopped
  other computers on the same network from reaching such ports, and 28.3.3 fixed a firewalld
  reload opening them to everyone (CVE-2025-54388).
- A dedicated folder to hold your instance(s) — ideally on the drive with the most
  free space, since Chemotion's data (documents, images, database) lives in Docker
  volumes backed by this filesystem.

### Getting the executable

Download the prebuilt binary for your platform from the
[GitHub Releases page](https://github.com/Chemotion/ChemOrc/releases) — `chemOrc` needs
no separate installation step and has no runtime dependency beyond Docker itself.

| OS                                  | Make it executable        | Run it              |
| ----------------------------------- | -------------------------- | -------------------- |
| Linux (incl. WSL)                   | `chmod u+x chemOrc`         | `./chemOrc`           |
| Windows (PowerShell 7 recommended)  | (nothing to do)            | `.\chemOrc.exe`       |
| macOS (Intel)                       | `chmod u+x chemOrc.amd.osx` | `./chemOrc.amd.osx`   |
| macOS (Apple Silicon)               | `chmod u+x chemOrc.arm.osx` | `./chemOrc.arm.osx`   |

> On macOS, if a security pop-up blocks the first run, allow the executable under
> **System Preferences → Security & Privacy**.

Everything chemOrc does happens inside the folder where you run it from (instances,
backups, logs, configuration file) — run it from the same folder every time, and make
sure the account running it has full read/write permission there.

> chemOrc ships as a single, statically linked, standalone binary — the download above
> is all you need. There is no separate installer, and no need to build from source
> unless you're developing chemOrc itself (see `developer-guide.md` for that).

### Coming from chemCLI 0.2

chemOrc takes over a chemCLI 0.2 folder (any 0.2.x release; tested from 0.2.33) in place:
the instance folders stay where they are, and so do their data volumes. chemCLI 0.1
folders are refused: convert them with chemCLI 0.2.33 first. chemOrc 3.0 is the
release right after 0.2; there is no version 1 or 2, so that nobody confuses 0.2 with a 2.0.

1. Put the `chemOrc` executable into the folder that holds `chem_cli.yml`, and run it
   there **interactively** (`./chemOrc`). (Started in an empty folder, chemOrc reminds
   you of this.) A quiet (`-q`) run refuses, changes nothing and says why in
   `chem_orc.log`; update scheduled jobs after the takeover.
2. **The preview** changes nothing. It lists each instance with its ELN version and
   whether it runs, the free space, folders that belong to another user (root, made by
   Docker for chemCLI) and chemCLI's leftovers (`chem_cli.log`, `backup.sh`,
   `old.*.docker-compose.yml`, copies of `docker-compose.cli.yml`; archived, left in
   place). For each instance it shows where its compose files go (below), what you added
   by hand that will set over chemOrc's own values (an environment variable such as
   `PUBLIC_URL`, a label, a pinned image), and anything it cannot carry over.
3. **Instances below ELN 4** stay down after the takeover until you upgrade them with
   `instance upgrade`. To avoid that downtime, quit and upgrade them to ELN 4.0.2 with
   chemCLI 0.2.33 first.
4. **Every instance must be stopped.** If one runs, chemOrc offers to stop them all with
   chemCLI's own compose files (`docker compose down`, up to 2 minutes each: the
   containers go, so a restart policy can't bring them back, and the data in the volumes
   stays). If you decline, nothing changes.
5. **The archive** `migration-from-chemCLI-<YYYYMMDD-HHMMSS>.tar.gz` (readable by you only) holds
   `chem_cli.yml`, each instance's `docker-compose.yml`, `docker-compose.cli.yml` and
   `.env`, its `shared/pullin` `.env` and configuration files, and chemCLI's leftovers.
   It holds no volumes, no backups and no database snapshot.
6. **The conversion** runs as one step: if anything fails, every file is put back as it
   was and the archive goes again. Each instance's two files become three (see
   [Compose files of an instance](#compose-files-of-an-instance)):
   - `compose.yml`: the published compose file of its ELN release (fetched; for ELN 4.0.2
     and 3.1.5 chemOrc has a copy if the download fails; for any other release a failed
     download stops the takeover), with the instance's port;
   - `compose.orc.yml`: what chemCLI generated, now chemOrc's: secrets, `PUBLIC_URL`,
     volume names, and chemOrc's label instead of chemCLI's (volumes keep theirs);
   - `compose.override.yml`: what you changed by hand in either chemCLI file, such as
     Traefik labels, extra networks or variables, a changed restart policy. A top-level
     `networks: !override` becomes plain keys when that changes nothing; otherwise the
     preview warns about it. Files that the instance's `.env` adds to `COMPOSE_FILE`
     after chemCLI's two are not carried: chemCLI's own commands never used them, only a
     hand-typed `docker compose` did. The preview and the report name them; they stay where
     they are and are in the archive. If you want their settings, copy them into the
     instance's `compose.override.yml`, then restart it (`./chemOrc off -i <name>`, then
     `./chemOrc on -i <name>`). A `COMPOSE_FILE` that doesn't start with chemCLI's two
     files, or a `.env` that is a symbolic link, stops the takeover until you change it.
   `chem_orc.yml` replaces `chem_cli.yml` (kept as `old.<YYYYMMDD-HHMMSS>.chem_cli.yml`).
7. **The report** names the archive, says how to go back, warns about each instance on a
   plain `http://` address that isn't the local machine, names the instances that need
   `instance upgrade`, and offers to start again the ELN 4 instances that ran before.

**Going back to chemCLI 0.2.** Stop the instances (`./chemOrc off -i <name>`), delete
`chem_orc.yml` and, in each instance folder, `compose.yml`, `compose.orc.yml`,
`compose.override.yml` and `.env`, then unpack the archive in the
folder (`tar -xzf migration-from-chemCLI-<YYYYMMDD-HHMMSS>.tar.gz`) and use chemCLI 0.2.33: some older 0.2
releases no longer start (0.2.9, for one, crashes in its own update check).
An instance that chemOrc has meanwhile upgraded keeps its newer database: go back only
with the ELN version chemCLI knew.

The commands of 0.2 moved. What acts on the chosen instance (backups, logs, users,
upgrade, config, consoles) and making new instances is now under `instance`, for example
`instance backup snapshot` or `instance new fresh`; what acts on the whole installation
(the instance list, proxy, Dozzle, update, cleanup, workspace files) is under `system`, for
example `system instances`. The
hidden `hotfix` command is now `instance settings patch` (section 6). The `chemCLI` executable and
`chem_cli.log` can be deleted afterwards.

---

## 3. First start: a few choices, then your first instance

Run the executable with no arguments and follow the prompts:

```bash
./chemOrc
```

### Before your first instance: the onboarding

While there is no instance yet, chemOrc offers a few things that make it easier to use. Each one
has a short explanation, says what it costs and how to undo it, and can be skipped; all together
they take about two minutes. The dashboard (`./chemOrc gui`) has the same steps, in the same
order, on its **Getting started** page. That page opens by itself while there is no instance, and
is gone once the first one exists. You need none of the steps for your first instance: the page's
**Create your first instance** button works from the start.

The steps marked **Plugin 📌** are add-ons. Each runs in containers of its own, next to the ELN, and
can be stopped or set up later from the *Plugins* page or with `./chemOrc system plugins`.

1. **A history of chemOrc's settings files** (suggested: yes). chemOrc keeps a record of
   each change to its own files, so you can see it later and undo it. It uses a few MB in
   the chemOrc folder and needs git 2.32 or newer in your PATH; without it, this step is
   not offered at all (and not counted). It is not a backup of your data. Turn it off any time
   with `./chemOrc system history disable` (dashboard: *Advanced → History of chemOrc's
   Files*). See [History of chemOrc's files](#history-of-chemorcs-files-system-history).
2. **System Dashboard** (plugin, suggested: yes): how busy this computer is, how much room is
   left on its disks, and which programs and containers run, on one web page. Glances (about 185 MB on disk) is downloaded
   once; one small container runs all the time; it uses one port on this computer (24369, or the
   next free one) that other computers can't reach.
3. **Reverse proxy** (plugin, suggested: later): the web address people use, with HTTPS. It gives
   the ELN a proper web address and encrypts everything. You need one as soon as other
   people use the ELN, but it needs a host name and a choice of certificates, so you may set
   it up later. The choices: **nginx** (simple and light, a good choice for one ELN) and
   **Traefik** (for several instances), which can both get their certificates from Let's Encrypt
   and renew them by themselves, and **Apache** (the one for Shibboleth, when people sign in with
   their university account, which you set up afterwards). Picking one asks the questions of `system plugins proxy configure`; in the
   dashboard it opens the *Reverse Proxy Settings* form on the *Plugins* page with that type
   chosen: save it there, then go back to *Getting started*. See
   [section 7](#7-advanced-proxy-log-viewer-cleanup-self-update-uninstall-air-gap-parcels).
4. **Dozzle** (plugin, suggested: yes): see what every part of the ELN is doing, in your browser.
   Dozzle shows the live messages (logs) of every part of the ELN, and of chemOrc, on one
   web page. It is downloaded once (about 100 MB on disk); two small containers run all
   the time; it uses one port on this computer (24367, or the next free one) that other
   computers can't reach. See [Dozzle](#dozzle).
5. **Network Dashboard** (plugin, suggested: yes): who visits your instances, when, and which pages
   they open. It reads the reverse proxy's log, so this step waits until a proxy is set up: the
   dashboard shows it greyed out, and the CLI only says how to set it up later. GoAccess
   (about 35 MB on disk) is downloaded once; one small container runs all the time, on
   one port of this computer (24368, or the next free one).
6. **Help the Chemotion team**: whether chemOrc may send its monthly telemetry report, and an
   e-mail address for the mailing list, if you would like news. Both are optional and off unless
   you agree, and nothing is reported before you have an instance. The step is left out where
   nothing can be sent (air-gapped). See [Telemetry](#telemetry-system-telemetry).

When one of the tools runs, the step has a button that opens it, and the dashboard's sidebar
lists it under *Tools*.

Each answer is stored in `chem_orc.yml` (`cli_state.onboarding`), so the CLI and the
dashboard never ask the same thing twice. A step you said yes to that failed (a
download, say) is offered again. Something you set up already counts as done. The CLI offers the
onboarding on an interactive run of `./chemOrc` without a command; never
once any instance exists (also after taking over a chemCLI 0.2 folder), in quiet
mode (`-q`), without a terminal, or in a dry run.

On an air-gapped installation, the plugins are offered only when their images
are on the computer already (parcels don't carry them; the
[air-gap guide](airgapped.md) shows how to load them by hand). Without git, the history is not offered
(install git, then turn it on).

### Creating your first instance

After the onboarding the menu offers **install** — equivalent to running
directly:

```bash
./chemOrc instance new fresh --name prod --address http://localhost --use embedded
```

- `--use` selects the Chemotion ELN Docker Compose file: `embedded` (the default: the
  file built into the chemOrc binary, ELN 4.0.2 for this release; it needs no network),
  or a path or URL of a compose file of your own. See
  [Which ELN versions chemOrc installs](#which-eln-versions-chemorc-installs).
- The first instance gets port 4000 by default; each subsequent instance is assigned
  the next free port automatically unless you specify one in `--address`.
- Instance names must be lowercase and cannot contain periods (`.`).
- A few names are reserved, because chemOrc, its plug-ins or Chemotion's services use them
  for themselves: chemOrc's own words and folders (such as `proxy`, `dozzle`, `backup`,
  `all`, `system`, and any name starting with `retired-`), parts of a site's infrastructure
  (such as `traefik`, `nginx`, `pgadmin`), and the names of services that may come (such
  as `shuttle`, `nmrium`, `ketcher`, `api`, `notebook`). chemOrc refuses them for a new
  instance, whatever their case, and says why. An instance that already has such a name
  (it may come with a chemCLI 0.2 folder) keeps it and keeps working; chemOrc warns about
  it, and you can give it another name by restoring it under a new one
  (`instance backup restore --new-name <new name>`).
- The first instance created also becomes the initially `selected` one.

**Always use HTTPS.** `http://localhost` is only for trying Chemotion out on your own
computer. As soon as anyone else is to use the ELN, give the instance its own web address
(e.g. `https://eln.example.org`) and put it behind a proxy with HTTPS
(`system plugins proxy`, see [section 7](#7-advanced-proxy-log-viewer-cleanup-self-update-uninstall-air-gap-parcels)).
Without HTTPS, passwords and research data travel the network readable by anyone on the
way.

The very first successful run also creates the configuration file, `chem_orc.yml`, in
the working directory. It records every instance you create and which one is
currently selected.

> **Do not delete or hand-edit `chem_orc.yml`.** It's the only record chemOrc keeps of
> what instances exist; removing it makes chemOrc behave as if nothing was ever
> installed (your Docker volumes and instance folders are untouched, but chemOrc loses
> track of them).

---

## 4. Everyday instance management

### Start, stop, restart

```bash
./chemOrc on         # start the selected instance
./chemOrc off         # stop it
./chemOrc restart     # stop then start
```

`on` on an instance that is already running makes sure all of its services are up. For
example, after an interrupted start it starts the ones that were left behind. It restarts a
running service only if its configuration changed since it was started.

Stopping can take up to two minutes. chemOrc gives the database that long to shut down
cleanly. Docker's usual 10 seconds is too short for a large database, and a database
that is killed mid-shutdown skips its maintenance on the next start. The same limit
applies whenever chemOrc stops an instance and keeps its data: before an upgrade, a
reset, a restore, or a service restart after a patch.

### After a reboot: no service needed

You don't need to set up chemOrc as a system service (for example a systemd unit) to get
your ELN back after a reboot. It comes back by itself, as long as **Docker starts at boot**:

- chemOrc is a tool, not a background program. It runs when you call it, does its job and
  exits. The ELN runs in Docker containers, and Docker keeps them going.
- Every service of an instance is created with Docker's restart rule `unless-stopped`. When
  the host boots and Docker starts, Docker starts every instance that was running before, by
  itself. The reverse proxy and the log viewer (Dozzle) use `always`.
- An instance you stopped with `./chemOrc off` stays stopped after a reboot. That is on
  purpose: a reboot never starts something you switched off.

Check that Docker starts at boot with `./chemOrc system check info` ("Docker starts at boot"). If it
doesn't:

- Linux: `sudo systemctl enable docker`
- Docker Desktop: enable "Start Docker Desktop when you sign in".

Things that must happen at a set time are scheduled jobs, not a running chemOrc: scheduled
backups (`instance backup schedule`), the daily check of the installation's identity, and
telemetry if you switched it on. The host's scheduler starts chemOrc, chemOrc does the job and
exits, and the result is in `chem_orc.log`. A job that fails is shown the next time you run
chemOrc or open the dashboard. On Linux and macOS the scheduler is cron (`crontab -l` lists
the jobs); on Windows it is the Task Scheduler (see *Scheduled jobs on Windows* below).
Uninstalling chemOrc removes them.

Why no daemon: a program that runs all the time would add nothing Docker and cron don't
already do, and it would be one more thing that can hang, needs updates and holds rights on
the host. Don't run the dashboard (`chemOrc gui`) as a service either: start it when you need
it, and it stops when it is idle.

### Multiple instances

```bash
./chemOrc system instances                       # list all instances
./chemOrc switch staging             # change which instance is "selected"
./chemOrc instance new fresh --name staging --address http://localhost --use embedded
./chemOrc instance maintain remove --name staging      # stop, delete containers/volumes/folder, forget it
./chemOrc instance new duplicate local --name staging-copy   # snapshot + restore the selected instance into a new one, on this host; then asks "Start the new instance now?" (--start: without asking, also in quiet mode)
./chemOrc instance new duplicate remote myserver.example.org --remote-address https://staging.example.org
                                                    # snapshot the selected instance, ship it over SSH, and restore it into
                                                    # a new instance on another host running chemOrc (SSH access required);
                                                    # the copy uses the source's compose file (same ELN version). Add
                                                    # --remote-dir ~/chemorc --remote-cli ./chemOrc if chemOrc on that host
                                                    # isn't in the SSH user's home or PATH; --ssh-user/--ssh-port as needed
./chemOrc instance new from-backup --db <set>.sql.gz --name recovered
                                                    # restore a snapshot set into a brand-new instance; the set's data, folder,
                                                    # settings and keys are found next to the dump (or name them: --data,
                                                    # --folder, --settings, --secrets). To restore an existing instance, see
                                                    # "Restoring an instance" in section 5
./chemOrc instance new from-backup --scan /mnt/old-site
                                                    # rebuild the instances whose backups were copied from another machine,
                                                    # each under its own name and address (section 5, "Moving to a new machine")
./chemOrc instance maintain files in ./license.yml shared/pullin/config/license.yml   # copy a file from the host into an instance
./chemOrc instance maintain files out shared/pullin/config/license.yml ./license.yml  # copy a file out of an instance to the host
```

You can act on a non-selected instance for one command without switching, using
`-i/--selected-instance`:

```bash
./chemOrc instance check status -i staging
```

### Status, logs, consoles

```bash
./chemOrc instance check status                 # the status, then whether the instance answers a ping, then container resource usage
./chemOrc instance check logs                  # tail service logs (--follow, --service, --since, ...)
./chemOrc instance maintain console shell        # interactive shell in the eln container (also: bash, sh)
./chemOrc instance maintain console rails        # Rails console (also: railsc, ruby)
./chemOrc instance maintain console psql         # PostgreSQL console (also: postgres)
./chemOrc instance check log-dump               # all logs of the instance in one timestamped archive
```

`instance check status` also looks for trouble that "Up" does not show, and so does *Health* at the
top of the dashboard's Instance page:

- **Services**: one that is stopped, stops again and again, was restarted by Docker within the last
  hour, fails its health check, or ran out of memory, and what doesn't work without it.
- **Background jobs**: the ELN leaves imports, exports, mails and data collection to its worker. You see
  how many jobs run, wait and fail, a job that waits longer than 15 minutes, and one whose worker
  stopped. A failed job is tried again, with growing pauses, up to 25 times; then the ELN deletes it.
  The last error is shown without names and addresses. The full text is in the worker's log
  (`instance check logs --service worker`).
- **Disk space**: less than 10 GiB left for the database or the instances' folder.

### Users

```bash
./chemOrc instance users create --email max.mustermann@example.org --firstname Max --lastname Mustermann --abbreviation MM
./chemOrc instance users list|describe|update|unlock|reset-2fa|delete   # one subcommand per action, with the relevant flags
./chemOrc instance users describe --user MM                   # an email address or an abbreviation
```

`describe`, `update`, `unlock`, `reset-2fa` and `delete` name the user with `--user`: an email address or an
abbreviation (`--email` works as before; give only one of the two). An address must match as
written, apart from upper and lower case; an abbreviation is tried as written first, then
regardless of case. If no user matches, the command says so and does nothing; if several match
(`jd` and `JD` can be two people), it lists them and does nothing, so give the email address.
Groups are not users here. `update --abbreviation` is the *new* abbreviation; the user is
still named with `--user`. `delete` asks first, naming the user it found by name, address and
abbreviation; in quiet mode (`-q`) it asks nothing.
`describe` also shows whether the user has two-factor sign-in on (`twofactor: on` or `off`).

**A user who lost the phone (two-factor sign-in).** The ELN gives an administrator no way to
help a user who can no longer make the codes for two-factor sign-in. `instance users reset-2fa
--user MM` switches it off for that user and removes the saved secret and the backup codes, so
that the lost phone is of no use even if the user turns two-factor sign-in on again later. The
user then signs in with the password only, and can turn it on again in the profile, with a new
phone. The command asks first, naming the user (the answer is no unless you type yes); in quiet
mode (`-q`) it asks nothing. If the user does not use two-factor sign-in, it says so and
changes nothing.

First make sure the request really comes from that person: call them, or see them. The
password does not change, and neither do API tokens or open sessions. If the phone was stolen
rather than lost, change the password as well (`instance users update --user MM --password`).
The dashboard has the same under **Users**, **Management**: the **Reset 2FA** button next to
**Unlock**, with a question first.

`users list` prints a table with each user's email, abbreviation, the days since the last
sign-in (`never` if the user never signed in) and the used and allocated disk space (`not set`
when neither is tracked; `no limit` when only a used size is known; `n/a` on an ELN without
those columns). The most recent sign-in comes first. `--inactive <days>` shows only the users
who did not sign in for at least that many days, never-signed-in users included, for example
`./chemOrc instance users list --inactive 180`. The dashboard's users page shows the same table
with an "inactive for" box. The used space is the figure the ELN itself keeps; it is refreshed by
the ELN's own periodic job, so it can lag behind. In quiet mode (`-q`) nothing is printed.

Without `--password` you're asked for one. In scripts (`-q`) a password is required:
pass `--password='...'` (the `=` form), or a bare `--password` to have chemOrc generate one
and print it once.

### Modular services

Some services (e.g. `ketchersvc`, `spectra`) can be toggled off to save resources; the
core services (`eln`, `worker`, `db`) cannot be disabled. Turning a service off stops and
removes its container at once; turning it on again takes effect at the next restart.

Turning a service off tells you what stops working without it (`services list`, the dashboard
and the API show the same line), for example "spectra is off: spectra viewing, NMR prediction
and raw MS files (msconvert goes with it) stop working". `pdftext` is the one service the ELN
can do without: while it is off chemOrc sets `:url:` in `config/sds_text_service.yml` to an empty
value, so the ELN reads safety data sheets with Ghostscript in its own container; turning it on
gives the image's value back. The ELN reads that file when it starts, so chemOrc offers to
restart the instance (the dashboard and the API say a restart is due).

```bash
./chemOrc instance settings services list                  # list services and their enabled/disabled state
./chemOrc instance settings services disable ketchersvc    # stops it now
./chemOrc instance settings services enable ketchersvc      # restart the instance afterwards to apply
```

If an image of your ELN release turns out to be broken, a chemOrc update can replace it with
a working one: the next time you run chemOrc it tells you once which service changed and
offers to restart the instance (quiet mode just applies it at the next start). The dashboard
shows the same notice once when it starts.

#### Service versions and rollback

Each ELN release comes with one image per service. chemOrc ships a **service matrix** that
says, per ELN release, which other images a service may run as well (a newer spectra that works
with ELN 4.0.2, say, or the one before). You can move one service to such an image without a
full ELN upgrade, and back:

```bash
./chemOrc instance settings services list                        # image, product version, allowed images (newer/older), pin, state
./chemOrc instance settings services version spectra 1.7.0       # by product or tag version, or by image
./chemOrc instance settings services version spectra complat/chemotion:spectra-4.0.2
./chemOrc instance settings services rollback spectra            # back to the image it ran before
```

- **What a change does**: chemOrc keeps the image the service ran as `previous_image` in
  `chem_orc.yml`, writes the new one into `compose.orc.yml`, pulls only that image, recreates
  only that service (if the instance runs) and waits until it is healthy (or, without a
  healthcheck, keeps running) for up to 3 minutes. If it doesn't get there, chemOrc **goes back
  to the previous image on its own**, restarts the service on it and tells you so; nothing else
  of the instance is touched. A stopped instance gets the change at its next start.
- **`eln` and `worker` never go back on their own**: a new ELN image may change the database
  when it starts. chemOrc waits while it does (see [A long first start](#a-long-first-start)).
  If they don't get healthy after that, it says so and leaves them on the new image. The way
  back is the snapshot (next point).
- **Snapshot**: before `eln` and `worker` get another image, chemOrc takes a full snapshot, and
  changes nothing if that fails. `instance backup restore <stamp>` brings back the image and the
  database as they were. The other services hold no data, so they get no snapshot.
- **What moves together**: `eln` and `worker` share one image and always change together.
  `db` and `dbupgrade` hold the data format and change only with a full ELN upgrade
  (`instance upgrade`). The other services (spectra, msconvert, converter, ketchersvc,
  indigo_service, pdftext) change on their own.
- **Outside the matrix**: an image the matrix doesn't list is refused. Interactively, chemOrc
  asks whether to pin it anyway as *unsupported*; in quiet mode pass `--unsupported`. Such a pin
  is logged and warned about at every start, and a full ELN upgrade drops it. `eln`/`worker` and
  `db`/`dbupgrade` never take an unsupported pin.
- **Minimal privileges**: the privilege sets were determined for the release's own images. A
  pinned image keeps the set of the image it replaces, and chemOrc warns "privileges not
  determined for this image; re-run privilege determination". If the service misbehaves,
  switch to standard privileges or give it a `cap_add` of its own in `compose.override.yml`.
- **Air-gapped**: chemOrc does not pull; the image must already be on the host, or the change
  is refused before anything changes. Bring it with a parcel of that one image:
  `system maintain parcel image <image> --out spectra.parcel` on a connected machine running
  the same chemOrc version, then `system maintain parcel load spectra.parcel` on the air-gapped
  one (see [Air-gapped installations](airgapped.md)).
- **The dashboard**: the *Services* button under Operations shows the same list (with each
  container's state and health), turns services on and off, changes a version and rolls back.

To change the address an instance is reached at, run `./chemOrc instance settings address https://eln.example.org`: it saves the address in `chem_orc.yml` and in the instance's `PUBLIC_URL`, and asks whether to restart a running instance (`--restart` does so without asking). The dashboard has the same under **Address** on the instance's page (an address field and **Change**); it offers the restart too.

### Minimal privileges (`instance settings privileges`)

By default every service runs with the Linux privileges its image comes with
(**standard**). **minimal** takes away what the services don't need: each service drops
every Linux capability, may not gain new ones (`no-new-privileges`), and gets back only
the few it was found to need with the images chemOrc installs (the database, for example,
needs to switch to its `postgres` user, and the ELN needs to read your files in
`shared/pullin/` and to empty the folders of local data collectors). Nothing else changes: the
ELN works as before.
Switch it on when you want less exposure, for example after a vulnerability in one of the
images is disclosed and you can't upgrade yet.

```bash
./chemOrc instance settings privileges minimal              # asks whether to restart a running instance
./chemOrc instance settings privileges standard             # back to the images' own settings
./chemOrc -q instance settings privileges minimal --restart # scripted, restarting it
```

The dashboard has the same switch on the instance's page. `instance check status` says which
one is in force. Containers take the change when they are created again, so restart a running
instance (chemOrc asks; `--restart` does it without asking).

minimal is recorded in `chem_orc.yml`; chemOrc writes each service's `cap_drop: [ALL]`,
`cap_add` and `security_opt: ["no-new-privileges:true"]` into the instance's
`compose.orc.yml`, for the services that are on (switching a service off or on takes its
keys with it). standard takes them out again.

Your `compose.override.yml` has the final say. Docker Compose does not replace these three
lists with yours: it **adds** your entries to chemOrc's (without repeating one). So:

```yaml
services:
  converter:
    cap_add: [CHOWN]             # one more capability: added to chemOrc's
  indigo_service:
    cap_drop: !reset []          # keep the image's capabilities (empties chemOrc's [ALL])
  ketchersvc:
    security_opt: !override []   # lift no-new-privileges (replaces chemOrc's list)
  db:
    cap_add: !override [DAC_OVERRIDE, SETGID, SETUID, CHOWN]   # exactly these
```

A plain list only adds; to take something away, tag the key `!override` (your list replaces
chemOrc's) or `!reset []` (empties it). `instance check status` (and the dashboard) names your
own keys of those services and warns what they take away.

If you take a capability away that a service needs, `instance check status` warns: some
services fail without a sign (the database upgrade step, for example, then finishes
without doing its work).

### Per-link networks (`instance settings networks`)

By default all services of an instance share one network, as the ELN release's
`compose.yml` sets them up (**shared**): any service can reach any other, and every one can
reach the internet. **per-link** is opt-in: each pair of services that talk to each other
gets a network of its own, so a service reaches only the services it needs:

| network | members | internet |
| --- | --- | --- |
| `egress-eln-worker` | eln, worker | yes (look-ups, mail, data collectors; eln's port) |
| `link-eln-worker-db` | eln, worker, db | no |
| `link-eln-worker-ketchersvc` | eln, worker, ketchersvc | no |
| `link-eln-worker-indigo_service` | eln, worker, indigo_service | no |
| `link-eln-worker-spectra` | eln, worker, spectra | yes (spectra's NMR prediction asks NMRShiftDB) |
| `link-eln-worker-converter` | eln, worker, converter | yes (the converter fetches ontology terms) |
| `link-eln-worker-pdftext` | eln, worker, pdftext | no |
| `link-spectra-msconvert` | spectra, msconvert | no |

The database upgrade step (`dbupgrade`) gets no network at all. A service you turn off leaves
its links; eln keeps its network with chemOrc's proxy. Switch it on when you want a
compromised companion service (a converter or renderer with a disclosed vulnerability, say) to
reach as little as possible; the ELN works as before.

```bash
./chemOrc instance settings networks per-link             # asks whether to restart a running instance
./chemOrc instance settings networks shared               # back to the one network (the default)
./chemOrc -q instance settings networks per-link --restart # scripted, restarting it
```

The dashboard has the same switch on the instance's page. Containers join their new networks
when they are created again, so restart a running instance (chemOrc asks; `--restart` does it
without asking); the start then removes the networks the instance no longer uses. A rollback,
a restore into a new instance and a duplicate keep the setting of the instance they come from.

Before you switch it on:

- **Docker's address pools.** A per-link instance uses eight networks instead of one. Docker's
  default address pools hold about 30 networks on a host; with several per-link instances, give
  Docker more in its `daemon.json` (`"default-address-pools": [{"base": "10.200.0.0/16",
  "size": 24}]`, then restart Docker) or Compose fails with "all predefined address pools have
  been fully subnetted".
- **Your `compose.override.yml`.** A service's `networks:` tagged `!override` or `!reset`, a
  `network_mode:`, or a top-level `networks: !override` there would undo the links: per-link is
  refused until you take them away. A plain `networks:` list for a service adds those networks
  to its links; that works, but the service is then less isolated (chemOrc says so).

**NMRium** — an interactive NMR spectrum viewer — is built into ELN 4: the image serves it
from the instance itself, so there is nothing to enable or register. It checks that it is
opened from the instance's own address, which the ELN takes from `PUBLIC_URL`; keep that right
(chemOrc does, behind its proxy).

### ELN configuration files (`instance settings config`)

The ELN reads its settings from files in its app folder (`config/*.yml`, `.env`). An instance can
have its own copy of a file in `shared/pullin/`: the ELN copies it over the image's file at every
start, so **the copy replaces the image's file whole**. chemOrc therefore always edits the whole
file, starting from the instance's copy, or from the eln image's own file when there is none, and
changes only the key you set. Everything else stays: other sections (`shared:`, `development:`,
`test:`), comments, quotes and the types of values.

| File | Edited | Notes |
| --- | --- | --- |
| `config/spectra.yml` | key by key | on ELN 4 the ChemSpectra address is under `shared:`; chemOrc sets it there |
| `config/ketcher_service.yml`, `indigo_service.yml`, `sds_text_service.yml` | key by key | the address the ELN reaches the service at (chemOrc sets it when you switch the service on or off) |
| `.env` | key by key | the ELN's environment; values are written exactly as given. Its main settings have a form and questions: see [the next section](#accounts-e-mail-and-other-settings-of-the-eln) |
| `config/converter.yml` | key by key | the file conversion settings; a list such as `ext` is given as `[.aif, .cif]` |

Only the files of the optional services (spectra, converter, ketchersvc, indigo_service, pdftext)
and `.env` are edited this way. Every other file of the ELN's app folder (`datacollectors.yml`,
`storage.yml`, `database.yml`, ...) is refused here; edit it with the dashboard's Workspace file
explorer or `chemOrc system maintain files`. A copy of such a file an instance already has (from an
earlier edit or a chemCLI 0.2 takeover) stays mounted and is rebuilt on an upgrade.

```bash
./chemOrc instance settings config list                          # the editable files: the instance's copy or the image's file
./chemOrc instance settings config view config/spectra.yml       # the settings the ELN reads (shared: with production: over it)
./chemOrc instance settings config set config/spectra.yml --key chemspectra.url --value http://spectra:4000/
./chemOrc instance settings config set config/ketcher_service.yml --key url --value http://ketchersvc:4000/render
./chemOrc instance settings config set .env --key SMTP_ADDRESS --value smtp.example.org
./chemOrc instance settings config view config/converter.yml --sections    # shared: and production: apart
./chemOrc instance settings config set config/converter.yml --key ext --value '[.aif, .cif]' --section production
./chemOrc instance settings config delete config/spectra.yml --key nmriumwrapper   # this key back to the image's value
./chemOrc instance settings config delete config/converter.yml --key ext --section production   # only production's value back
./chemOrc instance settings config delete config/spectra.yml                       # the whole file back to the image's
```

- **Keys** are dotted (`chemspectra.url`), without the ELN's leading `:`. Write a dot that is part
  of a key as `\.`; a number picks an entry of a list (`items.1.name`). A key goes where the
  ELN reads it: the section that already has it (`production:` when both do), and for a new key
  `production:`, or `shared:` in files that keep everything there.
- **Sections.** A file has a `shared:` section (used for every environment) and a `production:`
  section (what the ELN runs as); where both have a key, production's value wins, and a list in
  production replaces the whole list in shared. To set or reset a key in one of them, add
  `--section shared` or `--section production` (not for `.env`); `view --sections` shows the two
  apart and marks a shared key that production overrides. The dashboard shows two groups when both
  sections have settings.
- **Values**: a value replacing text stays text (`'5001'` stays quoted); a number or `true`/`false`
  takes the type it reads as. A value starting with `[` or `{` is YAML: a list or a mapping. In
  `.env` a value keeps its quotes, and a new variable is written in single quotes.
- **`delete --key`** gives one key the value the image's own file has (or removes it when the
  image's file doesn't have it); the rest of the instance's copy stays.
- **`delete`** gives the instance the image's own file back: chemOrc writes it into the
  instance's app volume (with a short-lived eln container) and removes the instance's copy.
- A file that doesn't read as YAML is reported, and nothing is changed: fix it or `delete` it.
- After a change to a running instance, chemOrc offers a restart; the ELN reads the files when it
  starts. The dashboard's "Services and Configurations" block does the same: **Edit**, a **Reset**
  per key (**Clear** where the image's own file doesn't have the key: it removes the key) and **Restore** for the whole file.
- chemOrc reads the image's own file with Docker (`docker run` of the instance's eln image), so the
  image must be present (it is, for an installed instance; air-gapped too).
- `chem_orc.yml` records the keys set through chemOrc (`instances.<name>.config.<file>`, as
  `key=value`). These files hold passwords and keys: chemOrc's log names the file, section and key
  of each change, never a value.
- **An upgrade** makes each copy again from the new release's file and the keys you set through
  chemOrc. A copy you edited as a whole is kept as it is: compare it with the new release's file
  (see [Which ELN versions chemOrc installs](#which-eln-versions-chemorc-installs)).

### Accounts, e-mail and other settings of the ELN

The ELN's `.env` file holds the settings people ask about most: who may create an account, the mail
server the ELN sends its e-mails through, the title of the page, and when it does its work in the
background. chemOrc asks for them in plain words, so you don't have to know the names of the variables.

- **In the dashboard**: on the Instance page, under *Services and Configurations*, press **Edit** at
  `.env`. The settings are in groups that open and close; each says in a few words what it does.
  Change what you want and press **Save**: only what you changed is written. A password is never shown;
  leave its field empty to keep it, or press **Remove**. Whatever the form doesn't list stays in the
  list below it, *Other variables*. If the instance is running, chemOrc then offers to restart it,
  because the ELN reads the file when it starts.
- **On the command line**: `./chemOrc instance settings config set .env` asks group by group,
  shows each setting's explanation and what it has now, and writes your answers together at the end.
  A password you leave empty stays as it is. With `--key` and `--value` (or with `-q`) it sets that
  one variable, as for the other files, and warns when the ELN would not understand the value.
- **Who may create an account.** *People can create an account themselves* decides whether the
  sign-in page has a link to register. Switched off, only an administrator makes accounts
  (`instance users create`). If you leave it on, you can have each new account wait until an
  administrator activates it.
- **E-mail.** The ELN sends its e-mails (confirmations, forgotten passwords, notifications)
  through a mail server. Ask your IT department for the server's name, the port, and the user name and
  password if it needs them; use a port for STARTTLS, usually 587. **Port 465 doesn't work** with this
  ELN. People who have to confirm their e-mail address are locked out when e-mail doesn't work, so
  chemOrc warns you about that.
- **Test the mail settings** before you rely on them. The instance has to be on, because the ELN itself
  sends the e-mail. In the dashboard, the E-mail group has *Send a test e-mail*: it uses what you typed,
  also before you saved it, and saves nothing. On the command line, `./chemOrc instance settings
  config test-mail --to me@example.org` uses the saved settings (the questions of `config set .env`
  have the same test, with your unsaved answers). Either says whether the mail server accepted the
  e-mail, or why not. Then look whether it arrived, in the spam folder too.

```bash
./chemOrc instance settings config set .env                     # the questions
./chemOrc instance settings config test-mail --to me@example.org
./chemOrc -q instance settings config set .env --key SMTP_PORT --value 587
```

---

## 5. Backups, restores, and archives

chemOrc keeps two kinds of backups of an instance: **snapshots** (one set of files per
moment) and an optional incremental **archive** (restic) for longer-term retention. Both
live in the instance's own folder. A restore never overwrites an instance: a new one is
made from the backup and takes over (see "Restoring an instance" below).

```bash
./chemOrc instance backup snapshot                  # a full snapshot: database, data, the instance folder and its settings
./chemOrc instance backup snapshot --db-only        # just the database (with its keys): quick, for manual use; it can't be restored on its own
./chemOrc instance backup snapshot --all-instances  # every instance but retired ones, one after the other, with one summary
./chemOrc instance backup archive                   # incremental restic archive of what a full snapshot holds (also --all-instances)
./chemOrc instance backup list                      # snapshots and archives with KEEP/PRUNE retention tags; deletes nothing
./chemOrc instance check backups                     # read the newest snapshot set through without restoring it, and record whether it is intact
./chemOrc instance check backups 20261201-020000       # ... a given snapshot set (or a unique start of its stamp); with an archive ID: check the archive
./chemOrc instance backup snapshot --verify         # take a snapshot and read it through at once; a damaged set makes the command fail
./chemOrc instance backup prune                     # prune what is tagged PRUNE (asks first; --type snapshot|archive; --force; --all-instances)
./chemOrc instance backup restore                   # replace the instance with one made from a full snapshot (asks which, newest first)
./chemOrc instance backup restore 20261201-020000     # ... from the snapshot with that stamp (or a unique start of it)
./chemOrc instance backup restore 1a2b3c4d          # ... from a restic archive
```

**Verifying.** A backup that was never read back may be damaged without anyone knowing.
`instance check backups` reads a snapshot set to its end without restoring anything: every
file is decompressed and checked, a dump must carry pg_dump's closing line, and an encrypted
set is decrypted with its key (nothing plain is written; a missing key is reported as the
reason). For the archive it runs `restic check`, which checks the repository's structure and
index but does not read the data packs back (that would read the whole archive). With no
argument the newest snapshot set is verified. The result and its time are kept beside the
backups, and `instance backup list` and the Backups block of the dashboard's Instance page show
it (the block also has a Verify button for each set and for the archive). A damaged backup makes the command fail.
To have the scheduled snapshots checked too, set `instance backup schedule --verify` (the dashboard's
*Verify each scheduled snapshot*): the scheduled snapshot then runs with `--verify`.

**Free space is checked first.** A snapshot or an archive estimates what it needs (the database, the
data and the instance folder without its backups, plus a margin) and is refused, naming the need,
the free space and the folder checked, when that folder's disk is short. The same check guards an
upgrade that has to pull images (a rough allowance per missing image, checked where Docker keeps its
images, when that can be seen from here) and loading or importing a parcel. Where Docker's storage
can't be seen from here (Docker Desktop, a remote engine) chemOrc says so in one warning, with its
estimate in GB, and goes on: make sure that much disk space is free. The decision, either way, is in
`chem_orc.log`.

A snapshot that is interrupted (Ctrl+C, `kill`) or fails part-way is logged in `chem_orc.log` as
interrupted and its files are removed again; a set found with files missing is listed as
INCOMPLETE and is never offered for a restore.

A restore, duplication, upgrade or removal that is interrupted is not cut off halfway: it
undoes or finishes what it began, and then chemOrc ends. This can take a few minutes; a second
Ctrl+C does not make it faster and can disturb the undo. The same goes for a dashboard that is
stopped while one of them runs.

**Where backups go.** In the instance's folder, `instances/<internal-name>/`:

- `backup/` holds the snapshot sets. The ELN container sees it as `/backup`, so its own
  `chemotion backup` writes there too.
- `archive/` is the restic repository, with its password beside it in
  `archive/restic-password.txt`.

Neither folder is part of a snapshot, an archive or a duplicate. Removing an instance
(`instance maintain remove`) keeps its backups, moved aside to
`instances/<internal-name>.removed-<YYYYMMDD-HHMMSS>/`; delete that folder yourself once you no
longer need them.

**A full snapshot** is one **set** of files, all named
`<internal-name>-<ELN version>-<YYYYYYMMDD-HHMMSS>` with one time stamp (this computer's
clock):

| file | what it holds |
|---|---|
| `.sql.gz` | the database |
| `.data.tar.gz` | the user data (attachments, images) |
| `.folder.tar.gz` | the instance folder: compose files, `shared/`, `services/` (without its backups and the ELN's logs) |
| `.settings.yml` | the instance's settings from `chem_orc.yml`: address, services and versions, networks, configuration |
| `.secrets.env` | the keys the database depends on (`OTP_SECRET_KEY`, `SECRET_KEY_BASE`, the converter's key) |
| `.compose.tar.gz` | the three compose files as they were and `compose.config.yml` (`docker compose config`) |
| `.installation.yml` | a copy of this installation's key |
| `.restic-password.txt` | a copy of the archive password, when the instance has an archive |
| `.logs.tar.gz` | the last 500 lines of each container's log (secrets removed), for finding out later what went wrong; a restore doesn't use it |

Only a complete set can be restored. The files are readable only by the user who ran
chemOrc (mode 0600): a database dump holds every user's data.

> **A snapshot set contains secrets.** The ELN encrypts every user's two-factor (2FA)
> secret with `OTP_SECRET_KEY`; an instance restored with another key silently turns 2FA
> off for everyone. Restores, `instance new from-backup` and `instance new duplicate`
> therefore reuse the keys of the set (a duplicate gets its own `SECRET_KEY_BASE`, so the
> two instances don't accept each other's logins). Treat a backup folder like the
> password file it partly is: copy it only to places as private as the instance itself,
> and keep each set together.

**The compose files of a new instance made from a snapshot** (a restore, `instance new
from-backup`, `instance new duplicate`): it gets the snapshot's `compose.yml` when it
runs ELN 4 or newer, so a rollback works even when this chemOrc no longer offers that
ELN version; a compose file you name with `--use` wins. `compose.orc.yml` is written
new, with the keys of the snapshot. `compose.override.yml` is **copied whole**. Entries
in it that belong to the old instance are marked with a comment, for example
`container_name: chemotion # tied to "retired-main-20261207": same container_name`:
Traefik router and service labels, host ports, `container_name`, and the `name:` of a
volume or a non-external network. Change them before both instances run (see "Clashes
between instances" above). Two kinds can't be shared at all, so when another instance
of this folder still uses them, chemOrc takes them out of the copy and leaves a comment
saying what it took out and when to put it back: a volume's `name:` and a
`container_name`.

**Retention policy** (`instance backup list` shows it, `instance backup prune` applies
it). By default every snapshot from the last 7 days is kept; up to 30 days old, at most 2
per calendar week; beyond that, one per calendar month for 12 months. The restic archives follow the
same rules (`instance backup list` marks them KEEP or PRUNE too, and a prune forgets those
marked PRUNE). The newest restorable snapshot and the newest archive are never pruned,
whatever the numbers say. Each instance can have its own numbers:

```bash
./chemOrc instance backup schedule --keep-days 14 --keep-weekly 1 --keep-monthly 24
./chemOrc instance backup schedule --default-retention     # back to 7 / 2 / 12
```

They are kept under `backup_retention` in the instance's section of `chem_orc.yml`, and the
Backups block of the dashboard's Instance page has the same fields under **What a Prune Keeps**. They apply to
every prune of that instance, scheduled or by hand.

**Archives** (`instance backup archive`) are deduplicated, so each new archive only
stores what changed. An archive holds what a full snapshot holds, with a database dump
taken at that moment. It does not hold the app volume, which is rebuilt from the ELN
image. The archive is locked with a password made by the first archive. chemOrc keeps it
in `chem_orc.yml`, in `archive/restic-password.txt` and in every later snapshot set:
**without it the archive can't be opened** (the first archive shows the key-loss warning of "Encrypting the snapshots"), so it must travel with every copy of the
archive.

### Encrypting the snapshots

> **Encrypted backups can only be restored with their key. If the key is lost, the backups
> are lost — nobody, including the chemOrc developers, can recover them. Keep a copy of the
> key somewhere safe, apart from the backups.**

Snapshot sets are not encrypted unless you switch it on, per instance. Archives are always
encrypted by restic: their password is their key, and the same warning holds.

```bash
./chemOrc instance backup encryption on                       # asks first; quiet mode needs --i-understand-key-loss
./chemOrc instance backup encryption status                   # on or off, the key id, where the key is
./chemOrc instance backup encryption key export --output ~/main-backup-key.txt   # a copy of the key, read-only
./chemOrc instance backup encryption on --new-key             # a new key for new snapshots; older ones keep theirs
./chemOrc instance backup encryption off                      # new snapshots are plain again
```

- Every file of a new set is encrypted and ends in `.age`. A small plain `.manifest.yml`
  beside them names the key id. `instance backup list` shows the key id of each encrypted
  set, and says when its key is not here.
- The key is a file in `backup-keys/` of the chemOrc folder, not in the backup folder.
  A copy of the backups alone can't be decrypted. **Copy the key somewhere else now**
  (`key export`), and copy `backup-keys/` with the backups when you move to a new machine.
- The key files are **deliberately read-only**, so that nobody deletes them by mistake:
  removing one needs `rm -f`. `backup-keys/README.txt` says the same.
- Before a restore changes or stops anything, every encrypted file of the set is read in full
  to check it is whole; a damaged or cut-short file is refused, named, and nothing is touched.
- Switching off, or a new key, changes only new snapshots. Old ones stay restorable with
  the key they were made with.
- A restore whose key is not in `backup-keys/` asks for the key file; in quiet mode give
  it with `--key-file <file>`. A wrong key, or a damaged or cut-short file, is refused
  before anything changes.
- Without chemOrc, decrypt a file with the standalone
  [age](https://age-encryption.org) tool, version 1.3.0 or newer:
  `age -d -i <key file> <file>.age > <file>`.
- The dashboard's Backups block shows the same status, with the warning, and switches
  encryption on (after you confirm the warning), off, or to a new key. It never shows the
  key itself: export it with the CLI. A restore from the dashboard whose key is not here
  asks for the path of the key file on the machine chemOrc runs on.

### Restoring an instance

`instance backup restore` never writes into the instance it restores. In the dashboard
it is **Restore from Backup** under the instance's Operations, or **Restore** on an archive in
its Backups block. Instead:

1. It checks the snapshot (or turns the archive into a full snapshot first) and that
   there is room for a second instance (about three times the compressed size of the
   database, data and folder).
2. The old instance is turned off and kept, untouched, as `retired-<name>-<YYYYMMDD>`.
3. A new instance, with a new internal name, is made from the snapshot. It takes over
   the old one's address and port. By your choice it also takes the old one's name,
   its backups (snapshots, archive and password) and its backup schedules.
4. The new instance is started. chemOrc then lists the names that changed (internal
   name, containers, volumes) for scripts that use them; scripts that use the given
   name keep working.

**Any failure undoes everything**: the new instance is removed, the old one gets its
name, backups and schedules back, and runs again if it ran before.

Without a stamp, the newest full snapshot is restored: this is also how a failed
upgrade is rolled back (`instance upgrade` takes a snapshot first). There is no rollback
into ELN 3.

The questions, and their flags for quiet mode (which refuses unless each pair is
answered):

| question | flags |
|---|---|
| Should the new instance take the name? (Yes is strongly advised: scripts, schedules and bookmarks use it.) | `--take-name` / `--new-name <name>` |
| Move the backups to the new instance? | `--move-backups` / `--keep-backups` |
| Move the backup schedules? (The retired instance keeps none either way.) | `--move-schedules` / `--drop-schedules` |
| Remove the old instance once the new one runs? Asked only when it was running. | `--remove-retired` / `--keep-retired` |

`--type snapshot|archive` picks where to choose from when no stamp or ID is given (quiet
mode: the newest full snapshot).

### Retired instances

A retired instance is kept so you can look at it, not to run it. chemOrc keeps it off:

- `on` and `restart` refuse it unless you add `--force-retired`; the dashboard asks
  first. The reverse proxy leaves it out, so it has no address of its own.
- All-instances backups and schedules skip it.
- The dashboard shows it greyed, with a **Remove it** button.
- `system maintain cleanup` (and the dashboard's Advanced › Cleanup, step 2) suggests
  removing it, with the space that frees. Interactive only: quiet mode removes none.

Removing a retired instance keeps the backups it still has.

### Backing up every instance

`--all-instances` (on `snapshot`, `archive`, `prune` and `schedule`) runs the job for
every instance but retired ones and those never turned on, one after the other. A
failure doesn't stop the others; the summary at the end names them. The dashboard's
Backups block has the same buttons and switches under **All Instances**, including the two
prunes (they ask before they delete).

### Scheduling backups

```bash
./chemOrc instance backup schedule --snapshot daily --prune weekly
./chemOrc instance backup schedule --all-instances --snapshot daily --archive weekly
```

`--snapshot`, `--archive` and `--prune` each take `disabled`, `hourly`, `daily`,
`weekly` or `monthly`; `--verify` makes each scheduled snapshot read itself through right
after it is taken (`instance backup snapshot --verify`; `--verify=false` takes it off, and
it needs a snapshot schedule); the dashboard has the same choice, per instance and for
all instances; the `--keep-*` flags set what a prune keeps (see the retention
policy above; per instance, so not with `--all-instances`). Run bare it offers the same
choices as a menu. It installs cron
entries (Linux/macOS) for the current user, in clearly delimited chemOrc-managed
blocks that won't disturb other crontab entries, or Task Scheduler tasks (Windows, see
below). The all-instances schedule is one set
of blocks for this installation. The jobs run quietly (`-q`); their output goes to
`chem_orc.log` in this folder, which is where to look if a scheduled backup seems
missing. Scheduled backups also run while the dashboard is open: they wait for a
dashboard action that is running to finish. The first archive of an instance is the
exception: it saves the new archive password in `chem_orc.yml`, which the dashboard owns
while it runs, so make the first archive by hand or from the dashboard.

#### Scheduled jobs on Windows

Windows has no cron; chemOrc uses the Task Scheduler that comes with it (`schtasks.exe`,
nothing to install). Every job (each backup job, the daily check of the installation's
identity, telemetry) is one task in the Task Scheduler folder `\chemOrc\<installation id>`,
named `<JOB>.<owner>`; open *Task Scheduler* and look under *Task Scheduler Library* to see
them. The schedule words (`hourly`, `daily`, `weekly`, `monthly`) work as on Linux; a custom
cron expression must be of one of those shapes (a single minute and hour, optionally every N
hours, a single weekday or day of the month), otherwise chemOrc says so and changes nothing.
Changing a schedule rewrites its tasks and deletes the ones that are off now; the schedule
itself stays recorded in `chem_orc.yml`.

**The tasks run only while you are logged on**, as your own user (no administrator rights, no
stored password): a backup that is due while you are logged off, or the computer is off, does
not run until the next time it is due. Docker Desktop behaves the same way, so a machine that
is not logged in has no running containers to back up anyway. For a server that must back up
unattended, run chemOrc on Linux. Uninstalling chemOrc deletes every task of the
installation; `schtasks /Query /FO CSV /NH` lists what is left.

chemOrc also records each schedule in `chem_orc.yml` (`backup_schedule` in the
instance's section; the all-instances one under `cli_state`). Every snapshot's
`.settings.yml` therefore carries the instance's schedule, and a recovery on a new
machine offers to set it up again (see "Moving to a new machine" below).

**Are the backups fresh?** `instance check status` (and the dashboard, above the
instance) shows how old the newest full snapshot and the newest archive are. A backup is
overdue when it is older than twice its schedule's interval (a daily snapshot: after 2
days), or, without any snapshot or archive schedule, when the newest backup of either
kind is older than 7 days. Every interactive run then says so in one line, naming the
instances; quiet runs and scheduled jobs don't. This catches what the memory of failed
jobs can't: a schedule that never runs (cron off, the crontab lost with a machine) or no
schedule at all. A retired instance is never overdue.

### Archives in a bucket or on another server

By default an instance's restic archives are kept in its own folder, so they are lost with
the machine. They can be kept somewhere else instead: an S3 bucket (AWS, or your institute's
S3 storage), an SFTP server (any server you reach with SSH), a restic REST server, Azure
Blob Storage, Google Cloud Storage, Backblaze B2 or OpenStack Swift. Making, listing,
pruning and checking archives then work on that place; snapshot sets stay in the instance's
folder.

```bash
./chemOrc instance settings archives show
./chemOrc instance settings archives set      # asks for the storage, its location and logins
./chemOrc instance settings archives test     # tries the place that is set; changes nothing
./chemOrc instance settings archives local    # back to the instance's folder
```

An S3 bucket, with questions: `set` asks where the archives should be kept, then the
location (for example `s3:https://s3.example.org/eln-archives/main`), the access key, the
secret key (typed, not shown) and the region if your storage needs one.

The same with flags, for scripts. The logins come from a file only you can read (`chmod 600`),
here `s3.env`; blank lines and lines starting with `#` are ignored. No flag takes a password as
a value:

```bash
AWS_ACCESS_KEY_ID=...
AWS_SECRET_ACCESS_KEY=...
```

```bash
./chemOrc instance settings archives set -n main -q --location s3:https://s3.example.org/eln-archives/main --credentials-file s3.env
```

An SFTP server takes an SSH private key (without a passphrase) that may sign in there. Interactively
`set` asks for the user and server in the location and for the key file's path; with flags:

```bash
./chemOrc instance settings archives set -n main -q --location sftp://backup@server.example.org:22//backups/main --storage-key-file ~/.ssh/chemorc_archive
```

The first time, chemOrc accepts the host key the server shows and remembers it; if the server
later shows another one, archives fail until you have checked why and run `set` again. Before
anything is stored the place is tried, and a repository is made there if there is none. If
archives are there already, their password is asked for (`--archive-password-file`: the
first line of a file). Archives of a different instance there are refused unless you confirm
that they are this instance's from now on (`--take-over`): pruning one instance's archives
would delete the other's. Every instance needs a place of its own: add its name as a folder
to the location. A file of logins that other users can read is still used, with a warning.

**What is stored where.** The location, the logins and the key file are kept in
`archive-location.json` in the instance's archive folder
(`instances/<internal name>/archive/`), readable by its owner only. They are in no archive
and no support bundle, and the file explorers do not show their content (see below). `show` lists the names of
what is stored, never the values. Keep the archive password safe: the archives cannot be
opened without it.

**Going back.** `local` keeps the archives in the instance's folder again. Those at the
storage stay there, with their password; chemOrc no longer lists or prunes them. Archives
made in the folder before the move stay in the folder and are not copied to the storage.

**Recovery on a new machine.** Keep three things somewhere other than the machine: the
location, the logins and the archive password. Then

```bash
./chemOrc instance new from-backup --archive-location s3:https://s3.example.org/eln-archives/main --credentials-file s3.env --archive-password-file archive-password.txt
```

lists the instances whose archives are there and rebuilds the ones you choose, as `--scan`
does for a folder, with the same questions and flags. The archives stay at the storage and
the new instance goes on using them.

**After a recovery, the old machine must not go on archiving or pruning at the same
location**: two machines writing to one place prune each other's archives. Turn its
schedules off, or switch it to `local`, before the new instance runs.

### Backups off this machine

A backup on the same disk doesn't survive the disk. chemOrc doesn't copy backups
elsewhere; do it from cron, after chemOrc's own jobs have run. Two ways (replace
`/srv/chemorc` with your chemOrc folder):

```bash
# copy every instance's backups (snapshot sets and archives) to another host, at 05:00
0 5 * * * rsync -am --include='*/' --include='*/backup/***' --include='*/archive/***' --include='*.removed-*/***' --exclude='*' /srv/chemorc/instances/ backup@nas:/backups/chemorc/instances/

# or copy one instance's archive into a second restic repository (with its own password;
# needs restic on the host)
0 5 * * * restic -r sftp:backup@nas:/restic/chemorc --password-file ~/.nas-repo.pass copy --from-repo /srv/chemorc/instances/<internal-name>/archive --from-password-file /srv/chemorc/instances/<internal-name>/archive/restic-password.txt
```

What must travel with the backups, or they can't be used:

- **the archive password**: `archive/restic-password.txt` (also in every set as
  `.restic-password.txt`). With `restic copy`, keep the target repository's own
  password safe too.
- **the keys**: each set's `.secrets.env`; without it every user's 2FA is lost.
- **the installation key**: `.installation.yml` in each set (or `chem_orc.yml`).
- **the backup keys** of encrypted snapshots: `backup-keys/` in the chemOrc folder. Copy
  them **separately**, to a place of their own: a copy of the backups together with the key
  is as open as no encryption.

The rsync line above copies all of them, as they sit in the backup and archive folders.
Keep the copy as private as the instance (a target only you can read). To rebuild the
instances on a new machine, see the next section.

### Moving to a new machine / recovering a site

The backup and archive folders are enough to rebuild a whole site: every full snapshot
set carries the instance's folder, settings (address, port, services, configuration,
backup schedule), keys and compose files, and every archive carries the same.

**What to copy** from the old work folder, keeping the layout
`instances/<internal-name>/...`:

- `instances/*/backup/`: the snapshot sets (all files of a set together);
- `instances/*/archive/`: the restic repositories, **including
  `archive/restic-password.txt`**: without it an archive can't be opened (every set also
  holds a copy, `.restic-password.txt`);
- the `instances/<internal-name>.removed-<YYYYMMDD-HHMMSS>/` folders of removed instances, if you
  want those back too;
- `backup-keys/`, when the snapshots are encrypted (or give each key with `--key-file`,
  or when asked).

The rsync line in "Backups off this machine" copies exactly these. `chem_orc.yml` is
not needed (if it is there, chemOrc reads the instances' names from it).

**In the dashboard**, the *Getting started* page (while there is no instance) and the
Backups area have a *Recover Instances* button. It asks where the backups are (a folder on
the machine chemOrc runs on, or a bucket or server), lists the instances found, and rebuilds
the ones you tick; the choices below are switches there. The rest of this section is the
command line.

**Rebuild** in a new, empty chemOrc folder on the new machine, pointing at the copy:

```bash
./chemOrc instance new from-backup --scan /mnt/old-site
```

It lists what it finds: each instance with its full snapshot sets, its archive (and
whether its password file is there) and chemCLI 0.2's loose `backup.sql.gz` +
`backup.data.tar.gz` (for example in a 0.2 folder's `instances/<name>/shared/backup/`).
You choose the instances to rebuild; then, for each:

- it is rebuilt from its newest full snapshot set (you are asked which one when there are
  several); **when no set survived, from its newest archive**, which is first turned into
  a full set, as `instance backup restore` does with an archive;
- it gets its **own name, address and port** and its settings, keys and compose files. A
  name, address or port already taken in this folder is refused for that instance;
- for the first instance of an empty folder, chemOrc offers to take over the old
  installation's identity (see "The installation's identity" in section 7);
- with your consent (default yes) its **backups are copied into the new instance**
  (snapshots, archive and password), so the history goes on; the scanned folder is left
  as it is;
- it is started and checked, like `on`;
- with your consent (default yes) its recorded **backup schedule is set up again** (snapshot,
  archive and prune jobs). When only an archive is left, what it records is known once it is
  read, so chemOrc asks beforehand and sets up what it finds.

**What doesn't come back**, because it belongs to the installation and no backup of an
instance holds it; set it up again afterwards:

- the backup schedule for **all instances** (`instance backup schedule --all-instances`);
- the **reverse proxy** with its certificates and Shibboleth registration, and the other plugins;
- **telemetry** (`system telemetry enable`), if you had switched it on.

chemOrc's own daily self-check is scheduled again without asking.

A failure doesn't stop the others. One summary at the end names what was rebuilt and
what failed; the exit code is non-zero if anything failed. An instance that was rebuilt
but did not start is kept, for a look at its logs: remove it with `instance maintain
remove` before trying again. A chemCLI 0.2 backup has no settings: it gets the default
address (change it afterwards with `instance settings address`) and the current ELN
release.

**Quiet mode** needs the instances by name and an answer to each question that applies:

```bash
./chemOrc -q instance new from-backup --scan /mnt/old-site --instances main,lab \
    --copy-backups --recreate-schedules --adopt-installation
```

| question | flags |
|---|---|
| Which instances? | `--instances a,b` (the names the list shows) |
| Copy the backups into the new instances? | `--copy-backups` / `--leave-backups` |
| Set the recorded backup schedules up again? | `--recreate-schedules` / `--skip-schedules` |
| Take over the old installation's identity? (empty folder only) | `--adopt-installation` (without it, quiet mode keeps this installation's own) |

A single set can still be restored into a new instance by naming its dump:
`instance new from-backup --db <set>.sql.gz --name <name>` finds the other files of the set
next to it.

---

## 6. Upgrading, patching, and resetting the ELN's code of an instance

```bash
./chemOrc instance upgrade                    # upgrade to the ELN release built into this chemOrc
./chemOrc instance upgrade --use ./compose.yml  # upgrade with a compose file of your own (path or URL)
./chemOrc instance upgrade --pull-only        # just pull the new image ahead of a scheduled downtime
./chemOrc instance upgrade -q --no-backup     # a quiet upgrade without the snapshot it takes first
./chemOrc instance maintain reset                      # re-create the ELN's code (the app volume) from its image; data stays (instance must be off)
```

`instance maintain reset` resets the ELN's code: it removes the app volume
(the ELN's code, eln and worker, with any local patches) and the next start fills it again from
the ELN's image. The database, attachments, spectra, settings and backups are kept. It stops
nothing itself, asks you to type the instance's name, and `--dry-run` shows what it would do.

The dashboard's Upgrade offers the same: its box **Take a snapshot first** is on; unticked it is
`--no-backup`, and there is then no way back through chemOrc if the upgrade goes wrong.

An instance must be stopped (`off`) before it can be upgraded or reset. chemOrc warns
at every startup if a newer, compatible ELN release is available for any configured
instance.

### Which ELN versions chemOrc installs

chemOrc creates and upgrades instances only with the ELN versions it ships. When you
create or upgrade an instance, the CLI menu and the dashboard offer the same list:

1. **ELN 4.0.2 — built into this chemOrc (no download)**: the compose file inside the
   chemOrc binary. It is the default everywhere, also for `--use` in quiet mode, and it
   needs no network, so it works on an air-gapped machine (the images still have to be
   there, see [parcels](airgapped.md)).
2. Other ELN versions this chemOrc supports, by their pinned compose files (downloaded),
   when there are any. For an upgrade only versions not older than the instance's are
   listed; the instance's own version is marked "current version".
3. **A newer ELN than this chemOrc knows** is never installed by fetching a newer
   release's files. When the daily release check found one, the list says
   "ELN <version> is available — update chemOrc first (`chemOrc system maintain update`)":
   a line above the CLI menu, a note under the dashboard's select. Update chemOrc, then
   upgrade.
4. **A compose file of your own (path or URL)**: `--use <path|URL>`; in the menu it asks
   for the path or URL, in the dashboard it opens a field for it.

An upgrade also renders the config files you changed through `instance settings config set`
again from the new release's file plus the keys you set, so paths of the old release (the
NMRium wrapper, Ketcher's `extSrc`) don't survive. A file you edited as a whole is kept as it
is; chemOrc tells you to compare it with the new release's file.

An upgrade keeps the instance published the way it was: the new compose file gets the
old host port and bind address (e.g. `127.0.0.1:4100:4000` stays on loopback, port 4100).
If the old `services.eln.ports` entry can't be read (long syntax, or no fixed host
port), the upgrade stops before changing anything and tells you how to rewrite it.

**Upgrading from ELN 3.x to 4.x breaks REST API clients.** Scripts and tools built on
[ChemotionApi](https://github.com/Chemotion/ChemotionApi) 31x (312, 314), the releases for
ELN 3.x, refuse ELN 4 servers. They stop working until they move to ChemotionApi 40x (401,
402), the releases for ELN 4.0. Check your integrations before upgrading. `instance upgrade` and the GUI
show this warning when an upgrade crosses into 4.x.

### A long first start

The first start after an upgrade, a patch or a reset migrates the database and compiles the
ELN's assets before the ELN answers. That takes minutes, and on a large instance much longer.
Let it finish; don't turn the instance off meanwhile.

- chemOrc looks at what the container does and not only at its health: while it still migrates or
  compiles, chemOrc says so and waits, up to 6 hours. It reports a failed start only when the ELN
  is done preparing and still doesn't answer, or when its container restarts over and over.
- Docker itself can call the container `unhealthy` during that time. chemOrc gives `eln` and
  `worker` an hour (`healthcheck: start_period` in `compose.orc.yml`) before a failing check
  counts; set a longer one in `compose.override.yml` if your instance needs it.

### Patching the ELN code (`instance settings patch`)

A fix for the ELN that is not yet in a released image can be applied to an instance
as a patch. `instance settings patch` runs the image's own `chemotion patch` command, so it works
on every ELN chemOrc manages (4.0 and later); a custom image without the command is
refused with a clear message.

```bash
./chemOrc instance settings patch list                               # the patches of the instance
./chemOrc instance settings patch add ./fixes/                       # the *.patch files in a folder, in name order
./chemOrc instance settings patch add ./0001-Fix-the-search.patch   # one `git format-patch` file
./chemOrc instance settings patch add <repo-url> <full-sha>...       # commits of a chemotion_ELN repository
./chemOrc instance settings patch revert <sha>                       # revert one patch (sha from `list`)
./chemOrc instance settings patch reset                              # remove all patches: back to the release
```

- **Patch files** are `git format-patch` output. chemOrc copies them into the instance
  folder (`shared/pullin/patches/`, which the container sees as `/shared/patches`) for
  the duration of the add and removes them afterwards. This works on an air-gapped
  installation.
- **Commits of a repository** are fetched by the container itself, so an air-gapped
  installation refuses this form. Give full 40-character SHAs.
- **Where it runs**: in the running `eln` container; if the instance is stopped, in a
  one-off container of the same image that starts nothing else.
- **Snapshot first**: every add, revert and reset takes a snapshot of the instance
  before it changes anything.
- **Taking effect**: the patches are commits in the instance's app volume. They take
  effect when `eln` and `worker` start again, which runs the patch's database
  migrations and recompiles the assets (several minutes). After a change to a running
  instance chemOrc asks whether to restart them now; in quiet mode pass `--restart`,
  otherwise it only logs that a restart is needed (`./chemOrc restart` does it later).
- **What a patch can't do**: patches that change dependencies (`Gemfile*`,
  `package.json`, `yarn.lock`) are refused; they need a new image. Reverting or
  resetting a patch does not roll back the migrations it ran. An upgrade (a new image)
  or `instance maintain reset` starts from a fresh app volume, without the patches.
  Backups don't contain patches either: after going back to a snapshot, add them again.
- `list` shows a reverted patch as "reverted by `<sha>`" (the image itself lists the
  revert as a second entry).
- A patch that is applied already is left out when you add it again. A reverted one can be
  added again.

In the dashboard, the instance's **Patch** button opens the same: the list, adding from
uploaded patch files, a file or folder on the host or commits of a repository, revert,
remove all, and the restart of eln and worker after a change.

#### Patches from the feed

The maintainers publish fixes to the ELN between releases in a patch feed: a list
(`index.yml`) and the patch files on the `patches` branch of chemOrc's repository. Each
patch has an id like `CP-2026-0001` and a version (`v1`, `v2`, …), says which ELN releases
it applies to, how severe the problem is (`critical`, `high`, `medium`, `low`, or `bugfix` for
a fix without security impact), and which other feed patches it needs first. chemOrc never applies a feed
patch on its own; it tells you what is there.

```bash
./chemOrc instance settings patch available                  # what the feed offers this instance, as a tree
./chemOrc instance settings patch available --all            # also private, superseded, withdrawn and inapplicable ones, with the reason
./chemOrc instance settings patch add --feed CP-2026-0002    # apply it, with what it requires
./chemOrc instance settings patch add --feed CP-2026-0002 --with-requires -q   # the same without questions
```

- **The tree.** `available` indents each patch under the patches it requires. A patch is
  shown at the highest severity of the offered patches that need it ("high (via a patch
  that requires it)"), so a small fix that a critical one depends on is not overlooked.
- **Applying.** `add --feed` downloads the files it needs and checks each one's sha256
  against the list; a file that does not match is refused. It shows the plan, takes one
  snapshot, and applies the required patches first, in order. When a newer version of a
  patch you have is out, or a patch replaces others, the old ones are reverted first. If a
  step fails, nothing more is applied and the snapshot is the way back.
- **What it asks.** Patches the instance does not have yet but needs are applied only after
  you agree (`--with-requires` in quiet mode). A *private* patch (meant for one site,
  named to you by the maintainers) is never offered; naming it is the request. Next to
  patches you added yourself (see below) it asks you to check them first
  (`--local-patches-checked`).
- **Reverting.** `patch revert` refuses to remove a feed patch that another applied feed
  patch still needs, and names it; revert that one first.
- **The daily check.** Once a day, together with the update check, chemOrc reads the list
  and remembers what each running ELN 4 instance is offered; `instance check status`
  lists it. Offline it keeps using the last copy and says so once; an air-gapped
  installation never downloads it (see the [air-gap guide](airgapped.md)).
- **Critical patches.** A patch of severity `critical` that an instance lacks puts a red
  line on every interactive command, and a banner at the top of the dashboard, until it is
  applied. Quiet runs and scheduled jobs print nothing (the log has it);
  `system maintain check-installation` logs it as an error.
- **Your own patches.** chemOrc keeps a record of the patches you added that are not from
  the feed (`local_patches` in `chem_orc.yml`). `patch list` marks each patch as a feed
  patch (with its id, version and severity) or local; `available` reminds you that local
  patches may clash with feed patches. An upgrade or `instance maintain reset` starts from
  a fresh app volume: chemOrc warns that the patches are gone and clears the record;
  re-apply what you still need.

In the dashboard, the **Patch** dialog shows the same feed tree with an **Apply** button
per offered patch, asks what `add --feed` asks, and marks feed and local patches in the
list.

**Coming from chemCLI 0.2:** its hidden `hotfix` command is gone; use `instance settings patch`.
0.2's record of applied patches (`cli_state.patches` in `chem_cli.yml`) is not carried
into `chem_orc.yml`: the image's `chemotion patch list` is the record now.

---

## 7. Advanced: proxy, log viewer, cleanup, self-update, uninstall, air-gap parcels

Already have your own nginx or Apache (with or without Shibboleth) in front of your services?
See [Running Chemotion ELN behind your own reverse proxy](own-reverse-proxy.md) for what an
instance needs from it, with examples.

```bash
./chemOrc system plugins proxy       # configure/start/stop an Nginx, Traefik, or Apache reverse proxy in front of your instance(s)
                                     # (until one is set up, the menu offers only the three set-ups: nginx, Traefik, Apache)
./chemOrc system plugins dozzle      # configure/start/stop the Dozzle container-log viewer
./chemOrc system plugins goaccess    # configure/start/stop the Network Dashboard: who visits your instances
./chemOrc system plugins glances     # configure/start/stop the System Dashboard: how busy the machine is
./chemOrc system maintain cleanup     # find and remove stale Docker containers/volumes/networks left by this installation (--force: without asking; required with -q), then offer unused Chemotion images (interactive only)
./chemOrc system maintain update      # check for / install a newer chemOrc release
./chemOrc system maintain uninstall   # remove every instance, its data, and chemOrc's own config/log files
./chemOrc system maintain parcel      # build/use an air-gap transfer file for a network-disconnected system
./chemOrc system history     # keep a history of chemOrc's own files (off until you turn it on, e.g. in the onboarding; needs git)
```

The proxy tells instances apart by host name, so give each instance its own (e.g.
`https://eln.example.org`) as its web address. Once a proxy is configured, such an instance's
`PUBLIC_URL` (the address the ELN builds its links from, also used by NMRium and
ChemDesktop) becomes the proxy's: `https://<host>` with SSL, `http://<host>` without, plus
the port when it isn't 443/80. `system plugins proxy configure` updates it and names the instances
concerned; restart those that are running (`./chemOrc restart -i <name>`). After a change of the
proxy's type (nginx to Traefik, say) they answer 404 until then; the command offers to restart
them, and so does the Plugins page. A `PUBLIC_URL`
of your own in an instance's `.env` (`instance settings config set .env`) does not change this: the
ELN uses the one chemOrc sets for the container, and chemOrc warns when the two differ. Instances on
`localhost` keep their own address and get no proxy entry. You configure the proxy once:
after every command that adds, removes or re-addresses an instance, chemOrc updates the
proxy's configuration and restarts a running proxy if it changed. With SSL, nginx and Apache
redirect plain-HTTP visitors to the HTTPS port you configured. Long exports, imports and uploads get
through: the proxy waits five minutes for the ELN's answer (Traefik without a limit), and an upload may
take as long as data keeps arriving (with Traefik one hour). Traefik's dashboard is published on
`127.0.0.1` only, on port 24370 (the next free port when that one is taken; never a port of
another plugin), and has no sign-in of its own. Choose another port with
`system plugins proxy configure --dashboard-port`, which also asks for it, or in the Plugins page's
proxy form. chemOrc's dashboard serves it at
`/traefik/` on its own address, behind the dashboard's sign-in: with Traefik configured, the
Reverse Proxy card on the Plugins page has an **Open Traefik Dashboard** link (a new tab), the
same locally and through `gui connect`. With nginx or Apache configured, or no proxy at all,
`/traefik/` says so; with Traefik stopped, it says Traefik's dashboard is not answering.
`system plugins proxy status` prints both addresses. To reach it without the dashboard, forward
the port yourself: `ssh -L 24370:127.0.0.1:24370 <server>` (with the port `proxy status` prints),
then open `http://127.0.0.1:24370/dashboard/`.

**Changing the type of proxy.** chemOrc changes the proxy from nginx to Traefik or to Apache: run
`system plugins proxy configure` with the new type (the Plugins page: choose it in the proxy form). It
stops nginx and starts the new proxy; the new one asks Let's Encrypt for its own certificates (Apache
uses nginx's). Every other change (Traefik or Apache to anything else) goes through removing the
proxy: `system plugins proxy remove`, then set up the new one from the start.

**Removing the proxy.** `system plugins proxy remove` (the Plugins page: **Remove** in the proxy's
card) stops the proxy and moves its folder aside, to `proxy.removed-<YYYYMMDD-HHMMSS>` with its certificates and
logs. Each instance gets its own address back once it is restarted (the command offers it), and the
Network Dashboard, which reads the proxy's log, is stopped. While the proxy runs the Shibboleth
sign-in, or an ELN shows the Shibboleth button, chemOrc refuses: take Shibboleth off first
([Shibboleth](shibboleth.md)), so that the ELN's Shibboleth address is never reachable without a
proxy that guards it.

**Your own containers behind chemOrc's Traefik.** Traefik also routes containers that are not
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

**When the ELN is not there**, visitors see a page that says why, instead of the proxy's error page:

- **switched off**, after `off`;
- **starting**, with what it does at the moment (migrating the database, say);
- **under maintenance**, during an upgrade, a restore, a reset or a change of a service's version;
- **not reachable**, with the advice to tell the administrator, for everything chemOrc did not do
  itself, such as a crash or a restart of the server.

The page reloads by itself until the ELN is back. Programs get the same as JSON (`state`, `title`,
`text`). If chemOrc is interrupted, "starting" and "under maintenance" turn into "not reachable" after 15
minutes. With Traefik a small extra container serves the page. This needs chemOrc's own proxy; with a
proxy of your own, set up its error page there.

#### Dozzle

`system plugins dozzle configure` writes Dozzle's compose project (one per installation, port
24367 unless you pick another, published on `127.0.0.1` only); `start` and `stop` run and remove it.
Dozzle comes ready to use: there is no setup wizard and no second password, and it can only show
logs, not open a terminal in a container or stop one. Besides Dozzle the project
holds a small log container, `chemorc-log-<id>` (the pinned busybox image), that follows
chemOrc's own `chem_orc.log` through a read-only mount of the work folder (so it keeps following the
log across its rotation). chemOrc's log therefore
shows in Dozzle beside your services' logs, with chemOrc's labels, and goes away with Dozzle
(`stop`, and `system maintain uninstall`).

The ELN's container in Dozzle has a link to the ELN's web address (the address you open it at, behind
chemOrc's proxy the proxy's); it follows a change of address when the containers are made again.

Dozzle serves its pages under `/dozzle/`, and chemOrc's dashboard serves it there on its own
address, behind the dashboard's sign-in: the Dozzle card on the dashboard's Plugins page shows
an **Open Dozzle** link (a new tab) while Dozzle runs, the same link locally, on a headless
server and through `gui connect`. A tab opened from the dashboard shares its sign-in; opened
without it, `/dozzle/` asks you to sign in to the dashboard first. On the machine Dozzle runs on
it also answers directly at `http://127.0.0.1:24367/dozzle/` (your port), which
`system plugins dozzle status` prints along with the dashboard's path. To reach it from another
machine without the dashboard, forward the port yourself: `ssh -L 24367:127.0.0.1:24367 <server>`,
then open `http://127.0.0.1:24367/dozzle/`.

#### Network Dashboard (GoAccess)

The Network Dashboard shows how many people visit your instances, when, and which pages they
open. It reads the reverse proxy's log, with the program GoAccess.

```bash
./chemOrc system plugins goaccess configure   # port 24368, or the next free one
./chemOrc system plugins goaccess start
```

Open it from chemOrc's dashboard, at `/goaccess/`, behind the dashboard's sign-in; this works on a
headless server and through `gui connect` too. It has no address of its own.

You can set it up before there is a reverse proxy: its page then says that it is waiting for one,
and the visits appear as soon as a proxy runs and somebody visits. It works with nginx, Traefik and
Apache alike, and stays when you change the proxy.

It leaves out the last part of each visitor's address. `configure --full-addresses` keeps the full
address from then on (`--full-addresses=false` goes back). Its figures are kept for a year, over
restarts, in the folder `goaccess`.

#### System Dashboard (Glances)

The System Dashboard shows how busy the machine is that runs your instances: its processor, memory,
disks and network, the running processes and containers, and its sensors (temperatures, battery). It
uses the program Glances.

```bash
./chemOrc system plugins glances configure   # port 24369, or the next free one
./chemOrc system plugins glances start
```

Open it from chemOrc's dashboard, at `/glances/`, behind the dashboard's sign-in; like the Network
Dashboard it has no address of its own. Press `h` on the page for its keys, for example to sort the
processes. In the list of disks, names begin with `/rootfs`: `/rootfs/home` is the machine's `/home`.

It only shows; nothing can be changed there. Everyone who can sign in to the dashboard sees how
the machine's programs were started, and that can contain a password. The state of the disks'
hardware (SMART) is left out, because it needs full access to the disks.

**With Docker Desktop** (Windows, macOS), the figures are those of the virtual machine that Docker
runs in, and there are none for the network. Under the disks, *chemOrc folder* is the disk that holds
chemOrc's folder, and *Docker data* the one that holds the instances' data.

**Always use HTTPS**: configure the proxy with `--ssl-type letsencrypt` (free certificates from
Let's Encrypt, see below) or `custom` (your institution's certificate, [see below](#your-own-certificate)). `none`
sends everything, passwords included, unencrypted; use it only for a test on your own computer.
Every proxy accepts TLS 1.2 and 1.3 only and offers the hybrid post-quantum key exchange
X25519MLKEM768 first; existing certificates are kept as they are. Details, and how to check
them:
[Security](security.md).

#### Your own certificate

With `--ssl-type custom` the proxy uses a certificate from your institution. You need up to three
files, as text (PEM):

| File | Option | |
| --- | --- | --- |
| The certificate | `--ssl-cert` | It has to name every host name the proxy serves, or have a wildcard that covers them |
| Its private key | `--ssl-key` | Without a password. Not needed when it is in the certificate's file |
| The intermediate certificates ("chain") | `--ssl-chain` | Not needed when they are in the certificate's file |

```bash
./chemOrc system plugins proxy configure                       # asks for everything, the files too
./chemOrc system plugins proxy configure -q --ssl-cert eln.pem --ssl-key eln.key --ssl-chain chain.pem
```

In the dashboard, choose the files in the proxy's form on the **Plugins** page. chemOrc checks them
before anything is changed. It refuses a key that doesn't belong to the certificate, a key with a password and an
expired certificate, and warns about a host name that isn't covered, a missing intermediate
certificate and an end within 60 days. It puts the certificates in the order web servers need
and keeps its own copy as `proxy/ssl/cert.pem` and `proxy/ssl/key.pem` (readable by you only).

**To replace it** before it ends, do the same with the new files. The proxy reads them when it
restarts, which chemOrc offers (and does by itself with `-q` and in the dashboard).

Other formats have to be converted first: `openssl x509 -inform der -in cert.cer -out cert.pem`,
and for `.p12` or `.pfx` files `openssl pkcs12 -in file.p12 -nodes -out all.pem`, which gives one
file with everything, for `--ssl-cert`. Delete that file afterwards: it holds the key.

#### Let's Encrypt

With `--ssl-type letsencrypt` every instance gets a certificate of its own, which nginx, Traefik
and Apache renew by themselves. It needs:

- **A public host name per instance**: the full name of the server on the internet (a fully
  qualified domain name, FQDN), such as `eln.chem.example.org`; not `localhost`, not an IP
  address, not a short name like `eln`. It must already point to the server in DNS.
- **Access from the internet**: Let's Encrypt connects to the server on port 80 with nginx and
  Apache, on port 443 with Traefik. If the proxy listens on another port, forward that one to it.
- **Your own email address**, or your team's (`--ssl-email`). Let's Encrypt registers the
  certificates to it and writes to it about them, for example when one has to be revoked. It is
  not sent to the Chemotion team.

chemOrc refuses to configure it when no instance has a public host name, and warns about each one
that has none or that DNS doesn't know yet. Until a host has its certificate it is served with a
self-signed one. With nginx and Apache the certbot container does the work: it starts half a
minute after the proxy, looks after every host separately, checks for renewals every 12 hours and
tries again an hour after a failure. Its log says why a host has no certificate:
`docker logs <proxy>-certbot`, or Dozzle.

How chemOrc connects the proxy and the instances:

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

**Shibboleth.** People sign in with the account of their institution. This needs an Apache in front
of the ELN: chemOrc's own one, for which it builds an image with the Shibboleth service provider
(this needs the network), or an Apache your institution runs already, for which it makes the files
and shows the commands. You register each instance with your institution's identity provider, and
switch the sign-in on in the ELN. The guided setup (*Set up Shibboleth sign-in* in the *Sign-in*
section of the *Plugins* page, or `system plugins sign-in shibboleth`) leads through it. The [Shibboleth guide](shibboleth.md) has the rest: what to prepare, accounts,
updates, and what to do when a sign-in fails.

**OpenID Connect.** People can also sign in with an account at another service that speaks
OpenID Connect, such as an institution's login service. This needs no particular proxy: only an
https address for the instance. The guided setup (*Set up OpenID Connect sign-in* in the *Sign-in*
section of the *Plugins* page, or `system plugins sign-in oidc`) shows what to ask the provider
for, saves the issuer, the client ID and the client secret in the ELN, and tests the result. The
[OpenID Connect guide](oidc.md) has the details.

chemOrc checks for a newer release of itself once every 24 hours; disable this with
`./chemOrc system maintain update --disable-autocheck`. If the check can't reach GitHub
(no network, a proxy, or a release file that is not published yet and answers 404), it
prints one warning (a URL that fails again in the same run is not warned about twice) and
your command continues; the failed attempt counts as the day's check, so it tries again
after 24 hours.

`system maintain update` downloads the release built for your operating system and processor
and replaces the running executable where it lives, even if you renamed it or run it
from another directory. The previous version stays next to it as `<name>.old`. The
folder holding the executable must be writable (e.g. use `sudo` for `/usr/local/bin`).

> `system maintain uninstall` is destructive: it stops and removes every configured instance
> (containers, volumes, and instance folder) before deleting `chem_orc.yml` itself, the
> installation key's copy `.chemorc-installation`, every cron job of this folder (the
> daily check, telemetry, and the instances' backup schedules), chemOrc's own services (the
> reverse proxy and Dozzle, with their folders, and their containers, volumes and networks
> of this installation, even those their folders no longer name), the networks it made for this
> installation, and its lock files. Your backups are kept, in `instances/<internal-name>.removed-<YYYYMMDD-HHMMSS>/`:
> they are your data; delete those folders yourself once you no longer need them. Removing a single instance
> removes its backup schedule too.
> For safety it only runs interactively, in a terminal, where you type `chemOrc` and then
> confirm: it refuses quiet mode (`-q`) and runs without a terminal (scripts, cron), and the
> dashboard doesn't offer it.
> At the end it lists the Docker images this installation used that no container uses any
> more and asks whether to remove them too (default no: images are shared Docker state and
> can be big to download again). The record of those images, `.chemorc-images.json`, goes
> with the uninstall.

### Cleaning up images

Each ELN release brings new images (several GB together), and the old ones stay on the
disk. `system maintain cleanup` offers them after the stale containers, volumes and
networks, in two groups:

- **This installation's images, no longer used** (selected): images this work folder's
  compose files (instances, proxy, Dozzle) or chemOrc's helper images referenced, which
  nothing references now. chemOrc keeps a record of what it referenced in
  `.chemorc-images.json` (readable by you only) next to `chem_orc.yml`; an image stays in it
  after it is no longer referenced, which is how chemOrc knows it is yours and stale.
- **Chemotion images this installation didn't use** (not selected): images built by the
  Chemotion bakery (label `chemotion.internal.service.id`), or Chemotion images
  (`complat/…`, `ptrxyz/…`, `epmlsop/indigo-service`) named by any ELN compose file chemCLI
  0.2 or chemOrc ever shipped. Another chemOrc folder, chemCLI 0.2 or you by hand may have
  downloaded them. If you select one, chemOrc warns before the final yes: another chemOrc
  folder or chemCLI on this computer may need it and would download it again.

General-purpose images (such as `postgres`, `nginx`, `busybox`, `traefik`) are offered only
when this installation used them (marked "general-purpose": other software may use them too);
chemOrc never lists one it didn't use.

Never offered: an image any container on this computer uses (running or stopped, of any
project, chemOrc's or yours), what this installation references now (its compose files, the
service matrix of its ELN versions, chemOrc's current helper and proxy images) and, on an
air-gapped installation, each service's previous image and the previous ELN release's images.
Images chemOrc can't attribute to Chemotion are not listed at all. chemOrc checks these rules
again just before removing, removes each image by its ID (all its tags go together), and never
uses `docker image prune` or `--force`. Quiet mode (`-q`) never lists or removes images; with
`--dry-run` the list is shown and nothing is removed. The dashboard's Advanced › Cleanup has
the same list (step 3, "Unused Chemotion images"), after the stale resources and the retired
instances, in the order of the command.

**The one-off at the move to 3.0.** On the first interactive run of chemOrc 3.0 in a folder
(right after a chemCLI takeover, or the first run on a host with such images), chemOrc says
how many unused Chemotion images it found and asks once whether to look at them. Your answer,
yes or no, is remembered and the question never comes again; `system maintain cleanup` offers
them whenever you like. chemOrc can't tell who downloaded images before 3.0, so most of them are
in the second group then.

After an ELN upgrade or a service version change, chemOrc says in one line how many of this
installation's images are no longer used and that `system maintain cleanup` can remove them.

Neither the one-off question nor that line appears while no instance is up (what looks unused
may just be switched off); the one-off is then asked on a later run. `system maintain cleanup`
itself works whatever is running.

### The installation's identity

On its first run in a work folder (or when it takes a chemCLI folder over) chemOrc makes a
random **installation key**, whose id (32 hex characters) identifies this installation. It
is not derived from your host name, user name or hardware, and it is sent nowhere unless you
turn [telemetry](#telemetry-system-telemetry) on. chemOrc uses it locally:

- **Labels.** Every container, volume and network chemOrc creates carries
  `net.chemotion.orc.installation=<id>`. Existing instances get it at their next start
  (`on`/`restart`). A volume that already exists keeps the labels it was made with (Docker
  can't change them), so a volume made without the label carries no installation id.
- **Cleanup.** `system maintain cleanup` removes only stale resources that carry this
  installation's id (or an earlier id of it, see below). Stale-looking resources with another
  installation's id, or none, are listed as "not this installation's" and never removed: another
  chemOrc work folder on the same host keeps its resources. Remove those by hand with `docker`
  if you are sure they are leftovers.
- **The proxy's names.** chemOrc's reverse proxy (its compose project, containers and
  networks) is named `chemorc-proxy-<first 8 characters of the id>`, so moving the work folder
  doesn't rename it. When the id changes (a recovered site takes over its old identity, say),
  chemOrc stops the proxy under its old name and starts it under the new one the next time it
  writes the proxy's files.

The key is kept in `chem_orc.yml` (section `installation`), in a private copy
`.chemorc-installation` next to it, in every snapshot and in every restic archive. chemOrc
checks the copies at every run and, once the folder holds an instance, once a day (a cron job
running the hidden `system maintain check-installation`, added when the first instance is made
and removed by uninstall; a folder you only explore gets no scheduled job; on Windows it is a
Task Scheduler task) and repairs a missing or
damaged copy from the others, logging what it did. If every copy is lost, it makes a new key
and keeps the old id (read from the labels of your containers, volumes and networks) in
`installation.previous_ids`, so cleanup still treats those resources as this installation's;
telemetry, if on, then reports as a new installation. When you restore the first instance of
an empty work folder from another installation's snapshot (`instance new from-backup`, also
with `--scan`), chemOrc offers to take over that installation's identity, so a site recovered
after a disaster keeps it; quiet mode does only with `--adopt-installation`.

### Air-gapped installations (`system maintain parcel`, `--airgap`)

Running chemOrc on a machine without internet access is possible but tedious and
limited — avoid it if you can. Everything about it (parcels, `--airgap`, what doesn't
work) is in **[Air-gapped installations](airgapped.md)**; read it in full before going
that way.

In short: on the air-gapped host, `system maintain parcel request --name <instance>` writes a
small file naming the images that instance needs and the host's platform (the dashboard's
*Services* panel offers it as a download too); on a connected machine with the same chemOrc
version, `system maintain parcel export --request <file> --out <parcel>` builds the parcel;
back on the air-gapped host, `system maintain parcel upgrade <parcel>` checks it (version,
checksums, platform, every image needed) before it loads anything. A running instance is turned off
for the upgrade (after those checks and the image load; chemOrc asks first, except in quiet mode),
then chemOrc takes a full snapshot (without one nothing is upgraded), and
`--start` starts it again afterwards. Parcels never carry the
reverse proxy, Dozzle or the Apache + Shibboleth image; the air-gap guide shows how to move
those by hand. The dashboard's *Plugins → Air-gap Parcels* does the rest of `system maintain parcel`:
load, create an instance from, or upgrade an instance from a parcel (a path on the machine chemOrc runs on;
a running instance is turned off for the upgrade, and started again if you tick the box), and build a parcel from a request, a compose file or one image. Naming the request file offers the parcel
file to write, in the request's folder, as `<instance>-<ELN version>-<platform>-<YYYYYYMMDD-HHMMSS>.parcel.tar.gz`
(the field is left alone once you type your own).

### When GitHub can't be reached

Much of chemOrc depends on GitHub, where chemOrc and its files are published. Every request
chemOrc makes has a time limit, so a network that is down, filtered or very slow never leaves a
command hanging: connecting and the first answer get 5 seconds, a small request 15 seconds, and a
download is given up when no data arrives for 30 seconds (a slow link that keeps delivering
finishes, however long it takes).

What happens then depends on what the request was for:

- **Background checks** (the daily update check, the service list and the image history): chemOrc
  uses the copy it has, or skips the check, says so once, and carries on with your command. The
  next day's check tries again.
- **What a command needs** (creating an instance, upgrading, `system maintain update`): the command
  stops before it changes anything, says that GitHub could not be reached, shows the error, and
  tells you what to do: retry, check the network, the proxy (`HTTPS_PROXY`, `NO_PROXY` are
  honoured) or the firewall, or work without GitHub with a parcel. A download is saved under a
  temporary name and put in place only when it is complete, so a half-downloaded file is never
  used; a failed `system maintain update` leaves the running chemOrc as it was.

Your instances keep running without GitHub. See [Air-gapped installations](airgapped.md) for
working without it on purpose. Behind a firewall, `chemOrc system check addresses` lists every
internet address to allow and `--test` tries them; see [Outgoing addresses](outgoing-addresses.md).

chemOrc remembers when it last reached GitHub (`github_reached_on` in the `cli_state` section of
`chem_orc.yml`). When a request fails and GitHub has not been reached for more than 7 days (counted
from the first failure if it never was), chemOrc says so in one line: it can't see updates or
critical patches, so check the network, proxy or firewall, or mark the installation air-gapped if
that is intended. `instance check status` and the dashboard say it too. Nothing is said on an
air-gapped installation, when the daily check is switched off (`--disable-autocheck`), or in a quiet
run, which only writes a warning to the log.

### History of chemOrc's files (`system history`)

chemOrc can keep a history of its own files: one entry for every action that changes
them, so you (or a helpdesk) can see what changed, when, and by which command or
dashboard operation. It is **off by default**; the [onboarding](#before-your-first-instance-the-onboarding) before the first instance offers to turn it on.

```bash
./chemOrc system history enable            # turn it on (needs git in PATH); records the current state
./chemOrc system history list              # the entries, newest first: id, date, what changed
./chemOrc system history show <id>         # one entry and the files it changed
./chemOrc system history diff <id> [<id>]  # the changes of one entry, or between two (older first)
./chemOrc system history restore <id>      # put the files back as they were in <id>; recorded as a new entry
./chemOrc system history prune             # drop every older entry, keep the current state (--force: without asking)
./chemOrc system history disable           # turn it off; asks whether to delete it (--delete: do)
```

The history needs git 2.32 or newer, installed and available in your PATH. Without it, the
commands and the dashboard say so (*git must be installed and available in PATH for this feature
to work*, with the version found when it is too old) and nothing is turned on; the onboarding
does not offer the history at all.

The dashboard's *Advanced → History of chemOrc's Files* has the same: turn it on or off (with or without
deleting it), the entries with **Show**, **Changes** and **Restore**, a comparison of two entries, and
**Drop the Older Records** (a confirmation comes first). Changes can show secrets: they are shown to you
and not written to the log.

`prune` restarts the history at the current state: older entries, and the secrets in them,
are deleted for good. It is the way to drop the keys of a removed instance; after
`instance maintain remove`, chemOrc offers it (interactively only).

`restore` puts back **files only**. Volumes, images and containers stay as they are, so it
refuses while an instance whose files it would change is running; turn the instance off
first. Files that did not exist at `<id>` are left in place (it says which). Afterwards
chemOrc reads `chem_orc.yml` again. Take care with a compose file from before an upgrade:
the database has been upgraded since and does not fit the old ELN version. Don't start
the instance with it; pair it with `instance backup restore`, which restores the pre-upgrade
snapshot (within ELN 4; there is no rollback to ELN 3 with chemOrc).

- **What is kept**: `chem_orc.yml`; each instance's `compose.yml`, `compose.orc.yml`, `compose.override.yml`,
  the `old.*.compose.yml` copies an upgrade leaves, and the files in
  `shared/pullin/` that `instance settings config` edits (`*.yml`, `config/*.yml`, `.env`); the proxy's
  `compose.yml`, `*.conf` and Traefik's dynamic configuration; Dozzle's `compose.yml`.
  Nothing else: never backups, logs, parcels, restic repositories, lock files, or TLS
  keys and certificates (`*.key`, `*.pem`, `acme.json`). A file larger than 1 MiB is
  skipped with a warning.
- **When**: after every command that may change something (not after read-only ones such
  as `system instances`, and never with `--dry-run`), and after every dashboard operation.
  A failed action is recorded too, marked "(failed)". Changes you made by hand since the
  last entry are recorded first, as "changes made outside chemOrc", so each entry shows
  only what its action did. An entry is made only when something changed.
- **It is not a backup.** Databases and attachments live in Docker volumes and in your
  snapshots and archives (§5); the history holds only chemOrc's configuration files.
- **It holds secrets.** `compose.orc.yml` carries each instance's secret keys and
  `chem_orc.yml` may carry restic passwords; the history keeps them, also after an
  instance is removed. It lives in `.chemorc/history.git` in the chemOrc folder, readable
  by your user only. `prune` drops the secrets of older entries; turning the history off
  with `--delete` removes it altogether.
- **git**: the history uses the `git` program installed on the system (2.32 or newer). It
  never uses your own git settings, name, signing key or hooks, and never touches a
  `.git` folder of yours. If the history is on and `git` is gone, chemOrc warns once
  and carries on without recording. On an air-gapped host, install git from your
  distribution's packages before turning the history on.
- In quiet mode (`-q`) `list` and `show` write to `chem_orc.log` instead of the screen;
  `diff` writes nothing (it can contain secrets).

### Telemetry (`system telemetry`)

With your consent chemOrc reports, **once a month**, how many instances it manages, their
ELN versions, each instance's address and how many users signed in within the last six
months in each running instance. It is **off by default**: chemOrc asks once, in the [onboarding](#before-your-first-instance-the-onboarding) (the
default answer is no) and again after each upgrade while you have not agreed; it never asks
in quiet mode, in scripts or on an air-gapped installation. The full privacy notice, with
who receives the data, how long it is kept and how to have it removed, is
**[Telemetry: what chemOrc reports, and your rights](privacy-telemetry.md)**.

```bash
./chemOrc system telemetry status    # on or off, install id, when it last reported
./chemOrc system telemetry preview   # the exact report that would be sent now (sends nothing)
./chemOrc system telemetry enable    # agree; schedules the daily job (cron)
./chemOrc system telemetry disable   # withdraw: sends a notice, turns it off, removes the job
```

- **What is sent**: the chemOrc version, operating system and processor type, a random
  install id (no host name, user name or hardware), and for each instance its ELN version,
  its **address** (scheme, host and port as you configured it, no path or query; the
  receiver may try to reach it to learn whether the
  instance is public or only inside a network or VPN) and the *number* of active users
  (`null` if the instance is not running; chemOrc never starts an instance to count). No
  instance names, user names, e-mail addresses or data. Look at it
  with `preview` before you agree; the dashboard shows the same under *Instance →
  Installation → Telemetry*.
- **Schedule**: on Linux and macOS a daily cron job runs the (hidden) `system telemetry
  send`, which sends only when this month's report has not gone out, so a failed attempt is
  retried the next day. On Windows it is a Task Scheduler task; the first command of a month
  also sends it in the background. After three failed attempts in a row chemOrc says so once.
- **Air-gapped installations never send**, whatever the setting, and cannot enable it.
- **The key** that signs the reports is the installation's own key (see
  [The installation's identity](#the-installations-identity)), kept in `chem_orc.yml` under
  `installation` (readable by your user only). It exists from the first run, but its id
  leaves your machine only in a report, so only while telemetry is on. If you keep the
  [history of chemOrc's files](#history-of-chemorcs-files-system-history), it keeps this key
  too, like the restic passwords.
- **Quiet mode** prints nothing; `enable` and `disable` work as explicit commands, but a
  prompt never turns telemetry on in quiet mode.
- A build without a telemetry address sends nothing, whatever the setting.

#### The mailing list (`system telemetry register`)

With the telemetry question, the onboarding asks whether you would like to
join the Chemotion ELN mailing list (default no; an empty address is a no too). Until an
address has been delivered, it asks again after each chemOrc upgrade.

```bash
./chemOrc system telemetry register                          # asks for the address
./chemOrc -q system telemetry register --email you@example.org
```

- Only the e-mail address is sent, to the same receiver as telemetry, with nothing that links
  it to this installation or to telemetry; it works with telemetry off. The receiver's
  operators add it to the list and do not store it anywhere else. Unsubscribe through the
  list itself.
- chemOrc checks only that the address looks like one, and keeps it nowhere: not in
  `chem_orc.yml`, not in the log.
- If it cannot be delivered, the question says so in one line and the command goes on;
  `register` itself fails with the reason. Run it again later, or answer the question after the
  next upgrade. Once an address was delivered, chemOrc notes that (not the address) and stops
  asking.
- Not asked in quiet mode, in scripts, on an air-gapped installation, or by a build without a
  receiver address (which says nothing about it). The dashboard has the same form under
  *Instance → Installation → Telemetry*. See
  [Registering for the mailing list](privacy-telemetry.md#registering-for-the-mailing-list).

---

## 8. The web dashboard (`chemOrc gui`)

```bash
./chemOrc gui                       # start the dashboard, bound to 127.0.0.1:24366, and open your browser
./chemOrc gui --host 0.0.0.0 --server-token <secret of 16+ characters>   # expose beyond loopback (requires an explicit strong token)
```

Every user of the machine can read `--server-token` in the process list. On a machine you share,
set the environment variable `CHEMORC_SERVER_TOKEN` instead.

**While the dashboard runs, use it for changes.** Commands that only look (`system
instances`, `instance check status`, `instance check logs`, `system maintain files view`, `off`, …) work as usual, but a
command that changes chemOrc's configuration (creating, removing or upgrading an
instance, changing services or configs, `on`, …) refuses with a message saying the
dashboard is running — otherwise the dashboard would overwrite that change with its own
copy of the configuration. Likewise the dashboard won't start while such a command is
still running, and it won't save `chem_orc.yml` from its system maintain files view; stop the
dashboard and use `./chemOrc system maintain files edit chem_orc.yml` instead. Scheduled backups
(`instance backup snapshot`, `instance backup archive`, `instance backup list`) are the exception: they run
alongside the dashboard, one operation at a time. The dashboard shuts itself down after
5 idle minutes.

### The dashboard's pages

The rail on the left has one tab per area; the instance picker at the top chooses the
instance that Instance, Users, Logs and Consoles work on.

- **Getting started**: the [steps before your first instance](#before-your-first-instance-the-onboarding).
  It is there, and opens by itself, only while there is no instance.
- **Instance (*name*)**: the selected instance. At the top its status, how many services are
  online and how old its newest backups are; then **Services and Configurations** (turn
  services on and off, edit the ELN's configuration files, open a service's log);
  **Operations**, one list of everything you can do to the instance: start, stop and restart,
  ping, upgrade, patches, service versions, the address, minimal privileges, per-link networks,
  duplicate and restore from backup, and last, marked as destructive, resetting the ELN's code (the app volume)
  and removing it. Each entry has a one-line description and an (i) that explains when to use
  it, what happens, what is kept and how to undo it (on hover, or on keyboard focus).
  **Backups** holds the schedules, snapshots and archives. At the bottom, apart,
  **Installation — applies to all instances** holds **Telemetry** and the **Support Bundle**.
- **Users**: **Statistics** (the table of `instance users list`) and **Management** (create,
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
  while you look at other tabs.
- **Workspace File Explorer**: chemOrc's working folder; view and edit files, upload into and
  download from an instance's folder. chemOrc's own backup credentials (the archive location and
  password, a snapshot's `.secrets.env`, backup keys) are listed with a lock: opening one shows the
  `cat` command that prints it in a terminal on that machine, never its content. The ELN's own
  configuration files are shown and edited as they are.
- **Plugins**: the reverse proxy, Dozzle, the Network Dashboard, the System Dashboard and the air-gap
  parcels.
- **Advanced**: the history of chemOrc's files and the cleanup (stale Docker resources,
  retired instances, unused Chemotion images, in the order of `system maintain cleanup`).
  Use it only when Chemotion Support suggests it: these operations can break an installation.

Below the pages, **Tools** opens what you have set up, each in a new tab: **Dozzle (Logs)**, the
**Network Dashboard**, the **Traefik Dashboard** (only while Traefik is the proxy) and the **System
Dashboard**. A stopped one is greyed out; start it on the Plugins page.

A button's colour tells what it does: blue saves, green starts or creates (▶ turns an
instance or a plugin on), red stops (■), amber applies a change to something that is
running, a red outline deletes data, and grey only looks, cancels or moves on. Instance
names are shown in brown italics.

### The token / login flow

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
  `chemOrc gui`. It is deliberately **not** written to `chem_orc.log` (the log shows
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

### Remote access over SSH

If you're running chemOrc on a remote server, start it headlessly there and connect
from your local machine over an SSH tunnel rather than exposing the dashboard
directly to the network:

```bash
# on the remote server
./chemOrc gui headless

# on your local machine (the exact command, including the token, is printed by the line above)
./chemOrc gui connect <server-name-or-ssh-alias> --ssh-user <user>
```

The command `gui headless` prints names this host by its (fully qualified, where it can be
resolved) host name, not by an IP address, because the first address of a machine behind a jump
host is often one the client cannot reach. Use whatever name or SSH alias reaches the server from
your machine. `gui connect` needs no installation of its own: it makes no identity key, asks no
telemetry question and doesn't need Docker on the client.

`gui connect` opens a local SSH port-forward to the remote dashboard and opens your
local browser to it; closing the client (`Ctrl-C`) closes only the tunnel; the
headless server keeps running for the next client. chemOrc uses your system's `ssh` with its defaults and never chooses
SSH algorithms; for which keys to use see
[Security](security.md#ssh-keys).

The tunnel forwards the dashboard's port only. The remote host's Dozzle, Network Dashboard, System
Dashboard and Traefik dashboard come through it too, because the dashboard serves them on its own
address: the links under **Tools** and on the Plugins page work the same as on the server itself,
also for a tool started after you connected.

---

## 9. Silent (scripted) and debug use

Add `-q`/`--quiet` to run non-interactively (all required information must be
supplied via flags; interactive prompts are skipped and nothing is printed: chemOrc's
messages, errors included, and the output of the Docker commands it runs go only to
`chem_orc.log`, one entry per line; check the exit code and the log):

```bash
./chemOrc -q instance new fresh --name second --address https://eln.example.org --use ../my/docker-compose.yml
./chemOrc -q instance backup snapshot
```

Confirmations in quiet mode: a command never quietly does nothing and still reports
success. Where the command line already says what to act on, that counts as the
confirmation (`-q instance backup snapshot` takes one). Where it doesn't, the command fails with a non-zero exit and the reason in
the log, naming the flag to add: `instance backup prune` and `system maintain cleanup` need
`--force` to delete anything in quiet mode, `instance backup restore` needs each of its
choices (`--take-name` or `--new-name`, `--move-backups` or `--keep-backups`, and so on),
and `instance new from-backup --scan` needs `--instances` and its answers.

Add `-d`/`--debug` to get a much more detailed log (useful when reporting a problem —
please check the resulting log file for anything sensitive, like usernames, before
sharing it). See [Logs](#logs) below.

Add `--dry-run` to any command to see exactly what container/filesystem operations it
would perform, without actually running them.

### Logs

chemOrc writes one log, `chem_orc.log`, in the folder you run it from; the CLI, the
dashboard and scheduled backups all write to it. Each line is a JSON object, so it can be
searched with `grep` or `jq`. The file is readable by your user only (it can hold host
names, e-mail addresses and paths; tokens and passwords are never written to it).

When the log reaches 5 MiB it is renamed to `chem_orc.log.1.gz` (compressed with gzip) and a
new `chem_orc.log` is started; the older files move up (`.1.gz` becomes `.2.gz`, and so on).
Up to 30 old files are kept, so the log never takes more than about 20 MiB of disk; the
oldest is deleted. Warnings and errors are also written to a small second file,
`chem_orc.warn.log` (rotated at 2 MiB into `chem_orc.warn.log.1.gz` …, 20 kept), which
therefore reaches back much further than the full log: look there first for something that
went wrong weeks ago. `zcat chem_orc.log.1.gz` shows a compressed file.
`.chem_orc.log.lock` is a small helper file that lets several chemOrc processes share the
logs safely. `system maintain uninstall` deletes all of them when you choose not to keep the log.

What is always written: one line at the start of each run with chemOrc's version, the
system, the Docker versions, the work folder, the modes in effect and the command line
(passwords and tokens replaced by `<redacted>`), when an action such as `on`, `upgrade` or `instance backup snapshot`
started and how it ended (with its duration), every Docker command that changes an
instance, configuration changes, warnings and errors, and failed dashboard logins. Every
line says which run wrote it (`run`, `pid`) and from where (`iface`: `cli`, `gui` for the
dashboard, `cron` for scheduled backups), and actions name their `instance`. An error is
written as data: a failed Docker command shows the command, its exit code and the first
20 and last 40 lines of its output under `error` (with "… N lines …" between when
there were more), so the first line of a Ruby trace is kept as well as its end. When the ELN
container is still starting, the users list and the other Rails-based commands say "the ELN
is still starting; try again in a minute" instead.

Cancelling a question (`Ctrl-C` or `Esc` at a selection or a yes/no prompt) is not a failure:
chemOrc says "Cancelled." and stops, with no error line and no entry in `chem_orc.warn.log`.
The exit code is 130, the usual one after `Ctrl-C`, so a script can tell it from a failure (1);
choosing `exit` in a menu, or the end of the input, exits with 0.

`--debug` adds two more levels: `debug` (prompts and answers, the queries chemOrc makes)
and `trace` (every dashboard request, progress and status polling). Trace lines are noisy,
so they are removed from a file when it is rotated: the current `chem_orc.log` has them,
`chem_orc.log.1.gz` and older don't.

**Reading the log without `jq`.** `chemOrc system check log` prints the log as readable lines (time,
level, message and the key fields) and takes filters, all of which must match:

| Flag | Shows |
| --- | --- |
| `--run <id>` | the lines of one run (the first part of a reference) |
| `--op <id>` | the lines of one operation and those inside it; a whole reference `1a2b3c4d/5e6f7a` works too |
| `--instance <name>` | the lines about one instance |
| `--level <level>` | this level and above (`trace`, `debug`, `info`, `warn`, `error`) |
| `--since <when>` | newer lines: `90m`, `2h`, `3d`, or a time such as `2026-12-08 14:30` |
| `--json` | the lines as they were written, for `jq` and scripts |

For example `chemOrc system check log --level warn --since 7d`, or `chemOrc system check log --op
1a2b3c4d/5e6f7a` for the reference of a failed command (the dashboard's Logs page has the same
filter in its **Error reference** field). It reads the rotated, compressed files
too, and the warn file where it reaches back further than the full log. When nothing matches it
says "No log lines match." It only reads files, so it works when chemOrc cannot start normally:
without Docker, with a broken `chem_orc.yml`, or while the dashboard runs. Quiet mode prints
nothing, so it refuses there.

**Errors in the dashboard's page.** When the page itself fails (an uncaught error, a call to the
server that got an error or no answer) it tells the server, which writes a line with
`iface` `dashboard` into the log: a warning for a 4xx answer, an error otherwise. A failed call
carries the server's reference (`ref`), which finds the server's own lines for it:
`chemOrc system check log --run <run> --op <req>`. The reports are limited (a page stuck in an error
loop writes at most a few per minute), cut to a fixed size and cleaned of secrets and query
strings. Nothing leaves your machine.

Quiet runs (`-q`) print nothing: everything they report, errors included, is in the log.

**Asking for help**: see [When something goes wrong](#when-something-goes-wrong) below.

### When something goes wrong

**The reference.** A command that fails ends with a line like

```
`chemOrc on` failed (reference 1a2b3c4d/5e6f7a); details in chem_orc.log
```

The reference names the run (`1a2b3c4d`) and the operation that failed (`5e6f7a`). Quote it
when you ask for help. Every line the operation wrote carries it, so it finds them:
`grep 5e6f7a chem_orc.log`, or `jq 'select(.op == "5e6f7a" or .parent_op == "5e6f7a")'
chem_orc.log`; `grep 1a2b3c4d chem_orc.log` shows the whole run. The dashboard shows the
reference of a failed request after its error message; click it (or press Enter on it) to open
the Logs page on that reference, with its lines loaded. A quiet run (`-q`) prints nothing,
not even this line: look for `"level":"error"` in the log.

**Scheduled jobs.** Snapshots, archives and pruning that cron runs log one line each when
they end (`"job"`, `"result"`, `"ref"`). When one fails, the next time you run chemOrc
(not quietly), or open the dashboard, it tells you which job of which instance failed, when,
why and its reference, once. A later successful run of the same job forgets the failure.

**The support bundle.** Run

```bash
./chemOrc system maintain support-bundle
```

The dashboard's *Instance → Installation → Support Bundle* downloads the same archive (the checkbox is `--with-pii`).

It writes `support-bundle-<time>.tar.gz` in the current folder (`--output` names another
file; an existing file is never overwritten), readable by you only. It holds:

- `chem_orc.log`, `chem_orc.warn.log` and their rotated files (the compressed ones are
  added decompressed);
- `chem_orc.yml`;
- for each instance, its three compose files and what `docker compose config` makes of
  them, and the last 500 lines of each container's log;
- `docker version`, `docker info`, and the containers, networks and volumes of this
  installation;
- the free disk space in the work folder and the backups folder;
- for the reverse proxy, Dozzle and any other of chemOrc's plug-ins: its compose and
  configuration files (never its keys or certificates) and the last 500 lines of each of its
  containers' logs;
- `README.txt`, which lists all of this and whatever could not be collected.

The ELN's own log files are left out: they hold your users' personal data. When we ask for
them, add `--with-pii`:

```bash
./chemOrc system maintain support-bundle --with-pii
```

It adds the last 5000 lines of each of the ELN's log files (secrets still removed), names the
file `support-bundle-with-pii-<time>.tar.gz` and says so in its `README.txt`. Share such a
bundle only as your data-protection rules allow, and delete it when it is no longer needed.

Passwords, tokens and keys are replaced by `<redacted>`; the ELN's own log files, which can
hold your users' data, are left out. Host names, e-mail addresses and folder names stay:
look through the bundle before you share it.

**More detail.** Run the failing command again with `--debug`: the log then also has the
`debug` and `trace` lines (prompts, queries, the output of every Docker command, every
dashboard request). They are removed when the file rotates, so make the bundle soon after.

**Where the log lives.** `chem_orc.log` is in the work folder, the folder you run chemOrc
from; at 5 MiB it becomes `chem_orc.log.1.gz` and the older files move up, 30 are kept (see
[Logs](#logs)). To pick out the errors: `jq 'select(.level == "error")' chem_orc.log`.

---

## 10. Compatibility with Chemotion ELN

| ELN version | Notes |
| --- | --- |
| 4.0.2 | Current and recommended; new instances and `instance upgrade` use it by default |
| other 4.x | Managed; upgrade to 4.0.2 when you can |
| below 4.0 | Not managed: such an instance can only be upgraded to 4.0.2 |

chemOrc installs and manages **ELN 4 and newer only**. An instance on an older ELN (for
example one carried over from chemCLI 0.2) can only be upgraded (`instance upgrade`), turned
off, backed up (`instance backup snapshot`, `instance backup archive`, `instance backup list`), have its logs read,
be listed or removed. Every other command refuses with that advice; the dashboard shows an
"Upgrade required" notice and offers only those actions, and the API answers other requests
on it with `412` (`"status": "upgrade-required"`). chemOrc names such instances on every run
and right after migrating a chemCLI 0.2 folder. An instance whose ELN version can't be read
from its image tag (a custom image) is not refused.

There is **no way back to ELN 3 through chemOrc**: snapshots of an ELN 3.x instance can't be
restored, rolled back or duplicated, since that would create an ELN 3 instance. Take a
snapshot before upgrading — `instance upgrade` does: interactively with "all actions", and in
quiet mode always, once the instance is off (`--no-backup` skips it; a failed snapshot stops
the upgrade before anything changes) — and keep it: it stays in the instance's `backup/` folder and can be
restored by hand or with chemCLI 0.2 if an upgrade ever has to be undone.

Upgrading a very old (v1.x/pre-chemOrc) installation may require manual steps beyond
what `instance upgrade` covers — see the [helpdesk](https://chemotion.net/helpdesk) if
in doubt before upgrading a production instance.

---

## 11. Full command reference

Every command's complete flag list, generated directly from the tool via Cobra's own
documentation generator, lives in [`docs/cli/`](cli/README.md), starting at
[`chemOrc`](cli/chemOrc.md).
