# Migrating from chemCLI to chemOrc

chemOrc takes over a folder that chemCLI 0.2 made. The instances stay where they are, and so do their
data. chemOrc changes only the files that describe them, and it keeps a copy of each file it changes,
so you can go back.

**Before you start**

- Your folder must come from chemCLI **0.2** (any 0.2.x release). A chemCLI 0.1 folder has to be
  converted with chemCLI 0.2.33 first.
- chemOrc 3.0 comes right after 0.2. There is no version 1 or 2, so that nobody mixes 0.2 up with a 2.0.
- chemOrc manages **ELN 4 and newer**. An instance on an older ELN stays off after the takeover
  until you upgrade it (see [Upgrading the ELN](../instance/upgrading-the-eln.md)). To avoid that downtime, upgrade
  it to ELN 4.0.2 with chemCLI 0.2.33 first.
- You need Docker Engine 28.3.3 and Docker Compose 2.24, or newer. chemOrc checks both.

## Steps

1. **Download chemOrc** from the
   [latest release](https://github.com/Chemotion/ChemOrc/releases/latest). On macOS, Apple-silicon Macs
   take `chemOrc.arm.osx` and Intel Macs take `chemOrc.amd.osx`.
2. **Put it into the chemCLI folder**, the one that holds `chem_cli.yml`, next to the `chemCLI`
   program. On Linux and macOS, make it executable (`chmod u+x chemOrc`).
3. **Start it there, in a terminal**: `./chemOrc` (Windows: `.\chemOrc.exe`). The takeover needs your
   confirmation: a run with `-q` refuses, changes nothing and says why in `logs/chem_orc.log`.
4. **Read the preview.** It changes nothing. It lists each instance with its ELN version and whether it
   runs, the free disk space, folders that belong to another user (root, made by Docker for chemCLI)
   and chemCLI's leftovers. For each instance it shows where its compose files go, what you added by
   hand that will be kept and win over chemOrc's own values (a variable such as `PUBLIC_URL`, a label,
   a pinned image), and anything it cannot carry over. To see only this preview, start
   `./chemOrc --dry-run`.
5. **Let it stop the instances.** Every instance must be off. If one runs, chemOrc offers to stop them
   all with chemCLI's own compose files (`docker compose down`, up to 2 minutes each). The data in the
   volumes stays. If you say no, nothing changes.
6. **Confirm.** chemOrc then does the whole conversion in one step. If anything fails, every file is
   put back as it was. [What is converted](#what-is-converted-in-detail) has the details.
7. **Read the report.** It names the archive it made, says how to go back, warns about each instance on
   a plain `http://` address that is not on this computer, names the instances that need an upgrade,
   and offers to start the ELN 4 instances that ran before.
8. **Update your scripts and scheduled jobs.** Many commands have moved: `chemCLI instance new` is now
   `instance new fresh`, `chemCLI instance backup` is `instance backup snapshot`, and so on. What acts on
   the chosen instance is under `instance`, what acts on the whole installation under `system`. The table is
   in the [changelog](https://github.com/Chemotion/ChemOrc/blob/main/CHANGELOG.md). Scripts and
   cron jobs that call chemCLI are not changed by the takeover: change them to call chemOrc with the
   new command names, as `chemCLI.old` can no longer be run.
9. **Look at all instances at once.** The dashboard's *All Instances* page, or `instance check status --all`, shows
   which run, which services they use and what is wrong. An ELN needs some minutes after its start.
10. **Take a snapshot soon.** A chemCLI backup lacks the key of the ELN's two-factor sign-in, a
   chemOrc snapshot has it. *Snapshot All Instances* on the Backups page takes one of each. See [Backups](../instance/backups.md).

![The dashboard after the takeover, with the list of the instances taken over](../images/takeover-instances.png)

## What changed in your folder

- chemCLI's program (`chemCLI` or `chemCLI.exe`) is renamed `chemCLI.old` (`chemCLI.exe.old`) and made
  not executable, so it is not started by mistake. Rename it back, and make it executable, to use
  chemCLI again.
- `chem_cli.yml` is replaced by `chem_orc.yml` (the old one is kept as
  `old.<YYYYMMDD-HHMMSS>.chem_cli.yml`).
- Each instance's two compose files become three: `compose.yml` (the ELN release), `compose.orc.yml`
  (what chemOrc writes) and `compose.override.yml` (your own changes, which chemOrc never rewrites).
- A file `migration-from-chemCLI-<YYYYMMDD-HHMMSS>.tar.gz`, readable by you only, holds the files that
  were changed: `chem_cli.yml`, each instance's compose files, `.env` and configuration files, and
  chemCLI's leftovers (`chem_cli.log`, `backup.sh`, old copies of compose files), which also stay in
  place. It holds no volumes, no backups and no database.
- `chem_cli.log` is not used any more. chemOrc writes `logs/chem_orc.log`. You can delete the old log once
  everything works.

## What is converted, in detail

- **`compose.yml`** is the published compose file of the instance's ELN release, with the instance's port.
  chemOrc downloads it; for ELN 4.0.2 and 3.1.5 it has a copy if the download fails. For any other release
  a failed download stops the takeover.
- **`compose.orc.yml`** has what chemCLI generated and chemOrc now looks after: secrets, `PUBLIC_URL`,
  volume names and labels.
- **`compose.override.yml`** has what you changed by hand in either chemCLI file, such as Traefik labels,
  extra networks or variables, or another restart policy. A top-level `networks: !override` becomes plain
  keys when that changes nothing; otherwise the preview warns about it. What the three files are for is in
  [Compose files of an instance](concepts.md#compose-files-of-an-instance).
- **Addresses of services on another server**, in the ELN's files in `shared/pullin/config`, get the form chemOrc
  gives them everywhere: a missing `/` at the end is added (`render/` for Ketcher) and logged. One without
  `http://` or `https://` stays as it is: the ELN can't use it, and the preview names it so that you can
  [correct it](../instance/services.md#a-service-from-another-server).
- **More compose files.** Files that the instance's `.env` adds to `COMPOSE_FILE` after chemCLI's two are
  not carried over: chemCLI's own commands never used them. The preview and the report name them; they stay
  where they are and are in the archive. If you want their settings, copy them into
  `compose.override.yml` and restart the instance. A `COMPOSE_FILE` that doesn't start with chemCLI's two
  files, or a `.env` that is a symbolic link, stops the takeover until you change it.
- **The backups** in `shared/backup` become snapshots in the instance's `backup` folder. chemCLI often left them to
  root; they are handed to you, so that only you can read them. If the instance
  mounted another folder at `/backup`, or `shared/backup` is a link (to a NAS, say), that folder becomes the
  [folder of its snapshots](../instance/backups.md#choosing-the-folder-on-this-computer): the backups stay
  there, nothing is copied to this computer's disk, and the mount is not carried into
  `compose.override.yml`. Two instances using the same folder stop the takeover.

## Going back to chemCLI

Stop the instances (`./chemOrc off -i <name>`). Delete `chem_orc.yml` and, in each instance folder,
`compose.yml`, `compose.orc.yml`, `compose.override.yml` and `.env`. Unpack the archive in the folder
(`tar -xzf migration-from-chemCLI-<YYYYMMDD-HHMMSS>.tar.gz`) and use chemCLI 0.2.33: some older 0.2 releases
no longer start. An instance that chemOrc upgraded in the meantime keeps its newer database, so go back
only with an ELN version that chemCLI knows. You can move to chemOrc again later in the same way.

> ### On the command line
>
> The takeover starts when chemOrc finds a chemCLI folder, with any command that you run
> interactively:
>
> ```bash
> ./chemOrc                         # Windows: .\chemOrc.exe
> ```
>
> Afterwards, to stop and start an instance that you had to leave off:
>
> ```bash
> ./chemOrc off -i <name>
> ./chemOrc on -i <name>
> ```

