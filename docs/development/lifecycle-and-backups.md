# Instances, users and backups

The life of an instance, the users, and the snapshots, archives and restores.

## Instance lifecycle

`Instance` (`core/instance.go`) is the type-safe view of a `chem_orc.yml` instances
entry (`Name` — the internal, suffixed name; `AccessAddress`; `Image`; `Port`;
`Services`), unmarshaled via `Conf.UnmarshalKey`. Every instance has two names: the
**given name** (what the user types, e.g. `prod`) and the **internal name** (what's
actually on disk and in Docker labels, e.g. `prod-a1b2c3d4` — suffixed with
`GetNewUniqueID()` at creation to avoid collisions across duplicate/rollback/restore
flows that intentionally reuse a given name). `core.GetInternalName` resolves one
from the other and `LogFatal`s if the given name doesn't exist.

- **Create** (`engine/instance-new.go`, `InstanceCreate`) — resolves the compose
  source (embedded / local file / URL), assigns a free port
  (`engine.GetFreshPort`, starting at `cli_state.first_port`, default 4000), rewrites
  the exposed port in the downloaded compose file, creates the instance folder and
  host-side bind-mount directories (`shared/pullin`, `shared/backup`,
  `services/converter/{profiles,datasets}` — created **before** `compose up` so
  Docker doesn't create them root-owned), writes `compose.orc.yml` (and the other files
  `COMPOSE_FILE` names), and runs
  `compose up --no-start` to materialize the containers without starting them.
  The function reads as its steps: `checkNewNames`, `assignPort`, `fetchComposeFile`
  (shared with the upgrade), `prepareNewCompose`, `registerNewInstance`,
  `makeInstanceFolder`, `configureNewInstance`, `downloadInstanceImages` and
  `makeInstanceContainers` (shared with `InstanceSetup`), `selectIfNoneIs`, `recordImage`.
  What undoes them stays in `InstanceCreate` itself as deferred calls, because a step may
  also end by `LogFatal`: until the configuration is written, the instance is taken out of
  memory again, its containers, volumes and networks (once `compose up` was reached) and
  its folder are removed, and the instance selected before is selected again.
- **Start/Stop/Restart** (`engine/instance-power.go`) — `InstanceStart` re-verifies/
  rewrites the override compose (in case the instance's access address or enabled
  services changed since last start), runs `compose up -d`, then polls
  `InstancePing` until it gets `200 OK` or a permanent failure (certificate error,
  unsupported scheme, no such host, ...) or the timeout elapses
  (`PingTimeoutExited` for a previously-stopped instance, `PingTimeoutDefault`,
  longer, for a fresh one — first boot runs `dbupgrade`/Rails asset compilation).
  `StartSpinner`, if set (only the CLI sets it, `cli/root.go`'s `runWithSpinner`), shows
  a spinner around the polling — only when stdin and stdout are terminals; otherwise
  (cron, scripts, a dashboard under nohup/systemd) it runs the ping directly, because
  the spinner fails at once without a TTY and never runs its action. A failed check
  reports "timed out" only for a real deadline, otherwise the actual error.
  Before `compose up` (and before `InstanceCreate`'s `compose up --no-start`)
  `compose.CheckClashes` (`engine/compose/compose-clash.go`) compares what the merged files
  of the instance claim on the host with every other instance of the work folder: Traefik
  `Host(...)` rules, host ports (same port and protocol on the same or an all-interfaces
  address), `container_name`, and `name:` of volumes and non-external networks. It reads
  the files only, never Docker, merging them as Compose does (a later file's value wins;
  `ports` append unless `!override`/`!reset`; a service tagged `!reset` is gone). Each clash
  is one warning (`decision=clash`, `file`, `line`, `other_instance`, `fix`); the start goes
  on, except for a shared named volume (`compose.ErrSharedVolume`): two databases on one
  volume. A check that can't read the files logs at debug and lets the start go on.
- **Remove** (`engine/instance-remove.go`) — `compose down --remove-orphans
  --volumes`, then (unless dry-run) shells `rm -rf` for `shared`/`services` *inside*
  a throwaway `busybox` container mount (`ModifyContainer`) rather than on the host
  directly, because those folders can contain container-created, potentially
  root-owned files the chemOrc process itself may not have permission to delete.
  `ModifyContainer` splits the command into argv words (`rm`, `-rf`). A failure to
  remove `shared` aborts the removal with an error (instance folder and config entry
  kept); a failure to remove `services` is only a warning.
- **The database during a backup** (`startDB`, `engine/backup/backup.go`): a snapshot, an archive
  and a database restore start `db` only when it is not running. `compose up -d db` on a running
  one starts what `db` depends on again, so `dbupgrade`, beside the server that uses the same files.
- **Helper containers** (`core/helper-containers.go`): every short `docker run --rm` is
  built with `core.HelperRun`, which labels it (`net.chemotion.orc.component=helper` and the
  installation's id; a guard test checks this). Docker leaves one behind when chemOrc is cut
  off between its creation and its start, and it then blocks the removal of a volume it
  mounts. So remove, reset, upgrade and uninstall call `core.RemoveLeftoverHelpers` before
  they remove a volume. It never touches a running helper.
- **Duplicate/Restore by replacement** (`engine/instance-duplicate.go`,
  `engine/instance-replace.go`, [Restore by replacement](#restore-by-replacement-engineinstance-replacego)) — both end in *`InstanceCreate` a new instance →
  `InstanceRestore` one snapshot set into it, with the set's keys*. Duplicate
  restores exactly the set `TakeSnapshot` just returned and reuses the source's
  `compose.yml`; a restore takes the set whose stamp it is given (empty: the
  newest full one, which is how a failed upgrade is rolled back).
  The compose files come from the set's compose archive (`prepareCopiedCompose`):
  `compose.yml` is the user's when named (`DetailUseExplicit`: `--use`, the API's
  `use`), else the set's when its eln image's version can be read and is not below
  `MinimumELNVersion` (below: refused), else the supported release of the set's line
  (`SupportedComposeURL`, `DetailELNVersion`), else `details["use"]`. The supported
  release is the built-in compose file (`embedded`, no download, so a rollback works
  air-gapped) when it is `LatestForThisCLIRelease` and the binary carries its payload,
  else that release's pinned URL; the decision line names which (`source`,
  `source_reason`). So rollback does not depend on `ElnComposeURLs` still pinning the
  set's line. `compose.orc.yml` is
  written new; `compose.override.yml` is copied ([Compose file handling](compose-and-services.md#compose-file-handling)). A set without the archive gets an
  empty admin file and one warning. Each choice is one info line with `decision`,
  `choice` and `reason` (`core.LogInstance`).
- **ELN minimum** (`core/eln-minimum.go`, `core.MinimumELNVersion` = 4.0.0) — chemOrc installs and manages ELN 4 and newer only. Two checks:
  `refuseImageBelowMinimum` refuses a compose file whose eln image is older, before
  anything is pulled or written — in `InstanceCreate` (so new, restore, duplicate,
  rollback and parcel import), `InstanceUpgrade` (the target) and `ExportParcel`;
  `SupportedComposeURL` refuses older versions too, so there is no rollback to ELN 3.
  `RefuseBelowMinimumELN(name)` guards actions on an existing instance: the CLI calls it
  from the root and `instance` pre-runs (`cli/eln-guard.go`: `elnGuarded` says
  which commands act on one instance — `on`, `off`, `restart`, everything under
  `instance` but `instance new`, which makes a new instance and is also exempt from the
  `instance` pre-run's check that one exists — and the `belowMinimum` trait (`cli/command-traits.go`) which of those
  still run: upgrade, off, `backup snapshot|archive|list|prune`, `check logs|log-dump`,
  and removing the instance; menus hide the rest; with `--all-instances` the selected
  instance is not checked, and instances below the minimum are backed up with the
  others), the API from one
  middleware after authentication and before the operation gate (`api/eln-guard.go`,
  `412` with `"status": "upgrade-required"`; its own allowlist), and `GET
  /api/instances/:name` reports `elnVersion`/`upgradeRequired` for the dashboard's
  notice. A version that can't be read from the image tag is allowed (logged at debug);
  a pre-release of 4.0.0 counts as 4.0.0. New `instance` commands and new instance routes
  are refused on such an instance unless added to an allowlist.
- **Upgrade** (`engine/instance-upgrade.go`, `InstanceUpgrade`) — refuses unless the
  instance is stopped; downloads/pulls the new compose file and image; preserves the
  currently-exposed port into the new compose file; renames the old compose file to
  `old.<YYYYMMDD-HHMMSS>.compose.yml` (numbered, `old.<stamp>-2.compose.yml`, when that is
  taken; kept, not deleted — an upgrade failure at any later
  step restores it by renaming back); removes the `_chemotion_app` volume (the app's
  code/asset volume — data volumes are untouched); `compose up --no-start`. Any
  failure along the way triggers the rename-back-to-original-compose-file recovery
  path. `engine.UpgradeRequired()` (checked at CLI startup and surfaced as a warning)
  compares each instance's image tag against `cli_state.latest_eln`, populated by the
  24h self-update check (`engine/system-update.go`'s `AutoCheckUpdate`). It runs before
  every command but only touches the network once every 24 h, and a failed check only
  warns (its compose download goes through `latestElnVersion`, which returns errors,
  not through `ParseCompose`, which aborts).
  The steps: `warnOfLostPatches`, `fetchComposeFile`, `readUpgradeTarget`,
  `pullForUpgrade`, `carryPortOver` (nothing of the instance is changed up to here),
  `swapComposeFiles`, `dropPins`, `overrideForUpgrade`, `replaceContainers`,
  `recordUpgrade`. An `upgradeStop` from the middle ones (a `compose.orc.yml` that can't be
  written among them, before Docker is touched) is undone by `putOldComposeFilesBack` and the
  function `dropPins` returns; only then `recordLostAppVolume` writes the configuration.
  When the old compose file can't be put back, the error names it and why the upgrade
  stopped. A configuration that can't be written after a working upgrade is
  `ErrUpgradeNotRecorded`: nothing is undone, and the error gives the command
  (`--upgrade-only`) that brings the file in line.
- **Tests of the steps** — `engine/instance-upgrade-steps_test.go`,
  `engine/instance-new-steps_test.go` and `engine/instance-steps_unix_test.go` (signals)
  make every step of an upgrade and of a creation fail, and check what is left: the files
  of the work folder, the Docker commands in their order, the instance in memory, the
  error, and that a second try works. A new step needs a row there. `stepTrace`
  (`engine/step-trace_test.go`) stands in for Docker and the logs.
- **Reset** (`engine/instance-reset.go`) — requires the instance to be Exited/Created;
  removes the `_chemotion_app` volume (double-checked by name before removal) and
  runs `compose up --no-start` again to recreate a clean instance. Patches made with
  `instance settings patch` live in that volume and go with it; `chem_orc.yml` records none.

### Compose sources: chemOrc installs only the ELN versions it ships

chemOrc creates and upgrades instances only with ELN versions it ships itself. A newer
ELN than it knows is never installed by fetching a newer release's compose file; the user
updates chemOrc first (`system maintain update`). One list, built in engine, says what can
be used: `engine.ComposeSources(purpose, currentVersion)` (`engine/compose-sources.go`,
`purpose` = `engine.ComposeForNew` or `engine.ComposeForUpgrade`). The CLI's interactive menu
(`pickComposeToUse` in `cli/interactive.go`, for `instance new fresh`, `instance upgrade`
and `system maintain parcel export`), the API and the dashboard all read it:

1. `built-in`: the compose file embedded in the binary (`core.ComposeEmbedded`,
   `"embedded"`, ELN `LatestForThisCLIRelease`). It is `Default`, the default of every
   `--use` flag and of the API's `use`, and needs no network.
2. `pinned`: the other versions of `core.OrderVersions` with an `ElnComposeURLs`
   entry. The built-in version's own pinned URL is not listed again (it is the same file);
   `ElnComposeURLs` keeps it as the fallback of `SupportedComposeURL` (rollback and
   recreate from a set of an older patch release), which uses `embedded` for the built-in
   version whenever the payload is there. For an upgrade, versions older than the instance's are left
   out; the instance's version is `current`.
3. `newer`: when `cli_state.latest_eln` (the release check) is newer than every shipped
   version (`engine.NewerELNThanShipped`), a not-selectable entry "ELN <v> is available —
   update chemOrc first". The CLI prints it as a line before the menu; the dashboard as a
   note under the select.
4. `own`: a compose file of the user's own, by path or URL (`--use <path|URL>`; the menu
   asks for it; the dashboard shows a field).

`core.LatestReleaseComposeURL` (the latest release's `compose.yml`) is read only by
the release check (`latestElnVersion`), to learn which ELN version the latest release
ships; it is never a source. The create and upgrade decision lines (`compose source`,
`upgrade source`) carry the kind chosen (`engine.ComposeSourceKindOf`) and the reason.

`GET /api/system/compose-sources?for=new|upgrade&instance=<name>` (`api/compose-sources.go`)
returns the list as JSON; `instance` is required for `for=upgrade`:

```json
{
  "default": "embedded",
  "sources": [
    {"kind": "built-in", "value": "embedded", "version": "4.0.2",
     "label": "ELN 4.0.2 — built into this chemOrc (no download)", "current": true, "selectable": true},
    {"kind": "newer", "version": "4.1.0",
     "label": "ELN 4.1.0 is available — update chemOrc first (`chemOrc system maintain update`)", "selectable": false},
    {"kind": "own", "label": "A compose file of your own (path or URL)", "selectable": true}
  ]
}
```

The dashboard's `ComposeSourcePicker.svelte` (the new-instance and upgrade modals) renders
it; the request's `use` is the chosen entry's `value`, or the typed path or URL.

## Backup, restore, and archival — three distinct mechanisms

chemOrc has two ways to preserve instance state, snapshot sets and restic archives,
and one way to get it back: **restore by replacement** ([Restore by replacement](#restore-by-replacement-engineinstance-replacego)). They use different
retention policies.

**Layout** (`core/backup-layout.go`). An instance's backups live in its own
folder: snapshot sets in `instances/<internal>/backup/` (mounted as `/backup` on `eln`
by `compose.orc.yml`, `./backup:/backup`, so the image's `chemotion backup` writes
there directly) and the restic repository in `instances/<internal>/archive/`; its
password is in the credentials file (below). `BackupExcludedFolders` (`backup`,
`archive`) are left out of every folder archive and of duplicates. `instance maintain
remove` keeps the backups, moved aside to `instances/<internal>.removed-<YYYYMMDD-HHMMSS>/`
(`IsRemovedFolder` tells those from instances).

**Chosen folders** (`engine/backup/local-folder.go`). Each kind may be kept in another folder
instead, recorded as an absolute path in the instance's section of `chem_orc.yml`
(`backup_folders: {snapshot: ..., archive: ...}`, `BackupFoldersKey`). The accessors
(`InstanceBackupDir`, `InstanceArchiveDir`, `BackupMountSourceOf`) return it, so the callers
that list, prune, archive, restore or look for key copies need no change, and
`compose.orc.yml` mounts the chosen snapshot folder at `/backup`. `SetLocalFolder` refuses a
folder another instance or the other kind uses (also one inside the other), one inside
`instances/` (but the instance's own) or holding the work folder, and one with files that
are not this instance's backups or that clash with what moves (`destinationProblem`). It makes
the folder and writes to it as the user and from a busybox container (`tryLocalFolder`: the
ELN's `chemotion backup` and restic write as root, so an sshfs mount without `allow_other` or
an NFS export with `root_squash` fails here, with the fix named after `NetworkFolderKind`).
Archives on a network file system get a warning that recommends an SFTP remote place. The
backups move entry by entry with `core.MovePath` (a copy onto another disk), only with the
move confirmed (`ErrLocalFolderMove` carries what moves; CLI `--move`, API 409 `confirm:
"move"`), and are moved back when the move or the record fails. While the admin's
`compose.override.yml` mounts `/backup` itself, `on`, every snapshot and every archive refuse
(`CheckBackupMount`). Removal and uninstall delete only what is inside the instance's folder,
so a chosen folder outside it is never touched.

**The credentials file** (`core/credentials.go`, `CredentialsFilename`:
`chem_orc.credentials` in the work folder, YAML, `CredentialsFileMode` 0600). It holds
everything that opens an instance's backups, and no other place keeps a copy:

```yaml
version: 1
instances:
  main-1a2b3c4d:                       # the instance folder: internal name, or <internal>.removed-<stamp>
    archive_password: ...
    places:
      archive: {location: "s3:https://s3.example.org/bucket/main", variables: {AWS_ACCESS_KEY_ID: ...}, key_file: ..., local: true}
      snapshot: {location: "sftp:backup@nas.example.org:/eln/main"}
    backup_keys:
      1a2b3c4d5e6f: "AGE-SECRET-KEY-..."
```

- **Read on every use, never cached**, so a scheduled job may change it while the dashboard
  runs. Every change is a read-modify-write under its own sidecar lock
  (`core.SidecarLockPath`), written whole with `WriteFileAtomic` (`UpdateCredentials`,
  `UpdateInstanceCredentials`). A file that does not parse is never written over (the error
  names the line only, never content); a newer `version` is refused. Empty entries are dropped;
  a new file that would be empty is not written. Each change logs its version (a short
  SHA-256) and what changed, never a value.
- **Moves with the backups.** `MoveCredentials(from, to)` merges an entry into another
  (a clash of password or place is an error). It runs where the backups move: a restore or takeover with `--move-backups`
  (`engine/instance-replace.go`, with its undo), removal (the entry follows the folder put
  aside, and back on undo; removal with the backups drops it), and recovery (the entry of a
  given credentials file is kept for the new instance). An instance made from a snapshot that
  takes over its encryption gets a copy of the key in its own entry (`ShareKey`), so removing
  the instance it came from leaves the key. Uninstall keeps a non-empty file
  (`keepCredentialsFile`, with a decision line and a warning) and removes an empty one.
- **Given files.** `backup.AddCredentialsFile` reads another installation's file for the run,
  read only: `--credentials-file` of `instance new from-backup`, the recovery API's
  `credentialsFile`, and the scanned folder's own file. `GivenCredentialsOf`, `GivenPlaceAt`
  and `FillFromGiven` take a password, place or key from them, then from this work folder's
  own file as it is at that moment (the entries a removal kept, under
  `<internal>.removed-<stamp>`, so a removed instance's kept backups are recovered on the same
  machine); logins given in files win. Given this work folder's own file, `AddCredentialsFile`
  only names its entries; a file given again at the same path is read again. In the dashboard
  a request that may give files (recovery scan and run, restore, replace, duplicate) opens
  `backup.GivenForRequest()` and ends it when it answers: the given credentials and key files
  are for that request only (`core.Scoped`), also while other requests run, and are forgotten
  with it. On the command line they last for the run.
- **Never elsewhere.** Restic gets secrets as 0600 password files, `--env-file`s and mounted
  key files that are removed afterwards; age keys are parsed in memory. The file is in no
  snapshot, archive, duplicate, parcel, support bundle or history (`HistoryNeverTrack`);
  `IsSecretFile` makes the file explorers show only `SecretFileHint`.
- **Where it is not.** The OTP key stays in the instance's `.env` and each set's
  `.secrets.env`. SSH host keys of SFTP servers stay in `archive-known-hosts` in the kind's
  folder: they are public, ssh appends to the file, and the restic container needs it as a
  writable mount (`ArchiveKnownHostsFilename`).
- **A copy for safekeeping.** The saved version (`CredentialsVersion`, the SHA-256 of the file)
  is recorded in `.chemorc-credentials-saved` (`MarkCredentialsSaved`, `CredentialsSavedFilename`:
  0600, its own lock, never chem_orc.yml), never a secret.
  `CredentialsUnsaved` drives the CLI's notice after a command that changed the file
  (`noticeCredentialsChanged` in `cli/root.go`'s `Execute`, nothing in quiet mode), `system
  maintain credentials status|copy|acknowledge` (`CopyCredentials` writes 0600 with
  `O_EXCL`) and the dashboard's notice: `credentials` in `GET /api/system/info`,
  `GET /api/system/credentials`, `POST /api/system/credentials/download` (an attachment with
  `Cache-Control: no-store`; it changes nothing, but as a GET any local page could make the
  browser fetch it; gate-exempt) and `POST
  /api/system/credentials/acknowledge {version}` (409 when the file changed since; gate-exempt).
  `CredentialsLossWarning` is the one text of the warning.
- **Kept entries.** An entry of a folder that is no instance (`KeptCredentials`: the logins
  `keepNeededCredentials` keeps under `<internal>.removed-<stamp>` for the backups a removal with
  `--with-backups` leaves: remote places, a chosen archive folder, encrypted sets in a chosen
  snapshot folder; the former place `RemoveLocationKeeping` keeps when the backups go back to
  this computer, with its password and, for snapshots, the backup keys; an entry that moved
  with kept-aside backups; all named by `Credentials.KeepAside`) is dropped only by `ForgetCredentials` (`system maintain credentials forget`), through
  `UpdateCredentials`, so the copy notice fires. It refuses an instance's entry
  (`ErrCredentialsOfInstance`) and one whose folder `instances/<key>` exists
  (`ErrCredentialsBackupsKept`: the backups kept aside can't be opened without it; a removal's
  undo happens inside the command, so no entry waits for one). The dashboard lists them in
  `KeptLoginsPanel` (Instance page, Installation) with a *Forget* button and a question that
  states the consequence; its answer carries the file's status, which brings the copy notice back. The list shows the location through
  `RedactText`, kinds of places and counts, never a secret. `GET /api/system/credentials/kept`
  lists them, `POST /api/system/credentials/forget {key}` drops one (404 no such entry, 400 an
  instance's, 409 backups kept here need it); it takes the operation gate, since it is not a
  private-file note like `acknowledge`.

### Snapshot (`engine/backup/backup.go`, `TakeSnapshot`/`InstanceSnapshot`)

The everyday backup: runs the instance's own bundled `chemotion backup` container
command (in a one-off `eln` container) to produce `pg_dump` (`.sql.gz`) and
`tar` (`.data.tar.gz`) archives inside the container's mounted `/backup` directory,
and renames them in the instance's backup folder into one **snapshot set**:
`<internal>-<elnVersion>-<YYYYMMDD-HHMMSS>` plus `.sql.gz`, `.data.tar.gz`,
`.folder.tar.gz` (the instance folder: compose files, `shared/`, `services/`, without
`BackupExcludedFolders` and `shared/log`, written by a busybox container),
`.settings.yml` (the instance's section of `chem_orc.yml`, which holds no backup
secret), `.logs.tar.gz` (every set
whose instance has containers: `WriteLogsArchive`, the last `ContainerLogTail` lines of each
container's log, redacted, `<service>.log`; best effort, never used by a restore), `.compose.tar.gz` (every set,
`WriteComposeArchive` in `engine/backup/archive-files.go`: the three compose files
as they are and `compose.config.yml`, the output of `docker compose config --output`
into a private scratch file, so neither Compose's warnings nor the resolved secrets pass
through the command log; a failing `config` is a warning only) and `.installation.yml`.
A set is **full** (`SnapshotInfo.Full`, `SnapshotSet.Full()`) when it has the dump, the
data, the folder and the settings; only full sets can be restored
(`NotRestorableReason` says what a set lacks). chemOrc owns these names:
`TakeSnapshot` takes the stamp once (host clock) for the whole set; the container's
own file names (its clock, which may be another time zone) only serve to find its
new files, by listing `/backup` before and after the run — leftovers of earlier
runs are left alone, and two new files of one kind fail the snapshot. `portion`
is `full` (`PortionFull`, the default) or `db` (`PortionDB`: the dump and its keys,
for manual use; not restorable). The containers
write as root, 0644 — a dump readable by every local user — so `claimFiles` first
hands the new files to the invoking user, mode 0600 (`chown`/`chmod` in a busybox
container; only `chmod` where they are already the user's, as with rootless Docker
or Docker Desktop); a file that is still not the user's is copied into a new one
that is, rather than renamed. A file is moved
by rename, or else copied to a hidden `.partial-` name, renamed into place and only
then removed at the source; if it can't be moved the snapshot fails and the file
stays where it is (the only copy is never deleted). A failed snapshot removes the
files of its set written so far, so it leaves no partial set. `TakeSnapshot`
returns the set's paths, which duplicate uses instead of "the newest set"; under
`--dry-run` it writes nothing. The database is started for the dump and, if it was not
running before, stopped again afterwards. A snapshot with a dump also writes
`<prefix>.secrets.env` (0600, `KEY=value`): `OTP_SECRET_KEY`, `SECRET_KEY_BASE` and
`CONVERTER_SECRET_KEY`, read from the instance's override (`InstanceSecrets`). The ELN
encrypts users' 2FA secrets with `OTP_SECRET_KEY` and wipes them when started with
another key, so `InstanceRestore` loads the set's keys (`details["secrets"]`, else the
file next to the dump) into `details`, where `WriteOverrideCompose` takes them for the
new override; keys already in `details` win (duplicate sets a new `SECRET_KEY_BASE`).
Every moved file is integrity-checked
(`VerifyBackupFile` — reads the whole gzip stream; a dump must pass `verifyPgDump`, the
check `RestoreDB` makes, ending with pg_dump's "PostgreSQL database dump complete" trailer, because the image's
backup script pipes `pg_dump` into `gzip` without `pipefail` and a failed dump still
exits 0; a tar archive must have valid headers and at least one entry) before being
trusted; a corrupt/truncated write fails the whole snapshot rather than silently
registering a broken backup.

`engine/backup/snapshot-manager.go`'s `GetSnapshotsInfo` groups files by timestamp
(regex-parsed from the filename) into `SnapshotInfo` records and applies the
retention policy: keep everything from the last 7 days; beyond that, at most 2 per
calendar week (7–30 days old) and 1 per calendar month (30+ days old); the newest
restorable snapshot is always kept. Weeks and months are the calendar's, never counted
back from now: counted ones move along with the day, and each prune would drop the
sets about to reach the next one. The ELN version in a file name may itself contain
`-` (`4.0.2-rc1`): the stamp is anchored to the end of the name and the version is
whatever lies between the instance name and the stamp. `PruneSnapshots` deletes
everything not marked `Keep`.

### Restore by replacement (`engine/instance-replace.go`)

A restore never writes into the instance it restores. `InstanceReplace(givenName,
ReplaceOptions)` makes a **new** instance from a full snapshot set and hands it the
old one's address and port; the old instance is turned off, renamed
`retired-<name>-<YYYYMMDD>` (`RetiredName`, numbered when taken) and marked retired
(`core.Retired{Since, ReplacedBy}`, key `retired` in its section). This one path
is `instance backup restore`, the rollback of a failed upgrade (the newest full
snapshot) and, via `backup.ArchiveToSnapshotSet`, the restore of an archive. Nothing
restores into an existing instance.

Order, each step pushing its undo on an `undoStack` that runs last-in-first-out when a
later step fails (`catchFatal` turns a `LogFatal` into an error so the undo still runs):

1. Choose the set (`ChooseFullSnapshot`) and check free space (three times the
   compressed size of dump, data and folder). Names, then a dry run returns here.
2. Stop the old instance if it was up (undo: start it again); undo: refresh the proxy.
3. Rename its section to the retired name, mark it, move the selection (undo: give the
   name back, unmark, restore the selection, write the config).
4. Remove its scheduled jobs (undo: `RestoreScheduleOfInternal` puts them back).
5. `InstanceRestore` into the new instance with the old address, the proxy routing the old
   one has now (`DetailNoProxy`, whatever the set says; an instance made from a backup
   takes the recorded one only at the same address), the set's settings
   and keys (`DetailCopiedFrom` = the retired name) (undo: `RemoveInstance(new)`).
6. With `MoveBackups`, `moveBackupFolders` renames the set files from the old
   internal-name prefix to the new one and moves `archive/`; the `resticPassword` key
   moves too (undo: move back).
7. With `MoveSchedules`, the schedule is set on the new internal name.
8. Refresh the proxy, start the new instance (`replaceStart`). A start that fails
   here undoes everything: the old instance has its name, backups, schedules and
   state back, and runs again if it ran.
9. `PortingSummary` lists the changed names (internal name, containers, volumes) for
   scripts; with `RemoveRetired` the retired instance is removed (backups kept).

Seams for tests: `replaceStart`, `replaceStop`, `replaceRefreshProxy`, `replaceNow`.
`TestInstanceReplace_UndoesEverythingOnFailure` injects a failing start and checks
config, backups, archive and crontab are byte-identical afterwards.

A retired instance stays off: `on`/`restart` refuse it without `--force-retired`, the
API answers 409 with `retired` unless `?forceRetired=true`, the proxy leaves it out,
all-instances jobs skip it, and `system maintain cleanup` suggests removing it
(`ListRetiredCandidates`, with the space its volumes and images free).

`InstanceRestore` (`engine/instance-restore.go`) creates the new instance: it verifies
every file first (`verifyPgDump`, `VerifyBackupFile`), loads the dump in one
transaction (`RestoreDBFromFile`: `psql -X -q -U postgres -d chemotion -v
ON_ERROR_STOP=1 -f -`, the dump streamed through a Go `gzip.Reader` between `BEGIN`
and `COMMIT`, so that a stream cut off halfway is rolled back), extracts the data archive and the folder archive, and tears the new
instance down on any failure after it exists. `instance new from-backup` and duplicate
use it directly.

The folder archive may come from another computer or a remote place, so `CheckFolderArchive`
(`engine/backup/folder-check.go`) reads it to its end before the new instance is made, and
again before it is extracted. It refuses a damaged archive, an absolute name or one with `..`,
a hard link to such a name, an entry that would be written through a link of the archive, and
devices and fifos. Links pointing out of the folder pass: a real folder can hold an admin's own.

`FolderRestoreScript` extracts into a temp folder in the instance's folder, which goes on every
exit. It drops the compose files and the contents of `shared/backup` and `shared/log`, and stops
before any change where the instance has a file and the archive a folder, or the other way
round. Then it copies, and only after that removes what `shared/` and `services/` hold beyond
the archive, so a copy that fails has removed nothing; it says the folder was partly restored,
and the restore removes the instance. The folders are not swapped whole: that would replace
the kept folders and compose files too.

### Restic archive (`engine/backup/restic.go`)

A separate, opt-in **incremental** archival mechanism (distinct from the day-to-day
snapshot mechanism above) using containerized `restic` against a repository stored
at `instances/<internal>/archive/`. Each instance gets its own randomly-generated restic
repository password, created by the first archive and saved to the credentials file
(`archive_password` of the instance's entry, `GetResticPassword`) *before* `restic init`
runs; no other copy is kept. A
password is never generated for a repository that already exists (its `config` file is
there): a new one could not open it, so a missing key is an error that says to put the
original back. The password reaches restic as a 0600 file in the archive folder, mounted
read-only and passed with `--password-file`, and removed afterwards — never in the docker
argv (visible in `ps`, logged in debug mode). Listing and pruning never create a
repository; restic's own output is shown when it fails or when the snapshot list can't
be parsed.

`ResticBackup` first runs a DB dump (same `chemotion backup` container path as
snapshot, `BACKUP_WHAT=db`), takes the dump file that run wrote (never a leftover) and
verifies it (`verifyPgDump`), then runs one `restic backup /archive` with every part mounted read-only,
and removes the dump afterwards (also when archiving fails). Every snapshot has this
layout (constants `ResticArchive*` in `core/constants.go`):

| path in the snapshot | content |
|---|---|
| `/archive/instance/` | `instances/<name>/`: compose files (with `OTP_SECRET_KEY`/`SECRET_KEY_BASE`), `shared/`, `services/`; without `shared/log` and the `/backup` dump folder |
| `/archive/db/chemotion.sql.gz` | the database dump taken just before |
| `/archive/data/` | the ELN data volume — whatever `eln` mounts at `/chemotion/data` (attachments, images); its real name comes from `compose.orc.yml` |
| `/archive/installation.yml` | a copy of the installation's key |
| `/archive/compose.tar.gz` | the compose files and `docker compose config` (`WriteComposeArchive`, as in a snapshot set), written to a private scratch folder and removed afterwards |
| `/archive/logs.tar.gz` | the tails of the containers' logs (`WriteLogsArchive`, as in a snapshot set), when the instance has containers |

Not archived, deliberately: the database volume (the dump is its consistent copy; the
files of a running postgres are not), the app volume `chemotion_app` (rebuilt from the
eln image; upgrade and reset remove it for that reason), and the spectra volume (scratch
space that spectra and msconvert exchange files through). Snapshots get `--host
chemorc-<name>` so restic finds the previous one as parent. Then `ResticBackup`
**immediately runs `restic check`** against the just-created backup
and fails loudly if the integrity check doesn't pass — the design deliberately
surfaces a corrupt archive at creation time rather than letting it be discovered
during a restore.

An archive is restored by turning it into a full snapshot set
(`ArchiveToSnapshotSet`): the ID is checked (hex, 8–64 characters; the snapshot exists,
is unambiguous and holds exactly `/archive`), the archive is restored with `--verify`
into `instances/.<name>.restic-stage` beside the instance folders, checked (a
`compose.yml`, a data folder, a dump that passes `verifyPgDump`), and a busybox
container (`archiveSetScript`) packs data and folder into the set's files under a new
stamp. The staging folder goes afterwards; a failure leaves no partial set. The set is
then restored by replacement ([Restore by replacement](#restore-by-replacement-engineinstance-replacego)). `ResticPrune` forgets the archives past the retention of their place, the same rules as for snapshots.

#### Backups at a remote place (`engine/backup/remote-place.go`, `engine/backup/remote.go`)

An instance's snapshots and archives can each have one remote place, any restic location
of `core.RemoteBackends` (S3, SFTP, REST server, Azure, Google, B2, Swift), kept besides
or instead of the instance's own folder (`RemotePlace.Local`). The design in short:

- **Two kinds, one shape.** Both places are a `RemotePlace` opened with the archive
  password. The snapshot place holds each set as one restic snapshot tagged
  `RemoteSnapshotTag` and its stamp (paths below `RemoteSnapshotMount`); the archive place
  holds untagged archives. A location holding the other kind is refused.
- **Both places, one history.** Archives kept here and there are made here and copied with
  `restic copy --from-repo` (the remote repository is made with `init --from-repo
  --copy-chunker-params`, so the copy deduplicates): no second dump. Snapshots kept here
  and there are taken here, and the run sends the very set it took (`sendPending`); no
  second snapshot is ever taken for sending. Kept only there, the backup folder is where a
  set waits: it is sent and then removed here. In both modes a full set that is not at the
  place yet, and that the place's retention takes (`pendingSets`), is the only copy: the
  local prune keeps it past the retention (`keepUnsent`, `SnapshotInfo.Unsent`). Kept only
  there, the list presumes every set here waits (without reading the place);
  `MarkSnapshotsWhere` and `PruneSnapshots` settle it with what is there (`snapshotsAtPlace`,
  bounded by the where-marks' timeout). The prune of a place it can't read keeps every set
  the place would take. A set the place's retention would never take (the catch-up never
  sends it) is outdated: it follows the retention here, and no warning names it. Archives
  kept only there are made there.
- **One run, every place; catch-up.** There is no sending job: the snapshot and archive
  runs (`InstanceSnapshot`, `InstanceArchive`) write to each place of their kind. Each run
  also sends what is here and not there yet (`pendingSets`, `pendingArchives`): a set
  counts as there by its stamp, an archive by its host and time (restic copy keeps both).
  What the place's retention would prune at once, marked among all of them, is not sent,
  so a set or archive pruned there is not sent again. Database-only sets never go. A send
  prunes nothing. A set there carries its stamp's time, not the time of the send.
- **Where-marks.** `snapshotsWithin` reads the place with `restic snapshots --no-lock`
  (no stale lock when it is ended) under `timeout`, bounded by `core.BackupWhereTimeout`;
  restic ended that way (`core.TimeoutExitCode`, `resticEnded`, `core.SIGTERMExitCode`) is a
  `WhereTimeoutError`, as is no answer in time.
- **One look for the two lists of a page.** The dashboard asks for the list here (with its
  where-marks) and the list there separately; both use the same look at the place
  (`engine/backup/shared-listing.go`), while it runs and for `core.BackupSharedListingFor` after
  it. A failed look isn't kept, and any restic command that may change a place drops it. Only the
  `…Shared` functions use it, to show a list: what sends, prunes or fetches always looks itself.
- **A place stored before `Local` existed** has no such field and means "only there": the
  archives of such an instance keep working unchanged, without a migration.
- **A prune per place.** Each of `BackupPlaces` is pruned by a scheduled job of its own
  (`core.SchedulePruneJobs`; the snapshots here keep the job name `PRUNE` and the record key
  `prune`); a run never prunes. A place removed takes its prune off the schedule
  (`dropRemotePrune`); a prune of a remote place the instance lacks is refused when it is set,
  and dropped with a decision line when a schedule is moved (replace without the backups,
  `SetScheduleOfInternal`) or recreated by a recovery (`WithoutUnplacedRemotePrunes`, with a
  warning), so the rest of the schedule still applies. The prune of
  the archives here leaves archives kept only at the remote place alone; the prune of the
  remote place prunes them. `core.SchedulePruneDefaults` is the period a prune starts with
  (the archives weekly: `forget --prune` rewrites packs).
- **Retention per place.** `markRetention` counts full sets and the others (database-only
  dumps) apart, each with its own weekly and monthly places. Each of `BackupPlaces` may have its own
  retention under `backup_retention_places`; without one it follows `backup_retention`. A
  remote prune classifies like a local one and runs `restic forget <ids> --prune`.
- **Restore from there** fetches the set into the backup folder (`FetchRemoteSnapshot`) or
  makes the archive into a set, then goes the usual way of a replacement.

- **The place is kept in the credentials file.** `places.<kind>` of the instance's entry
  holds the location, the variables restic reads, the key file's content and whether the
  kind is kept here too (`readPlace`, `savePlace`, `removePlace`). It moves with the
  instance's backups (below); it is in no archive, duplicate, snapshot set or support
  bundle, and the file explorers show only how to see it.
- **Credentials only through files.** The CLI reads `--storage-logins-file`,
  `--storage-key-file` and `--archive-password-file` itself; no flag takes a secret as a
  value, and the prompts for logins stay out of the debug log (`storageLoginPrompt`).
  Restic gets them as an `--env-file` and a mounted key file, both 0600 and removed
  afterwards, never in the docker argv.
- **Try before store.** `CheckLocation` runs a read-only `restic snapshots` (with
  `--no-lock`); `SetLocation` repeats it, makes the repository when there is none
  and only then writes the file. A failure stores nothing.
- **Stored values never go to another server.** An empty value means "keep the stored one"
  only for the same kind of storage on the same server (`sameStorage`); a changed address
  drops all of them.
- **One place per instance.** Two instances at one location are refused; archives of
  another instance there are taken over only when confirmed (`ErrArchivesOfOthers`), since
  a prune of one would delete the other's.
- **restic's exit codes** tell the cases apart: 10 (no repository there yet), 12 (the
  password does not open it, `ErrArchivePassword`) and 130 (`timeout` ended it, so
  restic's retry reason is reported instead of a hang).
- Backups made in the folder before a place was set stay there; with both places, the
  archives reach the remote place at the next copy.
- A recovery (`RecoverySourcesAt`, `RecoverySourcesAtSnapshots`) lists the instances at a
  location from the host names there; `KeepRecoveredPlace` makes the rebuilt instance
  keep using it, for either kind: the place's password becomes the instance's (refused when a
  repository here was made with another), the kind's folder is made, and snapshots are kept
  here too while archives keep the place's choice. `RemotePlaceRepo(givenName, kind)` is the
  repository at an instance's place of a kind.

### Scheduling (`engine/backup/schedule.go`)

Optional scheduling for snapshot/prune/archive through `core.Sched`, the
`Scheduler` of the host (`core/scheduler.go`), selected by `runtime.GOOS`; the
backup jobs, the telemetry job and the installation's daily check all use it, and a test
swaps it (`SetSchedulerForTest`).

- Linux/macOS: `crontabScheduler` reads and rewrites the current user's crontab
  (`crontab -l` / `crontab -`) with clearly delimited, chemOrc-managed blocks
  (`# BEGIN CHEMORC <JOB> FOR <instance>` / `# END ...`) so hand-written crontab entries
  around them are left untouched. Cron expressions are validated with an explicit character
  allowlist (digits, `*`, `,`, `-`, `/`) rather than trusting user input into a
  shell-invoked `crontab -`. A change is a read and a write of the whole crontab, which is one
  per user, so both happen under a lock file of the user's, not of a work folder:
  `chemorc/crontab.lock` in the user's cache folder (`os.UserCacheDir`, mode 0700; it stays
  after the lock is released and after an uninstall, as other work folders may use it).
  chemOrc waits up to 10 s for it and then fails. Where no lock can be had (no cache folder,
  as under a cron without `HOME`, or one that can't be written or locked), it changes the
  crontab without one; a dry run takes none.
- Windows: `schtasksScheduler` (`core/schtasks.go`) keeps one Task Scheduler task
  per job, `\chemOrc\<installation id>\<JOB>.<owner>`, made with the built-in `schtasks.exe`
  through `core.ExecCommand`. A task is made from an XML definition
  (`schtasks /Create /XML <temp file> /TN … /F`; the file is UTF-16 LE with a byte order mark,
  removed after the call), never with `/TR`, which is limited to 261 characters, less than a
  real path and a prune command need. `/Delete /F` removes, `/Query /FO CSV /NH` lists the
  folder, `/Query /TN … /XML` reads a time back. The cron expression is translated
  (`parseTaskSchedule`: a single minute, a single hour or `*`/`*/N`, a single weekday or day of
  the month; anything else is refused up front) into a `TimeTrigger` with a `Repetition`
  (hourly) or a `CalendarTrigger` (`ScheduleByDay`, `ScheduleByWeek`, `ScheduleByMonth`), and
  `CronFromTaskXML` reads it back exactly (round-trip tested). The action (`TaskXML`) is
  chemOrc itself with the arguments `--scheduled <args>`, every value double-quoted
  (`taskArguments`), and `WorkingDirectory` set to the work folder. There is no `cmd.exe` in
  between: virus scanners distrust a task that runs a shell, and rules that allow a program by
  its publisher see chemOrc. A task can't set an environment variable, so `--scheduled` stands
  for `CHEMORC_INVOKED_BY=cron`: `core.TakeScheduledRunArg` turns it into that and takes it out
  of `os.Args` before anything reads them (it is no cobra flag). What the Task Scheduler would
  misread is refused: a `"`, a line break, a backslash at the end of an argument, and two `%`
  in one value (the text between them is a variable to it). Tasks run as the user
  who made them, only while they are logged on (`LogonType` InteractiveToken, no stored
  password, least privilege).
  Uninstall removes the installation's whole folder of tasks. An unstubbed `schtasks` call
  panics under test (`schtasksUnderTest`); tests use `coretest.UseFakeSchtasks`.

`chem_orc.yml` (`backup_schedule`) stays the source of truth; where a scheduler can't read a
time back, `GetBackupSchedule` fills it from the record.
Each job's chemOrc arguments come from `backup.ScheduledBackupArgs` (`instance backup snapshot`,
`instance backup prune … --force`, `instance backup archive`, all `-q`); `TestScheduledBackupJobsResolve`
(cli) checks them against the real command tree — they were once generated as
nonexistent `instance …` commands and every scheduled job failed silently.
`cronCommand` single-quotes every value and escapes `%`, which cron would otherwise
turn into a newline.

The **all-instances schedule** (`GetAllInstancesSchedule`/`SetAllInstancesSchedule`,
`--all-instances`, the API's `/system/backups/schedule`) and the prune of every instance are **not
offered** (`core.AllInstancesUpkeep`): the flag is hidden on `prune` and `schedule`, and both, and the
API's `prune-*` jobs, answer `ErrAllInstancesUpkeep`. What is scheduled already is still shown and can
be turned off. The schedule is one set of blocks named
`all-instances-<installation ID>` (`AllInstancesCronName`, so work folders sharing a
crontab don't collide), running `ScheduledAllInstancesArgs` (`… --all-instances -q`).
`SnapshotVerify` adds `--verify` to the snapshot job (`withVerify`); it is recorded beside the
cron expressions in `backup_schedule` (`snapshot_verify`), since the crontab holds only command lines.
The CLI's `forEachInstance` runs a job for every instance but retired ones and those
never turned on, goes on after a failure and ends with one summary; the history
records the instance as "all instances". A restore moves an instance's own blocks
(`ScheduleOfInternal`, `SetScheduleOfInternal`).

### Snapshot encryption (`engine/backup/encryption.go`)

Per instance and off by default, a snapshot set can be encrypted with
[age](https://age-encryption.org) (`filippo.io/age`, v1.4.0). Restic archives need nothing:
restic always encrypts them with the archive password. The user-facing side is in
[Backups](../instance/backups.md#encrypting-the-snapshots) and [Security](../reference/security.md).

**Constants** (`core/constants.go`, the "Backup encryption" block). `BackupEncryptionFormat`
(`age`) and `BackupEncryptionAlg` (`mlkem768x25519`: age's hybrid post-quantum `age1pq1…`
recipients; age's classical X25519 keys are never made) name the format and the algorithm. `BackupAgeMinVersion` is the standalone `age` that can
decrypt the hybrid keys (the docs quote it). `BackupEncryptedSuffix` (`.age`),
`BackupManifestSuffix` (`.manifest.yml`), `BackupKeyFileMode` (0400, an exported or shipped
key), `BackupKeyFileSuffix` (`.age-key`), `BackupKeyIDLength` (12) and
`BackupKeyLossWarning` (the one text of the warning, verbatim everywhere: on, `backup list`,
the dashboard, the first archive password, the docs).

**Record and key.** `instances.<name>.backup_encryption` in chem_orc.yml (schema.json) holds
`enabled`, `algorithm`, `recipient` (the public key) and `key_id`: the first
`BackupKeyIDLength` hex digits of SHA-256 of the recipient (`KeyIDFor`). The secret key is an
age identity, as `age-keygen` writes it, kept in the credentials file under
`backup_keys.<key id>` of the instance's entry (`storeKey`, `StoredKey`; `removeKey` only
drops a new key whose record could not be written), never inside `backup/`. Re-keying
(`on --new-key`) leaves old keys where they are, and uninstall keeps the file. A key that
must be a file for a moment (the remote duplicate ships one) is a 0600 temporary file,
removed afterwards.

**Switching** (`EncryptionOn(givenName, newKey)`, `EncryptionOff`, `GetEncryptionStatus`,
`ExportKey`). `on` reuses the instance's key when it is stored, else (or with `newKey`)
makes one; `off` changes the record only. Neither touches existing sets. Both log a decision
line (`backup encryption`, choice, key id, algorithm), and `--dry-run` changes nothing.

**Writing a set.** `TakeSnapshot` (and `ArchiveToSnapshotSet`, through `encryptStoredSet`)
writes the plain set as before, verifies it, and then `encryptSet` encrypts every part in
place (`encryptFileInPlace`: `<file>.age` written beside it, the plain file removed) and writes
the plain manifest `<prefix>.manifest.yml` (`SetManifest`: instance, stamp, ELN version,
format, algorithm, recipient, key id). A failure removes the set, as a failed snapshot leaves
none. The manifest is a member of the set (`SnapshotSet.Manifest`, `SnapshotInfo.ManifestFile`)
so prune removes it with the rest. A restore that moves the backups (`moveBackupFolders`) and
a recovery that copies them (`copyRecoveredBackups`) rename the set and record the new
internal name in its manifest (`SetManifestInstance`); the scan takes a manifest's owner from
its file name (`ManifestOwner`).

**Reading a set.** Every reader opens set files through `OpenSetFile` / `ReadSetFile` /
`DecryptSetFileTo` and names them through `SetFileFor` / `PlainName`, so plain and encrypted
sets (and old plain sets) take one path. Decryption streams; age authenticates every chunk,
and `authReader` turns a failure part-way into "damaged or cut short". The keys come from the
**keyring**: the keys in the credentials file, the key files given for this run (`AddKeyFile`,
the CLI's `--key-file`, the API's `keyFile`; never stored) and the keys of the credentials
files given for this run (`AddCredentialsFile`: `--credentials-file`, the API's
`credentialsFile`, a scanned work folder's own file). `RequireKeys(files...)` runs before a restore,
replace, duplicate or recovery changes anything and returns `MissingKeyError{KeyID}`; a key
that doesn't fit is `WrongKeyError`. The CLI's `ensureBackupKeys` asks for a key file
interactively and names the key id and `--key-file` in quiet mode. The remote duplicate ships
the set's manifest and its key to the staging folder and passes `--key-file` there.

**API and dashboard.** `GET/POST /api/instances/:name/backups/encryption`
(`api/backup-encryption.go`): the status (the key id, whether it is stored, the warning;
**never** key material, so there is no export endpoint), and `{enabled, newKey,
iUnderstandKeyLoss}`, where `on` without `iUnderstandKeyLoss` is a 400 carrying the warning. A
restore, replace or duplicate whose key is missing answers **422** with `missingKeyId`
(`restoreError`; not 409, which the dashboard reserves for "another operation is running");
the dashboard (`postWithKeyFile` in `instance-actions.js`) asks for a key file path and posts
again with `keyFile`. The Backup Manager's "Snapshot Encryption" card and the snapshot table's
Encryption column read the status and `SnapshotInfo.encrypted`/`keyId`/`keyPresent`.

**Never in a log.** No log line carries key material: lines name the key id and the file. The
secrets scan (`engine/log-secrets_unix_test.go`, `backupKeyFlows`) runs on, export, a given key,
a decryption, a new key and off, and fails on any `AGE-SECRET-KEY-` it finds. As a second
guard, `RedactSecrets` and the log file writer (`plainLogWriter`) replace an age secret key
with `AGE-SECRET-KEY-<redacted>`.

**Swapping the format.** The format is confined to `encryption.go`:
`newIdentity`, `parseRecipient`, `parseKeyFile`, `encryptFileInPlace` and `decryptor` are the
only places that call age. A new algorithm within age is a new `BackupEncryptionAlg*`
constant, a case in `newIdentity`/`algorithmOf`, and the version in `BackupAgeMinVersion`.
Another format needs a new `BackupEncryptionFormat` value and suffix, a dispatch on the
manifest's `format` in `OpenSetFile`, and must keep reading `age` sets: sets made today stay
restorable with the key they were made with. Update [Security](../reference/security.md), [Backups](../instance/backups.md) and the
tests in `encryption_test.go` with it.

## Talking to Rails: `RunRailsCommand` and the user-management commands

`engine/instance-users.go`'s `RunRailsCommand` is the one bridge between chemOrc and the
Chemotion ELN application's own Ruby/Rails code: it runs `docker compose exec ...
bundle exec rails runner <script>` with a JSON payload piped over stdin (so
user-supplied values like names/passwords/emails never appear as command-line
arguments or get string-interpolated into the Ruby script itself). `rails runner`
boots the *entire* Rails environment before running the given script, which prints
its own boot noise to stdout (cron scheduling, Postgres extension checks,
deprecation warnings) ahead of the actual output — every script passed by any
caller here is written to do exactly one final `puts` of its result, so
`RunRailsCommand` takes only the **last line** of combined output, insulating every
caller from having to parse (or accidentally pattern-match against) Rails' own
noise. This one-line convention broke once in the other direction too: a caller's
parsed output got corrupted by boot-log noise before this last-line convention was
introduced.

`CreateUser`/`UpdateUser`/`GetUserDetails`/`ListUsers`/`UnlockUser`/`ResetTwoFactor`/`DeleteUser` are
all thin wrappers: build a small embedded Ruby script, JSON-marshal the arguments,
call `RunRailsCommand`, and parse the one-line reply. Every action on an existing user
puts the same finder (`userFinderScript`) in front of its script: the key (an address or
an abbreviation) goes in by stdin, never into the script; an address is matched as given,
else in lower case, an abbreviation as given, else regardless of case; only people and
admins count (groups do not). The finder answers `{"found": [...]}` and stops unless
exactly one user matches, so no action ever guesses: `FindUser` and the others return
`ErrUserNotFound` or an `*AmbiguousUserError` (the matches), which the API maps to 404 and
409. Callers that make several changes find the user once and go on by the address found,
as an abbreviation change would otherwise lose the user.

`ResetTwoFactor` clears the flag, the secret (`otp_secret`), `otp_backup_codes` and
`consumed_timestep` through the ELN's model, with its checks: the ELN reuses an existing secret when
a user turns two-factor sign-in on again. A secret that the ELN can't decrypt any more is dropped
first by the ELN's own `discard_undecryptable_otp_secret!`, as the model can't be saved with it.
