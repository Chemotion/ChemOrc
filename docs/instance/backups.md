# Backups: snapshots and archives

chemOrc makes two kinds of backups of an instance:

- **Snapshot**: a full copy, restored in one step. It holds the database, the data, the instance's
  folder, its settings and its keys. Every snapshot stands alone.
- **Archive**: an incremental, encrypted history. Each archive adds only what changed since the last one,
  so you can keep many of them in little space. It is made with restic and is always encrypted.

Both live in the instance's own folder (`instances/<name>/backup` and `instances/<name>/archive`), or in
a folder you choose for each kind, see [Choosing the folder on this computer](#choosing-the-folder-on-this-computer).
Each kind can also be kept at a **remote place**: a bucket (S3, Azure, Google, Backblaze B2, Swift) or an SFTP
or restic REST server, see [Keeping backups at a remote place](#keeping-backups-at-a-remote-place). A
backup on the same disk does not protect you from losing the disk: keep a copy elsewhere too.

The **Backups** page of the dashboard shows, from top to bottom:

- for each kind, the last backup, when the next ones run, where they are kept and what the last check
  found, with a warning (and a link to the setting) when something is wrong;
- **Back up now**;
- one list of **Backups** with a tab for **Snapshots** and one for **Archives**: each backup has one row,
  whether it is on this computer, at the remote place or both, with **Restore**;
- the settings, folded, each showing its present value: **Schedule**, **Where they are kept**, **How long
  they are kept** and **Encryption**;
- **Other ways to restore**, and a snapshot or an archive of every instance now.

The dashboard says **clean-up**, or **delete old**, for what the command line calls *prune*, and *how long
backups are kept* for the *retention*.

![The Backups page: the state of the snapshots and the archives, Back up now, and the list](../images/backups-page.png)

## Take a snapshot or an archive

1. Open the **Backups** page.
2. Under **Back up now**, press **Full Snapshot** or **Archive**. chemOrc checks that there is room on the
   disk, and checks the snapshot when it is made. **Database Only** is a quick dump for manual use; it
   can't be restored on its own.
3. The new backup appears in the list. A row that the next clean-up would delete is marked so, with the
   place and the reason (see [Retention](#retention) below); when some are, **Delete Old Snapshots Now** (or
   **Delete Old Archives Now**) below the list deletes them, asking for each place on its own.

The first archive of an instance makes its password and saves it in `chem_orc.credentials`: keep a new copy of
that file then ([Keep a copy of the credentials file](#keep-a-copy-of-the-credentials-file)).

**Snapshot All Instances** and **Archive All Instances**, under *Other ways to restore*, back up every instance
once, one after the other, but not retired ones and those never turned on. A failure doesn't stop the others;
the summary at the end names them. Schedules and clean-ups are set for each instance.

![The list of snapshots, some on this computer, some at the remote place, most at both](../images/backups-list-remote.png)

> ### On the command line
>
> ```bash
> ./chemOrc instance backup snapshot                  # a full snapshot
> ./chemOrc instance backup snapshot --all-instances  # every instance, one after the other
> ./chemOrc instance backup archive                   # an archive
> ./chemOrc instance backup list                      # what there is, with KEEP and PRUNE
> ./chemOrc instance check backups                    # read the newest snapshot through
> ./chemOrc instance check backups 20261201-020000    # a given snapshot (its stamp), or an archive by its ID
> ```

## Schedules

Backups that run by themselves are better than backups you remember to make.

1. On the **Backups** page, open **Schedule**. Choose how often to take a snapshot, and how often an
   archive: *disabled*, hourly, daily, weekly or monthly, or a cron expression of your own.
2. Tick *Verify each scheduled snapshot* so that each one reads itself through right after it is made.
3. Press **Save Schedule**.
4. Each place is cleaned up on a schedule of its own: open **How long they are kept**, choose *Clean-up*
   for the place and press **Save** below it. A typical choice: a snapshot every day, the snapshots
   cleaned up every day and the archives every week. Turning the archives on turns on their weekly
   clean-up on this computer too, which **Save Schedule** saves with it.

A snapshot or archive run writes to every place its kind is kept, on this computer and at the remote
place; see [Keeping backups at a remote place](#keeping-backups-at-a-remote-place). A clean-up turned on
in the dashboard starts daily for the snapshots and weekly for the archives: forgetting an archive is
quick, but the prune that frees its space rewrites the archive's storage and takes a while.

> ### On the command line
>
> ```bash
> ./chemOrc instance backup schedule --snapshot daily --archive weekly --prune-snapshot-local daily --prune-archive-local weekly
> ./chemOrc instance backup schedule --prune-snapshot-remote daily --prune-archive-remote weekly
> ./chemOrc instance backup schedule --snapshot daily --verify
> ```
>
> Without flags the command offers the choices as a menu.

### How the schedule works

The schedule is installed as cron
entries (Linux and macOS) for the current user, in clearly delimited chemOrc-managed
blocks that won't disturb other crontab entries, or Task Scheduler tasks
([Windows](#scheduled-jobs-on-windows)). The jobs run quietly (`-q`); their output goes to
`logs/chem_orc.log` in this folder, which is where to look if a scheduled backup seems
missing. Scheduled backups also run while the dashboard is open: they wait for a
dashboard action that is running to finish.

The schedule is recorded in `chem_orc.yml` and goes into every snapshot, so a recovery on a new machine
offers to set it up again ([Moving to a new machine](restoring.md#moving-to-a-new-machine)).

### Scheduled jobs on Windows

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

**If Microsoft Defender or another virus scanner blocks chemOrc**: a new program that few
computers have seen, and that adds a scheduled task, can look suspicious to it. Download chemOrc
only from its [release page](https://github.com/Chemotion/ChemOrc/releases) and compare the
file's checksum (`Get-FileHash .\chemOrc.exe`) with the `sha256` shown there. If they match, it is a false alarm: ask your
administrator to allow the program, or
[report it to Microsoft](https://www.microsoft.com/en-us/wdsi/filesubmission). The tasks start
`chemOrc.exe` directly, with the arguments you see in the Task Scheduler.

## Retention

Pruning (the dashboard's *clean-up*) deletes the backups that are past the retention rules. By default it
keeps all backups of the last 7 days, at most 2 per week up to 30 days, and one per month for 12 months.
`instance backup list` marks each backup KEEP or PRUNE, and deletes nothing. Some are kept whatever the rules
say:

- the newest restorable snapshot and the newest archive;
- when that snapshot failed its verification, also the newest one that did not;
- a full snapshot that is not at its remote place yet: it is the only copy, and the list warns that sending
  has been failing. When the remote place can't be read, every full snapshot that may not be there stays.

Database-only snapshots count apart from the full ones, so they never take the place of a full snapshot. A
snapshot that the remote place's rules would never keep is not sent, and follows the rules on this computer.

To change what a prune keeps, open **How long they are kept** on the Backups page, or use the command
line. Each place has its own rules: the snapshots on this computer, the snapshots at the
remote place, the archives on this computer and the archives at the remote place. A place without rules
of its own follows those of the snapshots on this computer.

> ### On the command line
>
> ```bash
> ./chemOrc instance backup schedule --keep-days 14 --keep-weekly 2 --keep-monthly 12
> ./chemOrc instance backup schedule --place archive-remote --keep-days 30 --keep-monthly 24
> ./chemOrc instance backup schedule --default-retention     # back to the defaults
> ./chemOrc instance backup prune                            # prune now (asks first)
> ./chemOrc -q instance backup prune --force                 # in a script
> ```

## Encrypting the snapshots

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
- The key is kept in `chem_orc.credentials` in the chemOrc folder, not in the backup
  folder. A copy of the backups alone can't be decrypted. **Keep a copy of
  `chem_orc.credentials` somewhere else now** (or of the key alone: `key export`), and
  bring it when you move to a new machine.
- Before a restore changes or stops anything, every encrypted file of the set is read in full
  to check it is whole; a damaged or cut-short file is refused, named, and nothing is touched.
- Switching off, or a new key, changes only new snapshots. Old ones stay restorable with
  the key they were made with.
- A restore whose key is not in `chem_orc.credentials` asks for the key file; in quiet mode give
  it with `--key-file <file>`. A wrong key, or a damaged or cut-short file, is refused
  before anything changes.
- Without chemOrc, decrypt a file with the standalone
  [age](https://age-encryption.org) tool, version 1.3.0 or newer:
  `age -d -i <key file> <file>.age > <file>`.
- The dashboard's Backups page shows the same status, with the warning, and switches
  encryption on (after you confirm the warning), off, or to a new key. It never shows the
  key itself: export it with the CLI. A restore from the dashboard whose key is not here
  asks for the path of the key file on the machine chemOrc runs on.

## Keep a copy of the credentials file

Everything that opens the backups is in one file in the chemOrc folder, `chem_orc.credentials`: the
remote places with their logins, the archive passwords and the backup keys (and, if you set up
[alerts](../computer/alerts.md), their mail password and webhook address). It is readable by its owner
only, and no backup, snapshot, archive, support bundle, log or history holds it.

**Keep a copy of `chem_orc.credentials` apart from the backups, and a new copy whenever it changes.
Without it the remote places, the archives and the encrypted snapshots cannot be opened** when this
machine is lost.

Whenever the file changes, the dashboard shows a notice at the top of every page until you press
**Download a copy** or **I keep a copy already**. This covers the changes made by scheduled jobs and by
quiet commands, which print nothing. Keep the downloaded file on another machine, on a USB stick or in a
password manager.

![The notice that chem_orc.credentials changed, with Download a copy](../images/credentials-notice.png)

> ### On the command line
>
> After a command that changed the file, chemOrc names it and the command that writes a copy:
>
> ```bash
> ./chemOrc system maintain credentials status                    # is a copy of this version kept?
> ./chemOrc system maintain credentials copy --output /media/usb/chem_orc.credentials
> ./chemOrc system maintain credentials acknowledge               # a copy is kept by other means
> ./chemOrc system maintain credentials forget                    # drop the logins a removed instance or a former place left
> ```
>
> To recover on a new machine, give the copy with `instance new from-backup --credentials-file <copy>`
> ([Moving to a new machine](restoring.md#moving-to-a-new-machine)).

`copy` never writes over a file, and the copy is readable only by you. The OTP key
(`OTP_SECRET_KEY`) is not in it: it stays in the instance's `.env` and in each snapshot
set's `.secrets.env`. The SSH host keys of SFTP servers are not in it either: they are
public and stay in `archive-known-hosts` in the instance's backup or archive folder.

### Logins of removed instances

Removing an instance keeps in the file what still opens its remaining backups, under the key
`<internal-name>.removed-<YYYYMMDD-HHMMSS>`: the logins of its remote places, and the archive password and backup
keys of folders chosen for its backups. Without them nobody could open those backups. `instance settings backups
... local` keeps the logins of a place no longer used in the same way, and so does choosing another remote place.

Once the backups are gone, **Kept Logins** on the Instance page lists these entries (it is there only when there
are some), with a **Forget** button that asks first. On the command line, `system maintain credentials forget`
lists them and drops the one you choose, or the one you name (`forget <key>`; quiet mode also needs `--force`).
It refuses the entry of an instance that is still there, and one whose backups are still in `instances/<key>`:
delete that folder first. chemOrc can then no longer open those backups, so keep a copy of the file before.

![Kept Logins on the Instance page, with the entry of a removed instance](../images/kept-logins.png)

## Keeping backups at a remote place

Each kind of backup can be kept on this computer, at a remote place, or both. There is one remote place
for the snapshots and one for the archives of each instance; they need not be the same storage. A
remote place is a restic repository, opened with the instance's archive password.

- **Both**: the backups are made on this computer, and the run that makes one sends it to the
  remote place too: a snapshot run takes the set once, keeps it here and sends that same set;
  an archive run makes the archive here and copies it there with `restic copy`, so the history
  at the remote place is the same as here, without a second dump of the database.
- **Only there**: a snapshot run writes the set into the backup folder, sends it and removes it
  here; archives are made directly at the remote place.

Each run also sends what an earlier run could not send, for example while the network was
down: every full snapshot set and every archive here that is not at the remote place yet. A
database-only snapshot is never sent. A send prunes nothing.

A place that does not answer within 20 seconds ends the sending with an error: the backup stays on
this computer. Archives kept only at the remote place are then not made. A check of an archive that
can't be reached says so; it never records the archive as damaged for that.

To set a place:

1. On the **Backups** page, open **Where they are kept** and, under *At a remote place* of the kind, press
   **Set a remote place**.
2. Choose the storage, give its location and its logins, and choose whether to **keep them on this
   computer too**. chemOrc tries the place before it stores anything.
3. Open **How long they are kept** and choose the *Clean-up* of the remote place; nothing deletes old
   backups there otherwise.

The list of backups has one row for each backup, here or there. Its *Where* column says *this computer*,
*remote* or *both*; one that still has to be sent is marked *this computer, not sent yet*, and the next run
sends it. A clean-up mark names the place it applies to. **Restore** takes the copy on this computer when there
is one, else it fetches the one at the remote place. When the place does not answer within 30 seconds, the list
says that where each backup is was not checked.

![Where they are kept, with a remote place for the snapshots](../images/backups-remote-place.png)

The logins are stored in `chem_orc.credentials` ([Keep a copy of it](#keep-a-copy-of-the-credentials-file)), readable by its owner only. They are in no
backup, no support bundle and not in `chem_orc.yml`, and they are never written to the log.

An instance whose archives were moved to a bucket or server before there was a choice keeps them there
only: nothing changes for it.

> ### On the command line
>
> ```bash
> ./chemOrc instance settings backups snapshots set --location s3:https://s3.example.org/eln/main-snapshots --storage-logins-file s3.env --keep-local
> ./chemOrc instance settings backups snapshots both          # keep them here and there
> ./chemOrc instance settings backups snapshots remote-only   # keep them only there
> ./chemOrc instance settings backups snapshots local         # stop using the remote place (its logins are kept aside)
> ./chemOrc instance settings backups archives set            # the same for the archives, with questions
> ./chemOrc instance backup list --remote                     # what is there, with KEEP and PRUNE
> ./chemOrc instance backup list                              # what is here, with what is NOT YET SENT
> ./chemOrc instance backup prune --remote                    # prune there now
> ./chemOrc instance backup schedule --prune-snapshot-remote daily   # prune there on a schedule
> ```
>
> The logins are read from files only (`--storage-logins-file`, `--storage-key-file`), never from a flag's
> value. [Storages and their logins](#storages-and-their-logins) has what
> each storage needs.

### Storages and their logins

An S3 bucket, with questions: `set` asks where the backups should be kept, then the
location (for example `s3:https://s3.example.org/eln-archives/main`), the **Access Key ID**, the
**Secret Access Key** (typed, not shown) and the region if your storage needs one. Where to find them:

| Provider | Access Key ID | Secret Access Key |
|---|---|---|
| AWS | IAM, Users, *Security credentials*, *Access keys* | shown once, when the access key is created |
| MinIO | *Access Keys* in its console | shown once, when the key is created |
| Wasabi | *Access Keys* in its console | shown once, when the key is created |
| Backblaze B2 (its S3 API) | the *keyID* of an application key | the *applicationKey*, shown once when the key is created |

The same with flags, for scripts. The logins come from a file only you can read (`chmod 600`),
here `s3.env`; blank lines and lines starting with `#` are ignored. No flag takes a password as
a value:

```bash
AWS_ACCESS_KEY_ID=...
AWS_SECRET_ACCESS_KEY=...
```

```bash
./chemOrc instance settings backups archives set -n main -q --location s3:https://s3.example.org/eln-archives/main --storage-logins-file s3.env
./chemOrc instance settings backups snapshots set -n main -q --location s3:https://s3.example.org/eln-snapshots/main --storage-logins-file s3.env --keep-local
```

The snapshots and the archives need a folder each: a location that holds the other kind is
refused.

An SFTP server takes an SSH private key (without a passphrase) that may sign in there. Interactively
`set` asks for the user and server in the location and for the key file's path; with flags:

```bash
./chemOrc instance settings backups archives set -n main -q --location sftp://backup@server.example.org:22//backups/main --storage-key-file ~/.ssh/chemorc_archive
```

The first time, chemOrc accepts the host key the server shows and remembers it; if the server
later shows another one, archives fail until you have checked why and run `set` again. Before
anything is stored the place is tried, and a repository is made there if there is none. If
archives are there already, their password is asked for (`--archive-password-file`: the
first line of a file). Archives of a different instance there are refused unless you confirm
that they are this instance's from now on (`--take-over`): pruning one instance's archives
would delete the other's. Every instance needs a place of its own: add its name as a folder
to the location. A file of logins that other users can read is still used, with a warning.

### Going back to this computer only

`local` (in the dashboard, *Keep them in the instance's folder again*) stops using the place: chemOrc no longer
lists, sends to or prunes what is there. The backups there stay, and [so do their
logins](#logins-of-removed-instances). When the backups are kept only there, they are the only copies: chemOrc
says so and asks, and quiet mode needs `--force`.

## Choosing the folder on this computer

Each kind of backup of an instance can be kept in a folder of your choice instead of the instance's
folder: on another disk, behind a link, or on a network mount (sshfs, NFS, SMB). The snapshots and the
archives each need a folder of their own, and no two instances may share one.

1. On the **Backups** page, open **Where they are kept** and, under *On this computer* of the kind, press
   **Choose Another Folder**.
2. Give the full path of the folder. It is made if it does not exist; it must be empty, or hold only
   this instance's backups of that kind. **Check the Folder** tries it and says what would move.
3. Press **Save and Move**. chemOrc says how much moves ("This moves 12.3 GiB ...") and asks before
   it moves the backups there. On another disk this is a copy, which takes a while for large backups.
4. **Back to the Instance's Folder** moves them back.

chemOrc writes to the folder as you and from a short container before it uses it, because the ELN's
backups and restic write as root. When that fails, the message names the fix:

- an **sshfs** mount must be mounted with `-o allow_other` (and `user_allow_other` in `/etc/fuse.conf`),
  or Docker can't use it;
- an **NFS** export with `root_squash` turns Docker's root into `nobody`: export it with
  `no_root_squash`, or let that user write there.

Archives work on a network folder, but restic is faster and more robust when it reaches the other
machine itself: for archives, an SFTP [remote place](#keeping-backups-at-a-remote-place) is the better
choice, and chemOrc says so when you choose a network folder for them.

The folder is recorded in `chem_orc.yml`, so restores, recoveries and the other commands find the
backups there. A restore that moves the backups to the new instance gives it the folders too, and
renames the sets there; otherwise the retired instance keeps them. A restored or duplicated instance
starts with its own folder: two instances never share one. Removing the instance or uninstalling
chemOrc never touches a folder outside the instance's folder; delete it yourself when it is no longer
needed.

The folder is chosen only this way. While the instance's `compose.override.yml` mounts `/backup` itself,
chemOrc refuses to start the instance and to take backups, and says which line to remove.

![Where they are kept, with a folder on another disk for the snapshots](../images/backups-folder.png)

> ### On the command line
>
> ```bash
> ./chemOrc instance settings backups snapshots folder                       # asks for the folder
> ./chemOrc instance settings backups snapshots folder --path /mnt/disk2/eln-snapshots
> ./chemOrc instance settings backups archives folder --path /mnt/disk2/eln-archive
> ./chemOrc instance settings backups snapshots folder --default             # back to the instance's folder
> ./chemOrc -q instance settings backups snapshots folder --path /mnt/disk2/eln-snapshots --move
> ```
>
> Quiet mode moves existing backups only with `--move`.

## Backups off this machine

A backup on the same disk doesn't survive the disk. chemOrc sends backups to a bucket or
server itself ([Keeping backups at a remote place](#keeping-backups-at-a-remote-place)). For any other target, such as a
NAS, copy them from cron, after chemOrc's own jobs have run. Two ways (replace
`/srv/chemorc` with your chemOrc folder):

```bash
# copy every instance's backups (snapshot sets and archives) to another host, at 05:00
0 5 * * * rsync -am --include='*/' --include='*/backup/***' --include='*/archive/***' --include='*.removed-*/***' --exclude='*' /srv/chemorc/instances/ backup@nas:/backups/chemorc/instances/

# or copy one instance's archive into a second restic repository (with its own password;
# needs restic on the host)
# (the archive password is the instance's archive_password in chem_orc.credentials; put it
# in a file of its own, readable only by you)
0 5 * * * restic -r sftp:backup@nas:/restic/chemorc --password-file ~/.nas-repo.pass copy --from-repo /srv/chemorc/instances/<internal-name>/archive --from-password-file ~/.main-archive.pass
```

Both take the backups kept in the instances' own folders. If you chose
[another folder](#choosing-the-folder-on-this-computer) for an instance's snapshots or archives, copy that folder
too: `chem_orc.yml` names it under `backup_folders`.

What must travel with the backups, or they can't be used:

- **the archive passwords, remote places and backup keys**: a copy of
  `chem_orc.credentials`. Keep it **separately**, in a place of its own: a copy of the
  backups together with it is as open as no encryption. With `restic copy`, keep the
  target repository's own password safe too.
- **the keys**: each set's `.secrets.env`; without it every user's 2FA is lost.
- **the installation key**: `.installation.yml` in each set (or `chem_orc.yml`).

The rsync line above copies the backups as they sit in the backup and archive folders;
it does not copy `chem_orc.credentials`.
Keep the copy as private as the instance (a target only you can read). To rebuild the
instances on a new machine, see [Moving to a new machine](restoring.md#moving-to-a-new-machine).

## Checks

**Verifying.** A backup that was never read back may be damaged without anyone knowing.
`instance check backups` reads a snapshot set to its end without restoring anything: every
file is decompressed and checked, a dump must carry pg_dump's closing line, and an encrypted
set is decrypted with its key (nothing plain is written; a missing key is reported as the
reason). For the archive it runs `restic check`, which checks the repository's structure and
index but does not read the data packs back (that would read the whole archive). With no
argument the newest snapshot set is verified. The result and its time are kept beside the
backups, and `instance backup list` and the dashboard's Backups page show
it (the page also has a Verify button for each set and for the archive). A damaged backup makes the command fail.
To have the scheduled snapshots checked too, set `instance backup schedule --verify` (the dashboard's
*Verify each scheduled snapshot*): the scheduled snapshot then runs with `--verify`.

**Free space is checked first.** A snapshot or an archive estimates what it needs (the database, the
data and the instance folder without its backups, plus a margin) and is refused, naming the need,
the free space and the folder checked, when that folder's disk is short. The same check guards an
upgrade that has to pull images (a rough allowance per missing image, checked where Docker keeps its
images, when that can be seen from here) and loading or importing a parcel. Where Docker's storage
can't be seen from here (Docker Desktop, a remote engine) chemOrc says so in one warning, with its
estimate in GB, and goes on: make sure that much disk space is free. The decision, either way, is in
`logs/chem_orc.log`.

A snapshot that is interrupted (Ctrl+C, `kill`) or fails part-way is logged in `logs/chem_orc.log` as
interrupted and its files are removed again; a set found with files missing is listed as
INCOMPLETE and is never offered for a restore.

A restore, duplication, upgrade or removal that is interrupted is not cut off halfway: it
undoes or finishes what it began, and then chemOrc ends. This can take a few minutes; a second
Ctrl+C does not make it faster and can disturb the undo. The same goes for a dashboard that is
stopped while one of them runs.

**Are the backups fresh?** `instance check status` (and the dashboard, above the
instance) shows how old the newest full snapshot and the newest archive are. A backup is
overdue when it is older than twice its schedule's interval (a daily snapshot: after 2
days), or, without any snapshot or archive schedule, when the newest backup of either
kind is older than 7 days. Every interactive run then says so in one line, naming the
instances; quiet runs and scheduled jobs don't. This catches what the memory of failed
jobs can't: a schedule that never runs (cron off, the crontab lost with a machine) or no
schedule at all. A retired instance is never overdue, and can't be given a schedule. The *All Instances* page
shows the ages for every instance and marks what is overdue.

## What is in a snapshot, and where it is

**A full snapshot** is one **set** of files, all named
`<internal-name>-<ELN version>-<YYYYMMDD-HHMMSS>` with one time stamp (this computer's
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

**Where backups go.** In the instance's folder, `instances/<internal-name>/`:

- `backup/` holds the snapshot sets. The ELN container sees it as `/backup`, so its own
  `chemotion backup` writes there too.
- `archive/` is the restic repository. Its password is in `chem_orc.credentials` in the
  chemOrc folder ([Keep a copy of it](#keep-a-copy-of-the-credentials-file)), never beside it.

Neither folder is part of a snapshot, an archive or a duplicate.

**When an instance is removed**, its backups are kept, moved aside to
`instances/<internal-name>.removed-<YYYYMMDD-HHMMSS>/`; delete that folder yourself once you no longer need them.
`instance maintain remove --with-backups` deletes them. A folder you chose for the backups, and what is at a
remote place, is never touched; what opens those backups stays in the credentials file
([below](#logins-of-removed-instances)).

### Archives

**Archives** (`instance backup archive`) are deduplicated, so each new archive only
stores what changed. An archive holds what a full snapshot holds, with a database dump
taken at that moment. It does not hold the app volume, which is rebuilt from the ELN
image. The archive is locked with a password made by the first archive. chemOrc keeps it
only in `chem_orc.credentials`: **without it the archive can't be opened** (the first
archive shows the key-loss warning of "Encrypting the snapshots"), so keep a copy of that
file apart from every copy of the archive.

## Next

- [Restoring a backup](restoring.md), also on a new machine
