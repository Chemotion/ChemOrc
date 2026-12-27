# Installing chemOrc and making the first instance

## What you need

- **Docker**: [Docker Engine](https://docs.docker.com/engine/install/) 28.3.3 or newer on Linux, or
  [Docker Desktop](https://docs.docker.com/desktop/) on Windows and macOS, with **Docker Compose 2.24** or
  newer: the `docker compose` plugin, not the old standalone `docker-compose`. chemOrc checks both when it
  starts. Older Engines can let other computers reach ports that should be open on the server itself only
  (CVE-2025-54388).
- **On Linux**, follow Docker's
  [steps after the installation](https://docs.docker.com/engine/install/linux-postinstall/): add the account
  that runs chemOrc to the group `docker`, so that it needs no `sudo`, and let Docker start at boot. Add only
  people you would also trust with root on that computer. See
  [Docker as root](../reference/security.md#docker-as-root).
- **A folder of its own**, best on the drive with the most free space. The account that runs chemOrc needs
  full rights in it. Leave out the character `%` in its path: Docker Compose fails there. The ELN's data (documents, images, database) is in Docker volumes, so Docker's
  storage needs the room too.

## Getting the program

Download the file for your computer from the
[latest release](https://github.com/Chemotion/ChemOrc/releases/latest) into that folder. It is one file and
needs nothing but Docker.

| System | Make it executable | Run it |
| --- | --- | --- |
| Linux (amd64), also in WSL | `chmod u+x chemOrc` | `./chemOrc` |
| Windows 10 or later (amd64) | (nothing to do) | `.\chemOrc.exe` |
| macOS 13 or later, Intel | `chmod u+x chemOrc.amd.osx` | `./chemOrc.amd.osx` |
| macOS 13 or later, Apple silicon | `chmod u+x chemOrc.arm.osx` | `./chemOrc.arm.osx` |

- On Windows, use [PowerShell 7](https://learn.microsoft.com/en-us/powershell/scripting/install/installing-powershell)
  (`pwsh`, which must be in your `PATH`) rather than the Windows PowerShell that comes with it.
- If Microsoft Defender blocks `chemOrc.exe`, see
  [Scheduled jobs on Windows](../instance/backups.md#scheduled-jobs-on-windows).
- On macOS, if a security message blocks the first run, allow the program under
  **System Settings → Privacy & Security**.
- **Run it from the same folder every time.** Instances, backups, logs and the configuration file are all
  there. Don't rename or remove the files and folders chemOrc made: it would no longer find its way.

Coming from chemCLI 0.2? See [Migrating from chemCLI to chemOrc](migrating-from-chemcli.md).

## First start

Run the program with no arguments:

```bash
./chemOrc
```

On a computer with a display it opens the dashboard; elsewhere, such as on a server over SSH, it shows a
text menu and asks. `./chemOrc --cli` shows the menu, from then on too.

## Before your first instance: the onboarding

While there is no instance yet, chemOrc walks you through setting up, the way an installer does.
The first step is your **first instance**: you give it a name and a web address (and, under *Extra
options*, a port and the optional services), and chemOrc creates it. Its images then download in the
background, and you answer a few optional questions meanwhile, so the time is not lost. Each of
those has a short explanation, says what it costs and how to undo it, and can be skipped; they take
about two minutes. The last screen follows the download until the instance is set up.

![The Getting started page, with the first instance as its first step](../images/dashboard-getting-started.png)

The dashboard (`./chemOrc gui`) has the same steps, in the same order, on its **Getting started**
page. That page opens by itself while there is no instance. After you press **Create your first
instance** and the instance is made, the page stays and shows the optional steps; **Open the
instance**, at the end, leaves it. In the command line the download cannot run in the background
across questions: chemOrc creates the instance, asks the optional questions, then downloads the
images with their progress and turns the instance on (unless you chose not to). You need none of the
optional steps for your first instance.

The steps marked **Plugin 📌** are add-ons. Each runs in containers of its own, next to the ELN, and
can be stopped or set up later from the *Plugins* page or with `./chemOrc system plugins`.

1. **A history of chemOrc's settings files** (suggested: yes). chemOrc keeps a record of
   each change to its own files, so you can see it later and undo it. It uses a few MB in
   the chemOrc folder and needs git 2.32 or newer in your PATH; without it, this step is
   not offered at all (and not counted). It is not a backup of your data. Turn it off any time
   with `./chemOrc system history disable` (dashboard: *Advanced → History of chemOrc's
   Files*). See [History of chemOrc's files](../computer/maintenance.md#history-of-chemorcs-files-system-history).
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
   [Setting up a reverse proxy](../computer/reverse-proxy.md).
4. **Dozzle** (plugin, suggested: yes): see what every part of the ELN is doing, in your browser.
   Dozzle shows the live messages (logs) of every part of the ELN, and of chemOrc, on one
   web page. It is downloaded once (about 100 MB on disk); two small containers run all
   the time; it uses one port on this computer (24367, or the next free one) that other
   computers can't reach. See [Dozzle](../computer/dashboards.md#log-viewer-dozzle).
5. **Network Dashboard** (plugin, suggested: yes): who visits your instances, when, and which pages
   they open. It reads the reverse proxy's log, so this step appears only once you have chosen a
   proxy in the step before. (On the *Plugins* page its card is always there, but it cannot be set
   up until a proxy exists, and says so.) GoAccess
   (about 35 MB on disk) is downloaded once; one small container runs all the time, on
   one port of this computer (24368, or the next free one).
6. **Help the Chemotion team**: whether chemOrc may send its monthly telemetry report, and an
   e-mail address for the mailing list, if you would like news. Both are optional and off unless
   you agree, and nothing is reported before you have an instance. The step is left out where
   nothing can be sent (air-gapped). See [Telemetry](../reference/privacy-telemetry.md).

The plugins' images are downloaded after you answer yes, one operation at a time. In the
dashboard that happens in the background, queued behind the instance's download so that it comes
first: the step says it is waiting, then downloading, and the last screen lists each plugin with
what it is doing, with the error and a **Try again** button if one fails. In the command line the
plugins are downloaded and started at the end, after the instance. When one of the tools runs, the
step has a button that opens it, and the dashboard's sidebar lists it under *Tools*.

Each answer is stored in `chem_orc.yml` (`cli_state.onboarding`), so the CLI and the
dashboard never ask the same thing twice. A step you said yes to that failed (a
download, say) is offered again. Something you set up already counts as done. The CLI offers the
onboarding on an interactive run of `./chemOrc` without a command; never
once any instance exists (also after taking over a chemCLI 0.2 folder), in quiet
mode (`-q`), without a terminal, or in a dry run.

On an air-gapped installation, the plugins are offered only when their images
are on the computer already (parcels don't carry them; the
page [Isolated installations](../computer/isolated-installations.md) shows how to load them by hand). Without git, the history is not offered
(install git, then turn it on).

## Creating your first instance

**Always use HTTPS** when anyone else is to use the ELN: give the instance its own web address
(e.g. `https://eln.example.org`) and put it behind [a proxy with HTTPS](../computer/reverse-proxy.md).
Without it, passwords and research data travel the network readable by anyone on the way.
`http://localhost` is only for trying Chemotion out on your own computer.

### In the dashboard

**Create your first instance** on the *Getting started* page, and **New instance** later, open the same short
form:

1. **Name and address.** The name is lowercase, without periods. The switch **Web access** is on; switched
   off, the instance is reached only from this computer, at `http://localhost`.
2. **Reverse proxy**, only when chemOrc's proxy is set up: **Reach it through the reverse proxy** is on for an
   address with a public host name. Off, the instance is reached at its own port.
3. **Admin account** (folded, optional): e-mail address, first and last name and password of the ELN's
   administrator. Left empty, the ELN has its default account, whose password is publicly known, until you
   change it on the Users page.
4. **Extra options** (folded): the compose file, the port, the optional services.
5. Press **Create**. The page shows the download of the images as it goes, with **Cancel pull**; if it fails,
   it shows the error with **Retry**. Only one operation runs at a time, so other changes wait until the
   download has ended.
6. When the page says the instance is ready, press **Start** on the Instance page. The dashboard never starts a
   new instance by itself.

The admin account you gave is put in place once, after that first start, as soon as the ELN answers; a
message says whether it worked. Until then the details are only in the running dashboard's memory. If you
stop the dashboard before, or the ELN refuses the address, the card **Secure the admin account** on the Users
page does the same.

### On the command line

The onboarding asks for the first instance as its first step. Without it, the menu offers **install**, or run:

```bash
./chemOrc instance new fresh --name prod --address http://localhost --use embedded
```

- **The compose file**: `--use embedded` (the default) is the one built into chemOrc, for ELN 4.0.2; it needs
  no network. Or give a path or URL of your own. See
  [Which ELN versions chemOrc installs](../instance/upgrading-the-eln.md#which-eln-versions-chemorc-installs).
- **The port**: the first instance gets 4000, each further one the next free port, unless you give one with
  `--port` or in `--address`. A port that another instance has, or something on the computer listens on, is
  refused.
- **Optional services**: spectra, msconvert, converter, ketchersvc, indigo_service and pdftext are installed;
  `--skip-service spectra,msconvert` leaves them out and does not download their images. You can
  [switch them on later](../instance/services.md). The ELN, its worker and its database are always installed.
- **Starting**: the instance is turned on once its images are there; `--no-start` leaves it off.
- **The ELN's admin account**: every new ELN comes with one, `eln-admin@kit.edu`, whose password is publicly
  known. Set your own with `--admin-email`, `--admin-first-name`, `--admin-last-name` and
  `--admin-password-file` (a file whose first line is the password). chemOrc puts it in place when the ELN first
  answers, so not together with `--no-start`. The password is never written to `chem_orc.yml`, the log or
  the history. If it can't be set up, the instance keeps the default account; change it with
  `instance users update --user eln-admin@kit.edu`.
- **The reverse proxy**: when chemOrc's proxy is set up, it serves every instance whose address has a public
  host name. `--no-proxy` keeps the new instance out of it. `instance settings address` (`--route`,
  `--no-route`) changes it later.

Without these flags, `instance new fresh` asks for the name and address, and offers the rest as questions with
their defaults.

### Names

Names are lowercase and have no periods. Some are reserved, because chemOrc, its plugins or Chemotion's
services use them: chemOrc's own words and folders (such as `proxy`, `dozzle`, `backup`, `all`, `system`, and
names that start with `retired-`), parts of a site's infrastructure (such as `traefik`, `nginx`, `pgadmin`)
and services that may come (such as `shuttle`, `nmrium`, `ketcher`, `api`, `notebook`). chemOrc refuses them
and says why. An instance that already has such a name, from chemCLI 0.2 say, keeps it and keeps working; to
rename it, restore it with `instance backup restore --new-name <new name>`.

## The configuration file

The first run creates `chem_orc.yml` in the folder. It records every instance and which one is selected.

> **Do not delete or edit `chem_orc.yml` by hand.** It is the only record of what instances exist. Without it
> chemOrc behaves as if nothing was ever installed; your Docker volumes and instance folders are untouched,
> but chemOrc loses track of them.
