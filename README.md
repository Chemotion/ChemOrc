# ChemOrc

[![DOI](https://zenodo.org/badge/DOI/10.5281/zenodo.10559380.svg)](https://doi.org/10.5281/zenodo.10559380)

ChemOrc installs, runs, backs up and upgrades [Chemotion ELN](https://chemotion.net) instances,
one or several, on your own computer or server. Most people use its **web dashboard**: one
command starts it, and everything else happens in your browser. The same work can be done on
the command line too, for terminals and scripts.

The full documentation (user guide, command reference, security, telemetry and more) is at
**[chemotion.github.io/ChemOrc](https://chemotion.github.io/ChemOrc/)**.

![The chemOrc dashboard: an instance with its status, health, newest backups and services](https://raw.githubusercontent.com/Chemotion/chemOrc/main/docs/images/dashboard-instance.png)

## Get started

You need [Docker](#requirements) and the chemOrc program for your platform, from the
[GitHub Releases page](https://github.com/Chemotion/ChemOrc/releases). chemOrc is a single file:
there is nothing to install.

1. Make a new, empty folder for chemOrc, ideally on the drive with the most free space, and put
   the downloaded file in it. On Linux, make it executable (`chmod u+x chemOrc`); on macOS
   the file has another name, see [the table under Requirements](#requirements).
2. In that folder, start the dashboard:

   ```bash
   ./chemOrc gui          # Windows: .\chemOrc.exe gui
   ```

   Your browser opens on the dashboard, signed in.
3. **Getting started** offers a few optional extras, each explained and skippable: a history of
   chemOrc's settings files, a reverse proxy with HTTPS, and web pages that show how the computer,
   the ELN and its visitors are doing. Then press **Create your first instance**. When it is
   ready, the ELN answers at `http://localhost:4000`.

![Getting started: the optional steps before the first instance](https://raw.githubusercontent.com/Chemotion/chemOrc/main/docs/images/dashboard-getting-started.png)

Keep using the same folder: everything chemOrc makes (instances, backups, logs, its
configuration file `chem_orc.yml`) lives there.

### On a server without a screen

Start the dashboard on the server without a browser, and reach it from your own computer over
SSH. No port is opened to the network:

```bash
./chemOrc gui headless                              # on the server
./chemOrc gui connect <server or ssh alias> --ssh-user <user>   # on your computer
```

`gui headless` prints the exact `gui connect` line to use. `gui connect` needs only `ssh` on your
computer, not Docker; it opens a tunnel and your browser. See
[Remote access over SSH](https://github.com/Chemotion/chemOrc/blob/main/docs/user-guide.md#remote-access-over-ssh).

### Good to know

- The dashboard listens on `127.0.0.1:24366`, this computer only. You sign in with a token of four
  short words that `gui` prints; the browser gets it by itself and keeps a cookie.
- **Logout** stops the dashboard. A dashboard started with `gui` also stops after 5 idle minutes;
  run `./chemOrc gui` again for a new session.
- While the dashboard runs, make changes there: commands that change chemOrc's configuration
  refuse to run beside it and say so.
- **Always use HTTPS** as soon as anyone else uses the ELN: give the instance its own address and
  set up the reverse proxy (Plugins page). `http://localhost` is only for trying Chemotion out on
  your own computer.

## What the dashboard does

- **Instance**: status, services and the ELN's configuration files; one list of every
  operation (start, stop, upgrade, patches, address, duplicate, restore, reset, remove), each with
  an explanation of what it does and how to undo it; **Backups**: snapshots, archives (also in a
  bucket or on another server), encryption and schedules.
- **Users**: create, edit, unlock, reset two-factor sign-in, delete; statistics.
- **Logs**: each service's log, live, and chemOrc's own log, searchable by error reference.
- **Consoles**: a shell, the Rails console and `psql` in the running instance.
- **Workspace File Explorer**: chemOrc's folder; view, edit, upload and download files.
- **Plugins**: the reverse proxy (nginx, Traefik or Apache, with Let's Encrypt, Shibboleth or
  OpenID Connect sign-in), Dozzle for logs, the Network Dashboard (who visits), the System
  Dashboard (how busy the computer is), and parcels for machines without internet access.
- **Advanced**: the history of chemOrc's files, and the cleanup of things no longer used.

![Plugins: reverse proxy, log viewer, Network and System Dashboards](https://raw.githubusercontent.com/Chemotion/chemOrc/main/docs/images/dashboard-plugins.png)

The full tour is in the **[User Guide](https://github.com/Chemotion/chemOrc/blob/main/docs/user-guide.md#8-the-web-dashboard-chemorc-gui)**.

## Compatibility with Chemotion ELN

| ELN version | Notes                                                                           |
| ----------- | ------------------------------------------------------------------------------- |
| 4.0.2       | Current and recommended; new instances and `instance upgrade` use it by default |
| other 4.x   | Managed; upgrade to 4.0.2 when you can                                          |
| below 4.0   | Not managed: such an instance can only be upgraded to 4.0.2                     |

chemOrc installs and manages **ELN 4 and newer only**. An instance on an older ELN (for
example one carried over from chemCLI 0.2) can only be upgraded, turned off, backed up,
listed or removed; every other command, and the dashboard, says so and points at
`instance upgrade`. Snapshots of ELN 3.x can't be restored, rolled back or duplicated with
chemOrc either: there is no way back to ELN 3 through chemOrc. `instance upgrade` takes a
snapshot first (interactively with "all actions", and always in quiet mode unless you pass
`--no-backup`); keep it.

Upgrading a very old (v1.x/pre-chemOrc) installation may require manual steps beyond
what `instance upgrade` covers — see the [helpdesk](https://chemotion.net/helpdesk) if in
doubt before upgrading a production instance.

**Upgrading from ELN 3.x to 4.x breaks REST API clients.** Scripts and tools built on
[ChemotionApi](https://github.com/Chemotion/ChemotionApi) 31x (312, 314), the releases for
ELN 3.x, refuse ELN 4 servers. They stop working until they move to ChemotionApi 40x (401,
402), the releases for ELN 4.0. Check your integrations before upgrading. `instance upgrade` and the GUI
show this warning when an upgrade crosses into 4.x.

## Requirements

The only prerequisite is [Docker Engine](https://docs.docker.com/engine/install/) (Linux)
or [Docker Desktop](https://docs.docker.com/desktop/) (Windows/macOS), including the
`docker compose` plugin (not the legacy standalone `docker-compose`). The effective
requirement is Docker Compose 2.24 or newer (bundled with Docker Desktop releases from early 2024 on,
on Windows/macOS); chemOrc checks it at startup. It also checks the Docker Engine is at
least 28.3.3: older Engines can let other computers reach ports that should only be open on
the server itself (CVE-2025-54388).

The [GitHub Releases page](https://github.com/Chemotion/ChemOrc/releases) has the program for:

- Linux, amd64
- Windows, amd64
- macOS, apple-silicon
- macOS, amd64

These binary builds are statically linked and don't rely on host system libraries. If
one still doesn't work on your system, please [open an issue](https://github.com/Chemotion/ChemOrc/issues).

| OS                                   | Make it executable          | Run it              |
| ------------------------------------ | --------------------------- | ------------------- |
| Linux (incl. WSL)                    | `chmod u+x chemOrc`         | `./chemOrc`         |
| Windows (PowerShell 7 recommended)\* | (nothing to do)             | `.\chemOrc.exe`     |
| macOS (Intel)                        | `chmod u+x chemOrc.amd.osx` | `./chemOrc.amd.osx` |
| macOS (Apple Silicon)                | `chmod u+x chemOrc.arm.osx` | `./chemOrc.arm.osx` |

\*It's recommended to use [PowerShell 7](https://learn.microsoft.com/en-us/powershell/scripting/install/installing-powershell)
rather than the natively bundled Windows PowerShell; `pwsh` needs to be on your `$PATH`.

> On macOS, if a security pop-up blocks the first run, allow the executable under
> **System Preferences → Security & Privacy**.

Everything chemOrc does happens inside the folder where you run it from (instances,
backups, logs, its configuration file) — run it from the same folder every time, and
make sure the account running it has full read/write permission there. If possible,
don't rename the executable or rename/remove files and folders it created; manual
changes can break chemOrc's ability to understand how things are laid out.

## The command line

Everything the dashboard does, the command line does too. For step-by-step usage, see the
**[User Guide](https://github.com/Chemotion/chemOrc/blob/main/docs/user-guide.md)**; for every command and flag, **[docs/cli/](https://github.com/Chemotion/chemOrc/blob/main/docs/cli/README.md)**.
If you're developing chemOrc itself, start at the **[Developer Guide](https://github.com/Chemotion/chemOrc/blob/main/docs/developer-guide.md)**; the reasons behind it are in
**[Design decisions](https://github.com/Chemotion/chemOrc/blob/main/docs/design-decisions.md)**.
What chemOrc encrypts, with which algorithms (hybrid post-quantum where possible), and
advice on SSH keys: **[Security](https://github.com/Chemotion/chemOrc/blob/main/docs/security.md)**.

### Concept

The commands follow a consistent layout:

```text
general: cli-executable  <branch>  <group>  <command>  <flags>
         └─────┬──────┘  └──┬───┘  └──┬──┘  └───┬───┘  └──┬──┘
example:    chemOrc      instance  backup    prune    --force
```

What acts on the chosen instance is under `instance`, what acts on the whole
installation under `system`; `on`, `off`, `restart`, `switch` and `gui` are at the top.
Every group also works as an interactive menu — running `chemOrc`, `chemOrc instance`,
`chemOrc system`, or a group such as `chemOrc instance backup` with no further arguments
shows the actions available for the current state. Every menu action is a real
subcommand; flags only supply input in scripted mode (`-q`). The items are coloured by what
they do (blue looks, green upgrades, yellow changes, red needs attention);
`--accessible` adds markers (`--`, `++`, `??`, `!!`), a colour-blind-safe palette and plain
prompts, and turns on by itself on a terminal without colour (see the
[user guide](https://github.com/Chemotion/chemOrc/blob/main/docs/user-guide.md#menu-colours-and---accessible)).

### Features

- **Instance lifecycle**: `on`/`off`/`restart`, `instance new fresh`, `system instances`, `switch`, `instance maintain remove`,
  multiple instances per host, `instance new duplicate local` (snapshot-based cloning on
  the same host) and `instance new duplicate remote <host>` (the same, but shipped to
  *another* chemOrc host over SSH), `instance backup restore` (restore by replacement:
  a new instance takes over, the old one is kept, retired),
  `instance maintain files in|out` (move files between the host and an
  instance folder).
- **Upgrades, patches, resets**: `instance upgrade` (with a `--pull-only` staging step),
  `instance settings patch` to apply fixes to the ELN code with the image's own `chemotion patch`
  (ELN 4.x), `instance maintain reset` to re-create the ELN's code (the app volume) from its image
  (the data stays).
- **Backups, restores, archives**: `instance backup snapshot` (with
  automatic KEEP/PRUNE retention tagging shown by `instance backup list` and applied by
  `instance backup prune`, and optional scheduling via `instance backup schedule`),
  `instance backup restore`, and an incremental restic-based `instance backup archive`
  for longer-term retention, also in a bucket or on another server
  (`instance settings archives`). `instance check backups` reads a backup through,
  `instance backup encryption` encrypts snapshots, and `instance new from-backup --scan`
  rebuilds a lost machine from its backups.
- **Users**: `instance users create|list|update|describe|unlock|delete`.
- **Modular services**: enable/disable optional ELN services (`ketchersvc`, `spectra`,
  `converter`, `indigo_service`, ...) per instance via `instance settings services`. NMRium (an
  interactive NMR viewer) is built into ELN 4 and needs no setup.
- **Reverse proxy & log viewer**: `system plugins proxy` configures Nginx, Traefik, or
  Apache in front of your instance(s) — with self-signed/Let's Encrypt/custom SSL,
  and (Apache only) Shibboleth SSO ([docs/shibboleth.md](https://github.com/Chemotion/chemOrc/blob/main/docs/shibboleth.md)). `system plugins dozzle` configures a container log
  viewer, `system plugins goaccess` the Network Dashboard (who visits, with GoAccess), and
  `system plugins glances` the System Dashboard (how busy the machine is, with Glances). Sites with their own proxy: [docs/own-reverse-proxy.md](https://github.com/Chemotion/chemOrc/blob/main/docs/own-reverse-proxy.md).
- **Maintenance**: `system maintain cleanup` (removes stale Docker resources left behind by
  chemOrc, and offers unused Chemotion images), `system maintain update` (self-update, checked automatically every 24h),
  `system maintain support-bundle` (one archive for whoever helps you, secrets removed),
  `system maintain uninstall`.
- **Air-gapped machines**: `system maintain parcel` carries the images an instance needs to a
  machine without internet access: [docs/airgapped.md](https://github.com/Chemotion/chemOrc/blob/main/docs/airgapped.md).
- **Workspace file explorer**: `system maintain files list|view|edit` to browse and interactively
  edit configuration and log files in chemOrc's folder.
- **Consoles**: `instance maintain console shell|rails|psql` for interactive shells directly in
  the terminal, or (in the dashboard) a full xterm.js terminal over WebSockets.
- **Telemetry (opt-in)**: with your consent chemOrc reports once a month how many instances
  run, their ELN versions, their addresses and how many users were active; off by default, never sent from an
  air-gapped installation, and `system telemetry preview` shows exactly what would be sent.
  See [docs/privacy-telemetry.md](https://github.com/Chemotion/chemOrc/blob/main/docs/privacy-telemetry.md).
- **Scriptable**: every command works non-interactively with `-q`/`--quiet` given all
  required flags, and `--dry-run` shows what would be done without doing it.

### First run

Run the executable with no arguments and follow the prompts:

```bash
./chemOrc
```

Before your first instance, it offers the same optional steps as the dashboard's *Getting
started* (see the [user guide](https://github.com/Chemotion/chemOrc/blob/main/docs/user-guide.md#before-your-first-instance-the-onboarding)).
Then, with no instances yet, it offers **install**, equivalent to running directly:

```bash
./chemOrc instance new fresh --name prod --address http://localhost --use embedded
```

- `--use embedded` uses the Chemotion ELN Docker Compose template bundled inside the
  chemOrc binary; you can point it at a local file path or URL instead.
- The first instance gets port 4000 by default and becomes the initially `selected`
  instance; each subsequent instance is assigned the next free port automatically
  unless you specify one in `--address`.
- Instance names must be lowercase and cannot contain periods (`.`).
- The first successful run also creates `chem_orc.yml` in the working directory — the
  only record chemOrc keeps of what instances exist.

> **Do not delete or hand-edit `chem_orc.yml`.** Removing it makes chemOrc behave as if
> nothing was ever installed (your Docker volumes and instance folders are untouched,
> but chemOrc loses track of them).

Once you have more than one instance, most commands act on the **selected** one —
switch it with `./chemOrc switch <name>`, or override it for a single command
with `-i/--selected-instance <name>` (e.g. `./chemOrc instance check status -i my-other-instance`).

### Backing up an instance

```bash
./chemOrc -q instance backup snapshot     # full snapshot of the selected instance: database, data, its folder and settings
./chemOrc instance backup list          # list snapshots with KEEP/PRUNE retention tags
```

Backups live in the instance's folder (`instances/<internal-name>/backup` and `archive`).
`--db-only` takes just the database, for manual use; `--all-instances` backs up every
instance. `instance backup restore` never overwrites an instance: a new one is made from the
snapshot and takes over its address (and, if you agree, its name, backups and schedules);
the old one is kept, off, as `retired-<name>-<YYYYMMDD>`, and any failure undoes everything. See the [User Guide](https://github.com/Chemotion/chemOrc/blob/main/docs/user-guide.md#5-backups-restores-and-archives)
for the full retention policy and cron scheduling via `instance backup schedule`.

### Upgrading an instance

```bash
./chemOrc instance upgrade --pull-only   # pull the new image ahead of a scheduled downtime, without upgrading yet
./chemOrc instance upgrade               # back up, then upgrade, the selected (stopped) instance
```

An instance must be stopped (`off`) before it can be upgraded or reset. chemOrc warns
at startup if a newer, compatible ELN release is available for any configured
instance, and checks for a newer release of *itself* once every 24 hours (disable with
`./chemOrc system maintain update --disable-autocheck`).

### Uninstalling

```bash
./chemOrc system maintain uninstall
```

> This is destructive: it stops and removes every configured instance (containers,
> volumes, and instance folder) before deleting `chem_orc.yml` itself. Your backups are kept,
> in `instances/<internal-name>.removed-<YYYYMMDD-HHMMSS>/`. It runs only interactively, in a terminal,
> and asks you to type a confirmation first; scripts can't run it.

### Advanced usage

Use `--help` on any command or subcommand to see its full flag list — see
[docs/cli/](https://github.com/Chemotion/chemOrc/blob/main/docs/cli/README.md) for the generated reference of all of them.

`instance new from-backup` creates a **new** instance while restoring data from a previous
backup into it — useful for moving a non-chemOrc-managed installation onto chemOrc, or
recovering onto a fresh machine:

```bash
./chemOrc instance new from-backup --name recovered --data /path/to/backup.data.tar.gz --db /path/to/backup.sql.gz --address https://eln.example.org --use embedded
```

### Silent (scripted) and debug use

Add `-q`/`--quiet` to run non-interactively — all required information must be
supplied via flags, interactive prompts are skipped, and nothing is printed: check the
exit code and `chem_orc.log`:

```bash
./chemOrc -q instance new fresh --name second --address https://eln.example.org --use ../my/docker-compose.yml
./chemOrc -q instance backup snapshot
```

Add `-d`/`--debug` for a much more detailed log (useful when reporting a problem —
please check the resulting log file for anything sensitive, like usernames, before
sharing it). Add `--dry-run` to see exactly what container/filesystem operations a
command would perform, without running them.

## Acknowledgments

This project has been funded by the **[DFG](https://www.dfg.de/)**.

![DFG Logo](https://raw.githubusercontent.com/Chemotion/chemOrc/main/docs/images/dfg-logo.png)

Funded by the [Deutsche Forschungsgemeinschaft (DFG, German Research Foundation)](https://www.dfg.de/) under the [National Research Data Infrastructure – NFDI4Chem](https://nfdi4chem.de/) project – Projektnummer **441958208** – since 2020.
