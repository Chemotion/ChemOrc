# Updating, cleaning up and removing chemOrc

## Updating chemOrc

chemOrc checks for a newer release of itself once every 24 hours; disable this with
`./chemOrc system maintain update --disable-autocheck`. If the check can't reach GitHub
(no network, a proxy, or a release file that is not published yet and answers 404), it
prints one warning (a URL that fails again in the same run is not warned about twice) and
your command continues; the failed attempt counts as the day's check, so it tries again
after 24 hours.

`system maintain update` downloads the release built for your operating system and processor
and replaces the running executable where it lives, even if you renamed it or run it
from another directory. The previous version stays next to it as `<name>.old`, with its execute permission removed. The
folder holding the executable must be writable (e.g. use `sudo` for `/usr/local/bin`).
The download is checked against the SHA-256 GitHub publishes for it ([Checked updates](../reference/security.md#checked-updates));
if it does not match, it is not used and the running chemOrc stays as it was.

The dashboard does the same: when a newer release exists, a button "Update chemOrc to
`<version>`" appears at the bottom of the left rail. After you confirm (the question names both
versions), chemOrc replaces itself as above, the dashboard restarts on the new program with the
same port and sign-in, and the page reloads by itself. Running instances are not touched. On an
air-gapped installation there is no button, since nothing is downloaded; with `--dry-run` the
update is described and nothing changes.

## When GitHub can't be reached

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

Your instances keep running without GitHub. See [Isolated installations](isolated-installations.md) for
working without it on purpose. Behind a firewall, `chemOrc system check addresses` lists every
internet address to allow and `--test` tries them; see [Outgoing addresses](outgoing-addresses.md).

chemOrc remembers when it last reached GitHub (`github_reached_on` in the `cli_state` section of
`chem_orc.yml`). When a request fails and GitHub has not been reached for more than 7 days (counted
from the first failure if it never was), chemOrc says so in one line: it can't see updates or
critical patches, so check the network, proxy or firewall, or mark the installation air-gapped if
that is intended. `instance check status` and the dashboard say it too. Nothing is said on an
air-gapped installation, when the daily check is switched off (`--disable-autocheck`), or in a quiet
run, which only writes a warning to the log.

## Cleaning up images

Each ELN release brings new images (several GB together), and the old ones stay on the
disk. `system maintain cleanup` offers them in its first step, **Stale Docker resources**:
one scan lists the stale containers, volumes and networks together with these images. The
containers, volumes and networks are removed together, after one question; the images are
picked one by one and removed after a question of their own, so answering one never removes
the other. If one of the two listings fails, its error is shown and the other is still offered.
(Its second step suggests removing [retired instances](../instance/restoring.md#retired-instances); images only they
used are offered once they are removed.) The images come in two groups:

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
the same two steps: **Scan Stale Resources** in the first reads both halves, which have their
own button to remove them. Scanning again sets the image boxes back to their defaults; after
removing a retired instance there, scan again to list the images only it used.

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

## History of chemOrc's files (`system history`)

chemOrc can keep a history of its own files: one entry for every action that changes
them, so you (or a helpdesk) can see what changed, when, and by which command or
dashboard operation. It is **off by default**; the [onboarding](../start/install.md#before-your-first-instance-the-onboarding) before the first instance offers to turn it on.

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
  `shared/pullin/` that `instance settings config` edits (`*.yml`, `config/*.yml`, `.env`, `public/welcome-message.md`); the proxy's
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
  snapshots and archives ([Backups](../instance/backups.md)); the history holds only chemOrc's configuration files.
- **It holds secrets.** `compose.orc.yml` carries each instance's secret keys and `chem_orc.yml` the
  installation's own key; the history keeps them, also after an
  instance is removed. It lives in `.chemorc/history.git` in the chemOrc folder, readable
  by your user only. `prune` drops the secrets of older entries; turning the history off
  with `--delete` removes it altogether.
- **git**: the history uses the `git` program installed on the system (2.32 or newer). It
  never uses your own git settings, name, signing key or hooks, and never touches a
  `.git` folder of yours. If the history is on and `git` is gone, chemOrc warns once
  and carries on without recording. On an air-gapped host, install git from your
  distribution's packages before turning the history on.
- In quiet mode (`-q`) `list` and `show` write to `logs/chem_orc.log` instead of the screen;
  `diff` writes nothing (it can contain secrets).

## Uninstalling

`system maintain uninstall` is destructive: it stops and removes every configured instance
(containers, volumes, and instance folder) before deleting `chem_orc.yml` itself, the
installation key's copy `.chemorc-installation`, every cron job of this folder (the
daily check, telemetry, and the instances' backup schedules), chemOrc's own services (the
reverse proxy, Dozzle, the Network Dashboard with its visitor figures and the System Dashboard, with their
folders, and their containers, volumes and networks
of this installation, even those their folders no longer name), the networks it made for this
installation, the history of its files (`.chemorc/history.git`, which holds secrets), and its lock files (but not the empty `chemorc/crontab.lock` in your user's cache
folder, which your other work folders use too). Your backups are kept, in `instances/<internal-name>.removed-<YYYYMMDD-HHMMSS>/`:
they are your data; delete those folders yourself once you no longer need them. Folders chosen for
backups outside the instances' folders stay as they are; the uninstall names them. Removing a single instance
removes its backup schedule too.
For safety it only runs interactively, in a terminal, where you type `chemOrc` and then
confirm: it refuses quiet mode (`-q`) and runs without a terminal (scripts, cron), and the
dashboard doesn't offer it.
At the end it lists the Docker images this installation used that no container uses any
more and asks whether to remove them too (default no: images are shared Docker state and
can be big to download again). The record of those images, `.chemorc-images.json`, goes
with the uninstall.

The folders of the services go even when containers wrote files into them as another user
(root): chemOrc then hands them to you through a short container and deletes them. If the
proxy used a certificate of your own (SSL type `custom`), its `cert.pem` and `key.pem` are first
copied to a new folder `proxy-certificates-<YYYYMMDD-HHMMSS>` in the work folder (readable by you
only), and chemOrc says so; Let's Encrypt and self-signed certificates are not kept.
