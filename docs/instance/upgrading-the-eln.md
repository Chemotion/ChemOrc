# Upgrading the ELN

An upgrade moves an instance to a newer ELN release. chemOrc upgrades to the ELN versions it was built
for: the compose file of the current release (ELN 4.0.2) is built in, so only the images are downloaded.
When a newer ELN is out, chemOrc tells you to update chemOrc first (`system maintain update`), and then
you upgrade.

**Before you start**

- **The instance must be off.** chemOrc stops it for you where it can.
- **A snapshot is taken first**, so that you can go back (see [Restoring](restoring.md)). Keep it. It
  needs free disk space, which chemOrc checks.
- **Coming from ELN 3?** There is no way back to ELN 3 through chemOrc, and scripts built on the REST API
  of ELN 3 (ChemotionApi 31x) stop working with ELN 4: they need ChemotionApi 40x. Check your
  integrations before you upgrade.
- Plan the downtime. The download takes the longest and needs no downtime, so you can do it ahead of time.

## The four choices

In the dashboard, open the instance's page, choose **Upgrade** under **Operations**, pick the ELN
version, and choose what to do:

| Choice | What it does | Take it when |
| --- | --- | --- |
| **Download and upgrade now** | Downloads the new images, takes a snapshot, upgrades. | You can have the instance down for the whole time. |
| **Prepare: download and take a snapshot, upgrade later** | Downloads the images and takes a snapshot. The instance is not changed. | You want a short downtime later: prepare now, finish in a maintenance window. |
| **Upgrade now (prepared earlier)** | Upgrades with what the preparation downloaded. | You prepared earlier. This is the short step. |
| **Download only** | Downloads the new images and nothing else. | You only want the images on this machine, for example before a trip. |

1. Choose **Upgrade** and the version.
2. Choose one of the four.
3. Tick *Start the instance after upgrading* if you want it to start by itself.
4. Press the button. A long database migration is not taken for a failed start: chemOrc says what the ELN
   is doing, and waits.

![The Upgrade dialog: the compose file, the action, and the boxes for the snapshot and the start](../images/upgrade-dialog.png)

The box **Take a snapshot first** is on. If you untick it, there is no way back through chemOrc when the
upgrade goes wrong.

## If something goes wrong

Restore the snapshot that the upgrade took: **Restore from Backup** brings back the old state. See
[Restoring a backup](restoring.md).

> ### On the command line
>
> ```bash
> ./chemOrc off -i <name>                          # the instance must be off
> ./chemOrc instance upgrade -i <name>             # download and upgrade now (a snapshot is taken first)
> ./chemOrc instance upgrade --prepare             # prepare: download and take a snapshot, upgrade later
> ./chemOrc instance upgrade --upgrade-only        # upgrade now (prepared earlier)
> ./chemOrc instance upgrade --pull-only           # download only
> ./chemOrc instance upgrade --start               # start the instance when it is upgraded
> ```
>
> In a script (`-q`) the upgrade takes the snapshot too; `--no-backup` skips it. `--use <path or URL>`
> upgrades with a compose file of your own. `--dry-run` shows what would happen.

On a machine without internet access, the images come in a parcel (Beta): see
[Isolated installations](../computer/isolated-installations.md).

## Which ELN versions chemOrc installs

chemOrc creates and upgrades instances only with the ELN versions it ships. When you
create or upgrade an instance, the CLI menu and the dashboard offer the same list:

1. **ELN 4.0.2 — built into this chemOrc (no download)**: the compose file inside the
   chemOrc binary. It is the default everywhere, also for `--use` in quiet mode, and it
   needs no network, so it works on an air-gapped machine (the images still have to be
   there, see [parcels](../computer/isolated-installations.md)).
2. Other ELN versions this chemOrc supports, by their pinned compose files (downloaded),
   when there are any. For an upgrade only versions not older than the instance's are
   listed; the instance's own version is marked "current version".
3. **A newer ELN than this chemOrc knows** is never installed by fetching a newer
   release's files. When the daily release check found one, the list says
   "ELN <version> is available — update chemOrc first (`chemOrc system maintain update`)":
   a line above the CLI menu, a note under the dashboard's select. Update chemOrc, then
   upgrade.
4. **A compose file of your own (path or URL)**: `--use <path|URL>`; in the menu it asks
   for the path or URL, in the dashboard it opens a field for it. chemOrc warns when its ELN is newer
   than the one it ships.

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

## An instance on ELN 3

chemOrc installs and manages **ELN 4 and newer only**, and an upgrade never goes back to an older ELN. An instance on an older ELN (for example one carried
over from chemCLI 0.2) can only be upgraded, turned off, backed up, listed, removed, and have its logs read.
Every other command refuses and says so; the dashboard shows an "Upgrade required" notice and offers only
those actions, and the API answers other requests on it with `412` (`"status": "upgrade-required"`). An
instance whose ELN version can't be read from its image tag (a custom image) is not refused.

There is **no way back to ELN 3 through chemOrc**: snapshots of an ELN 3 instance can't be restored or
duplicated. Keep the one the upgrade takes all the same: it can be restored by hand, or with chemCLI 0.2, if
the upgrade ever has to be undone.

A very old installation (ELN 1, say) may need steps by hand besides the upgrade: ask the [helpdesk](https://chemotion.net/helpdesk) before you upgrade a production instance.

## A long first start

The first start after an upgrade, a patch or a reset migrates the database and compiles the
ELN's assets before the ELN answers. That takes minutes, and on a large instance much longer.
Let it finish; don't turn the instance off meanwhile.

- chemOrc looks at what the container does and not only at its health: while it still migrates or
  compiles, chemOrc says so and waits, up to 6 hours. It reports a failed start only when the ELN
  is done preparing and still doesn't answer, or when its container restarts over and over.
- When a start has waited 25 minutes for the ELN, chemOrc says so once and tells where to look at the
  log of the `eln` service: the command line prints the command
  (`instance check logs -i <name> --service eln --follow`) and, when Dozzle runs, the address of the
  ELN's container in Dozzle; the dashboard shows a notice with a link to its Logs page (opened on the
  `eln` service) and one to Dozzle. chemOrc's own log is `logs/chem_orc.log`. It keeps waiting, up to
  45 minutes for an ELN that runs and is not healthy yet.
- Docker itself can call the container `unhealthy` during that time. chemOrc gives `eln` and
  `worker` an hour (`healthcheck: start_period` in `compose.orc.yml`) before a failing check
  counts; set a longer one in `compose.override.yml` if your instance needs it.
- When the ELN got healthy after Docker gave up on the services that wait for it, chemOrc starts
  them again, at most 3 times. When another service that others wait for is unhealthy (one with a
  healthcheck in `compose.override.yml`, for example), `on` fails at once and names it.

## Patching the ELN code (`instance settings patch`)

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

### Patches from the feed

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
  installation never downloads it (see [Isolated installations](../computer/isolated-installations.md)).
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

## Resetting the ELN's code (`instance maintain reset`)

`instance maintain reset` resets the ELN's code: it removes the app volume
(the ELN's code, eln and worker, with any local patches) and the next start fills it again from
the ELN's image. The database, attachments, spectra, settings and backups are kept. It stops
nothing itself, asks you to type the instance's name, and `--dry-run` shows what it would do.
