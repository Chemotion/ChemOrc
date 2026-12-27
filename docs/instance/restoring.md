# Restoring a backup

A restore never writes into the instance you restore. chemOrc makes a **new instance** from the backup,
and it takes over the old one's address and port. The old instance is turned off and kept, as
`retired-<name>-<YYYYMMDD>`, untouched. If anything fails, everything is undone: the new instance is
removed and the old one runs again.

This is also how you go back after an upgrade that went wrong: an upgrade takes a snapshot first, and
restoring the newest snapshot brings the old state back. There is no way back into ELN 3.

**Before you start**

- You need room for a second instance: about three times the compressed size of the backup. chemOrc
  checks it.
- For an encrypted snapshot you need its key.

## Restore an instance

1. Open the instance's page. Under **Operations**, choose **Restore from Backup**. (To restore from an
   archive, or from a backup at a remote place, press **Restore** in its row on the **Backups** page.)
2. Choose the snapshot. The newest full snapshot comes first.
3. Answer the questions:
   - Should the new instance **take the old one's name**? Yes is strongly advised: scripts, schedules and
     bookmarks use the name.
   - Should the **backups move** to the new instance?
   - Should the **backup schedules move**? (The retired instance keeps none either way. If the backups stay
     with it, so do their remote places, and the schedules move without the clean-up of those places.)
   - Should the **old instance be removed** once the new one runs? If not, it is kept, turned off. (The command line
     asks this only when the old instance was running.)
4. chemOrc turns the old instance off, builds the new one, starts it, and lists the names that changed
   (internal name, containers, volumes) for scripts that use them.
5. Look at the restored ELN. If you kept the retired instance, remove it when you no longer need it
   (the dashboard greys it out, with a **Remove it** button). Removing it keeps its backups.

![Restore from Backup, step 1: which snapshot to restore](../images/restore-wizard.png)

Before it extracts the instance folder from a snapshot, chemOrc reads the archive through and
refuses one that is damaged or would write outside the instance's folder; the error names the
entry. Links you made in the folder yourself are fine.

> ### On the command line
>
> ```bash
> ./chemOrc instance backup restore                       # asks which snapshot, newest first
> ./chemOrc instance backup restore 20261201-020000       # the snapshot with that stamp
> ./chemOrc instance backup restore 1a2b3c4d              # a restic archive, by its ID
> ./chemOrc instance backup restore --remote              # asks which one; with -q the newest snapshot there
> ./chemOrc instance backup restore --remote 20261201-020000   # that snapshot at the remote place
> ```
>
> In a script (`-q`) each question needs its flag:
>
> ```bash
> ./chemOrc -q instance backup restore --take-name --move-backups --move-schedules --remove-retired
> ```
>
> The alternatives are `--new-name <name>`, `--keep-backups`, `--drop-schedules` and `--keep-retired`.
> `--key-file <file>` gives the key of an encrypted snapshot. Without a stamp or an ID, `--type snapshot` or
> `--type archive` says what to choose from.

## Restoring from a remote place

A backup at the remote place of its kind (see [Backups](backups.md#keeping-backups-at-a-remote-place)) is
restored the same way. A snapshot there is fetched to the instance's backup folder first; an archive
there is made into a snapshot. Then the restore goes on as above, with the same questions. The
backup at the remote place is not changed. `instance backup list --remote` shows what is there, and
`instance backup restore --remote <stamp or ID>` restores one of them.

![The Restore wizard with a snapshot of the remote place, which is fetched first](../images/restore-remote.png)

## Moving to a new machine

This is also how you recover a site whose machine is lost. The backup and archive folders, with your copy
of `chem_orc.credentials`, are enough to rebuild a whole site: every full snapshot
set carries the instance's folder, settings (address, port, services, configuration,
backup schedule), keys and compose files, and every archive carries the same.

**What to copy** from the old work folder, keeping the layout
`instances/<internal-name>/...`:

- `instances/*/backup/`: the snapshot sets (all files of a set together);
- `instances/*/archive/`: the restic repositories;
- the folders you chose for backups elsewhere, if any (`backup_folders` in `chem_orc.yml` names them);
- the `instances/<internal-name>.removed-<YYYYMMDD-HHMMSS>/` folders of removed instances, if you
  want those back too;
- your copy of `chem_orc.credentials`: without it the archives and the encrypted snapshots
  can't be opened. Put it into the copied folder, or give it with `--credentials-file`.

The rsync line in [Backups off this machine](backups.md#backups-off-this-machine) copies the folders. `chem_orc.yml` is
not needed (if it is there, chemOrc reads the instances' names from it).

**In the dashboard**, the *Getting started* page (while there is no instance) and the
Backups page offer to recover a whole site (*Recover Instances*, and on the Backups page *Recover a
Whole Site…* under *Other ways to restore*). It asks where the backups are (a folder on
the machine chemOrc runs on, archives at a bucket or server, or snapshots at a bucket or
server), lists the instances found, and rebuilds
the ones you tick; the choices below are switches there. The rest of this section is the
command line.

**Rebuild** in a new, empty chemOrc folder on the new machine, pointing at the copy:

```bash
./chemOrc instance new from-backup --scan /mnt/old-site
```

It reads the passwords and keys from the copied folder's own `chem_orc.credentials`; when
your copy of that file is elsewhere, add `--credentials-file <copy>`. On the machine where an
instance was removed, its kept backups are opened with what this chemOrc folder's own
`chem_orc.credentials` kept for them. It lists what it finds:
each instance with its full snapshot sets, its archive (and whether its password is known) and chemCLI 0.2's loose `backup.sql.gz` +
`backup.data.tar.gz` (for example in a 0.2 folder's `instances/<name>/shared/backup/`).
When the copied `chem_orc.yml` records folders chosen for the backups
([Choosing the folder on this computer](backups.md#choosing-the-folder-on-this-computer)), it
looks in those folders too, at the same path: mount them there first if they were on another disk.
You choose the instances to rebuild; then, for each:

- it is rebuilt from its newest full snapshot set (you are asked which one when there are
  several); **when no set survived, from its newest archive**, which is first turned into
  a full set, as `instance backup restore` does with an archive;
- it gets its **own name, address and port** and its settings, keys and compose files. A
  name, address or port already taken in this folder is refused for that instance;
- for the first instance of an empty folder, chemOrc offers to take over the old
  installation's identity ([The installation's identity](../reference/security.md#the-installations-identity));
- with your consent (default yes) its **backups are copied into the new instance**
  (snapshots, archive and password), so the history goes on; the scanned folder is left
  as it is;
- it is started and checked, like `on`;
- with your consent (default yes) its recorded **backup schedule is set up again** (snapshot,
  archive and prune jobs). When only an archive is left, what it records is known once it is
  read, so chemOrc asks beforehand and sets up what it finds.

**What doesn't come back**, because it belongs to the installation and no backup of an
instance holds it; set it up again afterwards:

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

A recorded schedule is set up without the prune of a remote place the new instance does not
have; the result says so.

A single set can still be restored into a new instance by naming its dump:
`instance new from-backup --db <set>.sql.gz --name <name>` finds the other files of the set
next to it.

### A new machine, from a remote place

Keep a copy of `chem_orc.credentials` somewhere other than
the machine: it has the location, the logins and the archive password. This command lists the instances
whose archives are there and rebuilds the ones you choose, as `--scan` does for a folder, with the same
questions and flags:

```bash
./chemOrc instance new from-backup --archive-location s3:https://s3.example.org/eln-archives/main --credentials-file /media/usb/chem_orc.credentials
```

Without the copy, give the logins and the password in files instead:
`--storage-logins-file s3.env --archive-password-file archive-password.txt`. A logins file
given with the copy wins over the copy's logins.

The archives stay at the storage and
the new instance goes on using them. `--snapshot-location` does the same for a remote
place of snapshots, each instance from its newest full snapshot there (or the one you
choose), with the same login flags; the new instance goes on sending its snapshots there.

**After a recovery, the old machine must not go on backing up or pruning at the same
location**: two machines writing to one place prune each other's backups. Turn its
schedules off, or switch it to `local`, before the new instance runs.

## Retired instances

A retired instance is kept so you can look at it, not to run it. chemOrc keeps it off:

- `on` and `restart` refuse it unless you add `--force-retired`; the dashboard asks
  first. The reverse proxy leaves it out, so it has no address of its own.
- All-instances backups and schedules skip it.
- The dashboard shows it greyed, with a **Remove it** button.
- `system maintain cleanup` (and the dashboard's Advanced › Cleanup, step 2) suggests
  removing it, with the space that frees. Interactive only: quiet mode removes none.

Removing a retired instance keeps the backups it still has.

## The compose files of the new instance

**The compose files of a new instance made from a snapshot** (a restore, `instance new
from-backup`, `instance new duplicate`): it gets the snapshot's `compose.yml` when it
runs ELN 4 or newer, so a rollback works even when this chemOrc no longer offers that
ELN version; a compose file you name with `--use` wins. A snapshot of an ELN **newer** than
the one this chemOrc ships is refused: update chemOrc first (`system maintain update`), because an
older chemOrc may not carry over what the newer ELN needs. An instance that already runs such an ELN
can still go back to its own snapshots. `compose.orc.yml` is written
new, with the keys of the snapshot. `compose.override.yml` is **copied whole**. Entries
in it that belong to the old instance are marked with a comment, for example
`container_name: chemotion # tied to "retired-main-20261207": same container_name`:
Traefik router and service labels, host ports, `container_name`, and the `name:` of a
volume or a non-external network. Change them before both instances run (see "Clashes
between instances" in [How chemOrc works](../start/concepts.md#compose-files-of-an-instance)). Two kinds can't be shared at all, so when another instance
of this folder still uses them, chemOrc takes them out of the copy and leaves a comment
saying what it took out and when to put it back: a volume's `name:` and a
`container_name`.

## Checking a backup before you need it

`instance check backups` reads a snapshot through without restoring it, so that you know it is intact.
See [Backups](backups.md).
