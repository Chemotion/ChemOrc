# CHANGELOG of Chemotion CLI tool

## Version 3.0

chemCLI is now **chemOrc**. It does what chemCLI 0.2 did, has a web dashboard, and adds scheduled
and encrypted backups, restores that can be undone, and a reverse proxy with HTTPS. This section
compares it with chemCLI 0.2.33, the last release before it. The
[documentation](docs/index.md) explains each part, and [docs/cli](docs/cli/README.md) lists every
command and flag.

> **3.0 follows 0.2 directly: there is no version 1 and no version 2.** chemCLI 0.2 was stable and in
> use for years, and a release called 2.0 would be easy to confuse with it.

### Before you update from chemCLI 0.2

- **Put `chemOrc` into your chemCLI folder and run it there.** It shows what it found and what it
  will do, stops the instances, archives every file it changes
  (`migration-from-chemCLI-<date>.tar.gz`) and converts the folder in one step, which is undone
  completely if anything fails. Instance folders and data volumes stay where they are. Changes you
  made by hand to chemCLI's compose files are kept; what can't be carried over is named. This needs
  your confirmation, so it does not run with `-q`. A chemCLI 0.1 folder must be converted with
  chemCLI 0.2.33 first.
- **chemOrc manages ELN 4 and newer only.** An instance on an older ELN can still be upgraded,
  turned off, backed up, listed and removed; everything else asks for `instance upgrade` first.
  There is no way back to ELN 3 through chemOrc: keep the snapshot that the upgrade takes.
- **chemOrc restores snapshots of the ELN versions it knows.** One of a newer ELN is refused with the
  advice to update chemOrc first, so that nothing the newer ELN needs gets lost.
- **Scripts made for ELN 3's REST API stop working with ELN 4.** Those built on ChemotionApi 31x need
  ChemotionApi 40x. Check your integrations before you upgrade.
- **You need Docker Engine 28.3.3 and Docker Compose 2.24, or newer.** Older Engines can open ports
  to the network that should be reachable from the server only (CVE-2025-54388). chemOrc checks
  both when it starts.
- **Commands have moved.** Update your scripts and scheduled jobs:

  | chemCLI 0.2 | chemOrc 3.0 |
  | --- | --- |
  | `chemCLI instance new` | `instance new fresh` |
  | `chemCLI instance restore` | `instance new from-backup` (a new instance), `instance backup restore` (replaces one) |
  | `chemCLI instance backup` (`--db`) | `instance backup snapshot` (`--db-only`); `--data` is gone |
  | `chemCLI instance list` | `system instances` |
  | `chemCLI instance switch` | `switch` |
  | `chemCLI instance stat`, `chemCLI instance ping` | `instance check status` |
  | `chemCLI instance log` | `instance check logs` |
  | `chemCLI instance console` | `instance maintain console` |
  | `chemCLI instance user` | `instance users` |
  | `chemCLI instance remove`, `chemCLI instance reset` | `instance maintain remove`, `instance maintain reset` |
  | `chemCLI advanced info` | `system check info` |
  | `chemCLI advanced update`, `chemCLI advanced uninstall` | `system maintain update`, `system maintain uninstall` |

  `on`, `off`, `restart` and `instance upgrade` are where they were.
- **Files have new names.** `chem_cli.yml` is now `chem_orc.yml` (its version is `"3.0"`),
  `chem_cli.log` is `logs/chem_orc.log` (chemOrc's logs have a folder of their own), and the executable is `chemOrc`. Each instance has three
  compose files: `compose.yml` (the ELN release), `compose.orc.yml` (written by chemOrc) and
  `compose.override.yml` (yours: chemOrc never changes it, and it has the final say).

### Web dashboard

- **`chemOrc gui` opens a dashboard in your browser** that does what the command line does:
  instances, services, settings, upgrades, backups and restores, users, logs, consoles, files and
  plugins. It runs on your computer only (`127.0.0.1`, port 24366), asks for a four-word token, and
  stops when you don't use it for 5 minutes.
- **Running `chemOrc` with no command opens the dashboard** where the computer has a display, and the
  text menu where it has none. `--cli` asks for the text menu instead. chemCLI always showed the menu.
- **It also works for a server without a screen**: run `chemOrc gui headless` there and
  `chemOrc gui connect <server>` on your own computer. The connection goes through SSH.
- **Without SSH, the dashboard can listen on all addresses** (`chemOrc gui --insecure --token <secret>`).
  It is then served unencrypted, needs a token of your own (best through `CHEMORC_SERVER_TOKEN`), and
  warns you when it starts. Prefer `gui connect`.
- **A short onboarding before the first instance**, in the dashboard and on the command line, offers
  the optional parts of chemOrc, each with what it does and what it costs. You can skip every step.
- **One page for all instances** (*All Instances*): the state, containers, active users, optional services and backups
  of every instance in one table that sorts by any column, with what is wrong below its row. On the command line `instance check status --all` says the same.
- **It shows what a long action is doing**, runs one change at a time, and asks you to type the
  instance's name before it removes an instance or resets its ELN's code.
- **The dashboard's REST API** is open to your own tools, with the same sign-in.

### Instances and the ELN

- **An upgrade takes a full snapshot first**, also with `-q`, where chemCLI took no backup
  (`--no-backup` skips it). If the upgrade fails, `instance backup restore` brings the old state back.
  Preparing first and upgrading later, which keeps the downtime short, now also works in scripts
  (`--prepare`, `--upgrade-only`).
- **chemOrc installs the ELN versions it was made for.** The compose file of ELN 4.0.2 is built in,
  so only the images are downloaded. When a newer ELN is out, chemOrc asks you to update chemOrc first.
  A compose file of your own still works (`--use`).
- **A long database migration is not taken for a failed start.** chemCLI gave up after two minutes at
  most; chemOrc says what the ELN is doing, and waits.
- **A new instance can choose its port and its optional services** (`instance new fresh --port`,
  `--skip-service`), and starts when its images are there (`--no-start` leaves it off). The dashboard's
  *New instance* is a short guided form: it downloads the images in the background, showing the progress,
  offers *Retry* when that fails, and starts the instance only when you press *Start*.
- **A new instance can have your own ELN admin account** from the start, instead of the default one whose
  password is publicly known (`--admin-email` and the flags beside it, or *Admin account* in the form). It can
  also be kept out of the reverse proxy (`--no-proxy`).
- **Duplicate an instance** on the same computer, or onto another server over SSH
  (`instance new duplicate local`, `instance new duplicate remote`).
- **Services can be turned off** when you don't need them, and one service can move to another version
  and back without an ELN upgrade (`instance settings services`). The ELN can also get a service from another
  server, which chemOrc asks first whether it works (`instance settings services address`). It gives these
  addresses the form the ELN needs, also those it takes over from chemCLI. On the dashboard's
  Services page you make several of these changes first and then apply all of them together with one restart,
  or discard them. When an image of your ELN release
  turns out to be broken, an update of chemOrc replaces it.
- **Change an instance's address** with `instance settings address`.
- **Edit the settings files of the ELN's services key by key** (`instance settings config`); an upgrade
  carries your keys over to the new release's files.
- **Set up the ELN's accounts, e-mail and other main settings in plain words** (the form of the
  `.env` in the dashboard, or the questions of `instance settings config set .env`), and **send a test
  e-mail** to see that the mail server accepts the ELN's e-mails (`instance settings config test-mail`).
- **Write the welcome message on the ELN's start page** in the dashboard, with a preview, or with
  `instance settings config set welcome-message.md`. A running ELN shows it at once.
- **Patches for the ELN code** without waiting for a new image (`instance settings patch`): from the
  Chemotion team's list, which chemOrc checks once a day, or your own. Nothing is applied unless you
  ask for it, and a snapshot is taken first. A missing critical patch is announced until you apply it.
- **Copy files into and out of an instance** (#58) with `instance maintain files in` and
  `instance maintain files out`.
- **Fewer privileges and separate networks for the services**, if you want them
  (`instance settings privileges minimal`, `instance settings networks per-link`).
- **User statistics** (#61): `instance users list` shows the days since the last sign-in and the disk
  space of each user; `--inactive <days>` lists those who have not signed in for that long.
- **The ELN's default admin account is easy to secure**: the dashboard's Users page shows a card to
  give it your own e-mail address, name and password, until it is changed.
- **Help a user who lost the phone**: `instance users reset-2fa`, or *Reset 2FA* on the Users page, switches
  that user's two-factor sign-in off, so that it can be set up again.
- **Users by abbreviation**: `instance users describe|update|unlock|delete` take `--user`
  with an email address or an abbreviation (`--email` keeps working), the dashboard and the API
  accept both, and the dashboard's user list can be searched.

### Backups and restores

- **A snapshot holds everything an instance needs** (#25): the database, the data, the instance's
  folder, its settings and its keys, in one set of files in the instance's own `backup` folder. A
  chemCLI backup held the database and the data only. A snapshot is checked when it is made, and
  `--all-instances` backs up every instance.
- **Dates in file and folder names have four-digit years** (`20261215-152640`, YYYYMMDD-HHMMSS):
  snapshots, parcels, support bundles and what is moved aside; a retired instance is called
  `retired-<name>-20261215`. chemCLI's backups (`backup-261215-152640`) are still read.
- **Put a backup in the place of an instance** with `instance backup restore`. As with chemCLI, the
  backup goes into a new instance and nothing is overwritten. New is that this instance takes over the
  address and, if you agree, the name, the backups and the schedules of the old one, which is kept,
  turned off. If anything fails, everything is undone.
- **Users keep two-factor sign-in after a restore.** The ELN encrypts each user's two-factor secret
  with a key of the instance. A chemCLI backup does not contain that key: the restored instance gets a
  new one, and ELN 4 then switches two-factor sign-in off for everyone. A chemOrc snapshot contains
  the key. Backups made with chemCLI still lack it, so take a snapshot soon after you move to chemOrc.
- **Schedules** for snapshots, archives and pruning (`instance backup schedule`), with cron on Linux
  and macOS and the Task Scheduler on Windows. A job that failed and backups that are overdue are
  reported the next time you run chemOrc.
- **Alerts when a scheduled job fails** (`system plugins alerts`, *Alerts* on the Plugins page): a message by
  e-mail, through a webhook (Slack, Mattermost, Rocket.Chat or a program of your own), or both. A job that keeps
  failing is told about once a day, and when it works again that is told too. The e-mail settings of an ELN can be
  taken over. Off until you set it up. See
  [docs/computer/alerts.md](docs/computer/alerts.md).
- **Pruning by age** (`instance backup prune`): by default all of the last 7 days, 2 per week up to 30
  days, and one per month for 12 months. The newest backup is always kept.
- **Archives** (`instance backup archive`): incremental and always encrypted, made with restic.
- **Backups at a remote place** (`instance settings backups snapshots`, `instance settings backups
  archives`): snapshots and archives can each be kept on this computer, in a bucket (S3, Azure,
  Google, Backblaze B2, Swift) or on an SFTP or restic REST server, or in both places. One schedule
  per kind makes the backup and sends it to the remote place in the same run; a backup that could not
  be sent goes with the next run, and is not pruned on this computer until it has arrived. Each place
  is pruned on its own schedule with its own retention, the lists say where each backup is, and a
  backup there is listed, pruned and restored from there (`--remote` of `instance backup list`,
  `prune` and `restore`). The form for a bucket labels each field in the provider's words and explains
  it.
- **Choose the folder for the backups on this computer** (`instance settings backups snapshots
  folder`, `instance settings backups archives folder`): another disk or a mounted network folder,
  for snapshots and archives each. chemOrc checks that the ELN can write there, moves the existing
  backups after saying how much it moves, and never deletes a chosen folder when an instance is
  removed or chemOrc is uninstalled. A chemCLI site that kept its backups elsewhere keeps that folder.
- **Encrypted snapshots**, if you want them (`instance backup encryption on`). **An encrypted backup
  can only be restored with its key. If the key is lost, the backup is lost, and nobody can recover
  it**: keep a copy of the key apart from the backups.
- **One credentials file opens the backups**: `chem_orc.credentials` in the chemOrc folder holds the
  remote places with their logins, the archive passwords and the backup keys, and nothing else keeps
  them. **Keep a copy of it apart from the backups**: without it the remote places, the archives and
  the encrypted snapshots cannot be opened. Whenever it changes, chemOrc says so and offers a copy: the
  dashboard with a notice and a download, the command line with `system maintain credentials
  copy`.
- **Check a backup without restoring it**: `instance check backups`.
- **Rebuild a lost machine from its backups** (#47): `instance new from-backup --scan <folder>`, or
  `--archive-location` and `--snapshot-location` for backups in a bucket or on a server, with your copy
  of `chem_orc.credentials` (`--credentials-file`). The dashboard does the same: *Recover Instances* on the
  Getting started page, *Recover a Whole Site…* on the Backups page.
- **Interrupting is safe**: Ctrl+C during a restore, duplication, upgrade or removal makes chemOrc undo
  or finish what it began, and then stop.
- **Free disk space is checked** before a snapshot, an archive, an upgrade or the loading of a parcel.

### Plugins

- **A reverse proxy with HTTPS** (`system plugins proxy`): nginx, Traefik or Apache, with certificates
  from Let's Encrypt, your own or self-signed ones, and sign-in through Shibboleth with Apache. It
  follows your instances as you add, change and remove them. The instances' own ports are then
  closed to other computers. Until there is an instance, the proxy shows a page that says to create one.
  chemOrc checks your own certificate before it uses it, and warns you
  60 days before it ends and when Let's Encrypt fails to renew one. [docs/computer/shibboleth.md](docs/computer/shibboleth.md) explains the
  sign-in with your institution's account; if you have a proxy already, see
  [docs/computer/own-reverse-proxy.md](docs/computer/own-reverse-proxy.md).
- **Containers of your own behind chemOrc's Traefik**: Traefik routes them by their labels while
  chemOrc manages it. `system plugins proxy status` and the *Plugins* page name the network and the
  label they need; before Traefik stops or goes, chemOrc names them and asks you to confirm.
- **Changing or removing the proxy**: chemOrc changes it from nginx to Traefik or Apache;
  `system plugins proxy remove` takes it away (its folder is kept aside), which is also the way from
  Traefik or Apache to another type. From nginx to Traefik, valid Let's Encrypt certificates move along. When the
  proxy doesn't start with changed settings, chemOrc starts it with the former ones again and says why.
- **A page that says why the ELN is not there** (switched off, starting, under maintenance, or not
  reachable) instead of the proxy's error page. It reloads until the ELN is back. While no instance
  is routed, and for an address that no instance has, the proxy shows a small page that says to create
  an ELN instance.
- **A guided Shibboleth setup** (*Set up Shibboleth sign-in* on the *Plugins* page, and
  `system plugins sign-in shibboleth`) is a checklist that shows from facts how far you are. It works with
  chemOrc's own Apache and with one your institution runs, for which it makes the files. It checks
  your IdP's metadata before it uses it, gives the values and the e-mail for the IdP's administrators,
  switches the ELN's button on, and runs the checks. It stays right while you wait days for the IdP.
- **A guided OpenID Connect setup** (*Set up OpenID Connect sign-in* on the *Plugins* page, and
  `system plugins sign-in oidc`): people sign in to the ELN with an account at your institution's login
  service, with any reverse proxy. [The guide](docs/computer/oidc.md) says what to ask the provider for.
- **Dozzle** (`system plugins dozzle`) shows the logs of all containers, and chemOrc's own.
- **The Network Dashboard** (`system plugins goaccess`) shows who visits your instances.
- **The System Dashboard** (`system plugins glances`) shows how busy the computer is.
- Dozzle, both dashboards and Traefik's own open from chemOrc's dashboard, behind its sign-in, also
  through `gui connect`.

### The installation

- **Find out what went wrong**: an error ends with a reference, and `system check log` or the
  dashboard's Logs page shows the lines that belong to it. `system maintain support-bundle` packs
  what a helper needs into one `.zip` file, with passwords and keys removed. The log is compressed and
  cleared of old files by itself.
- **`instance check status` finds trouble that "Up" hides**: a service that stopped, restarts again and
  again or ran out of memory, background jobs that wait or fail, and a disk that fills up. The
  dashboard shows the same as *Health* on the Instance page.
- **`instance check log-dump`** puts all logs of an instance into one archive, with chemOrc's own (#57).
- **`system check addresses` lists every internet address** that the ELN, its services, users' browsers,
  chemOrc and Docker contact, for a site with a strict firewall. `--test` tries them. The dashboard has it
  on the Advanced page.
- **chemOrc checks an update before it uses it**: the downloaded file must have the size and the SHA-256
  that GitHub publishes for it, or it is not used. The dashboard shows a button *Update chemOrc to x*
  when a newer release is out. See [docs/reference/security.md](docs/reference/security.md#checked-updates).
- **`system check info` says whether Docker starts at boot** (#40): your instances come back after a
  reboot only if it does. It also shows the Docker mode: root, rootless or Docker Desktop. The guide
  recommends Docker's own set-up for Linux, [the group `docker`](docs/reference/security.md#docker-as-root).
- **Clean up** (#45): `system maintain cleanup` removes containers, volumes and networks that this
  installation left behind, and offers Chemotion images nobody uses any more. It never touches those
  of another installation on the same computer.
- **A history of chemOrc's own files**, if you want it (`system history`, needs git): what changed,
  when and by which command, and a way back.
- **Computers without internet access** (Beta): `system maintain parcel` packs the images an instance needs
  into a file you carry over, and `--airgap` keeps chemOrc off the network. See
  [docs/computer/isolated-installations.md](docs/computer/isolated-installations.md).
- **Uninstalling keeps your backups.** chemCLI deleted them together with the instances.

### On the command line

- **Tab completes** commands, flags and the names of your instances: `system completion enable`.
- **On Windows**, chemOrc runs in PowerShell and in cmd: scheduled jobs go to the Task Scheduler
  (each task starts `chemOrc.exe` itself, without a shell in between),
  Tab completion works in PowerShell, and the commands it suggests (`.\chemOrc.exe …`) run when
  pasted.
- **Menu entries are coloured** by what they do: look, upgrade, change, or delete. `--accessible` adds
  signs, colours for colour-blind users, and plain prompts for screen readers.
- **`--dry-run`** shows what a command would do and changes nothing.
- **`-q` prints nothing**, not even Docker's own output: messages and errors are in `logs/chem_orc.log`, and
  the exit code says whether it worked. A command that would need a yes fails and names the flag to add.
- **`-i` is for one command only.** In chemCLI it could also change the selected instance for the
  commands after it; now only `switch` does that.
- **chemOrc runs on Windows 10 or later and on macOS 13 or later.**
- **A download that stands still is cut off** after 30 seconds, instead of waiting without end.

### Security and privacy

- **The files with an instance's keys can be read by their owner only** (on Windows, the work
  folder's permissions decide). chemCLI left `docker-compose.cli.yml` readable by everyone on the
  computer.
- **New instances get stronger keys**; existing ones are not changed.
- **Names, passwords and addresses never pass through a shell**, so they can't run a command.
- **Post-quantum cryptography** where it exists, always together with a classical method: the proxy's
  connections, encrypted snapshots and the installation's own key. See
  [docs/reference/security.md](docs/reference/security.md).
- **Telemetry is off unless you agree** (`system telemetry`): once a month, how many instances you run,
  their ELN versions, addresses, how many users each has in all and how many of them were active, and the
  version and platform of chemOrc.
  No names, e-mail addresses or research data; `system telemetry preview` shows the report. Nothing
  is asked or sent while the receiver doesn't answer. See
  [docs/reference/privacy-telemetry.md](docs/reference/privacy-telemetry.md).
- **A mailing list** for news about the Chemotion ELN, if you want it (`system telemetry register`). The
  address is sent alone and linked to nothing.

## Version 0.2

The main changes are as follows:

- `./chemCLI instance consoles` command that allows you to enter the console of a running instance.
- `./chemCLI instance ping` command that checks if the instance is up, running and available at the specified URL.
- `./chemCLI instance restore` command to restore your data into a new instance of Chemotion ELN.
- `./chemCLI advanced update` command that updates the CLI tool itself. The tool now also checks (once a day) if an update to itself is available and displays a reminder if this is the case.
- `./chemCLI instance new` now uses the latest available `docker-compose.yml` file, not a hard-coded one.
- `./chemCLI instance status` is now merged into `./chemCLI instance stats`.
- Responsive menus: only actions that make sense are displayed e.g. the main menu shows an `off` option if the selected instance is already running.
- `Back` option: It is now possible to go to the menu above using a `back` option. The tool exits once **a task** is completed -- this is an intended feature.
- The tool is (milliseconds) slower to start now precisely because it now checks on the status of the instance on launch.
- Bugfixes
- _Changes that effect the user's files are as follows.:_

> `chemotion-cli.yml` is now called `chem_cli.yml`. `chemotion-cli.log` is called `chem_cli.log`. The executable is called `chemCLI` instead of `chemotion`.

> The second difference is formatting of the `chem_cli.yml` file.

- The global keys that handle state of the tool i.e. `selected`, `quiet` and `debug` have now been moved to `cli_state.selected`, `cli_state.quiet` and `cli_state.debug` respectively.
- The `instances.<instance_name>.address` and `instances.<instance_name>.protocol` keys have been removed. Instead, we have `instances.<instance_name>.accessaddress` which stores the full URL that is used to access the ELN instance.

- We have new keys: `cli_state.version`, `cli_state.version_checked_on`
- With these changes, the version of this YAML file has been changed from `"1.0"` to `"2.0"`.

Therefore, if your file looked as follows:

```yaml
instances:
  main:
    address: mynotebook.kit.edu
    debug: false
    kind: Production
    name: main-ee5e5424
    port: 4000
    protocol: http
    quiet: false
  second:
    address: localhost
    debug: false
    kind: Production
    name: second-ff6f6535
    port: 4100
    protocol: http
    quiet: false
selected: main
version: "1.0"
```

It should now look as follows:

```yaml
cli_state:
  debug: false
  quiet: false
  selected: main
  version: 0.2.2
  version_checked_on: 2023-04-06T10:54:40.818796948+02:00
instances:
  main:
    accessaddress: http://mynotebook.kit.edu
    image: ptrxyz/eln-1.3.1p220712
    kind: Production
    name: main-ee5e5044
    port: 4000
  second:
    accessaddress: http://localhost:4100
    image: ptrxyz/chemotion:eln-1.5.1
    kind: Production
    name: second-ff6f6535
    port: 4100
version: "2.0"
```

> The third difference is splitting of `docker-compose.yml` file into two files.

So far dockerized installations of Chemotion have relied on `docker-compose.yml` file from [here](https://github.com/ptrxyz/chemotion).

The CLI in version 0.1.x-alpha diverged from this by modifying the file to suit the needs of the CLI by

1. changing the `services:eln:ports` key
2. including this label on `networks`, `services` and `volumes`: `net.chemotion.cli.project: <instance_name>-<instance_uniqueID>
3. including names on the `volumes` so that they are named the following: `<instance_name>-<instance_uniqueID>_chemotion_<app|data|db|spectra>`.

Version 0.2.x onwards, we refrain from modifying the `docker-compose.yml` file, making only one change in it (Change 1. is still done.). Changes 2. and 3. are included in the configuration by adding a new file called `docker-compose.cli.yml` (that we use in addition to the `docker-compose.yml` file). The `docker compose` tool seamlessly merges the two files when reading them.

The extended file also includes an extra service called `executor` to ease running commands in the `eln` (primary service) without switching on all other services.
