# CLI, dashboard and API parity

Every feature is reachable from the command line, the dashboard and the HTTP API, or an
entry below says why one side doesn't have it. The CLI is the reference: its commands are
what the pages for users and `docs/cli` describe; the API routes (`api/api.go`) are what the
dashboard calls (`frontend/src`). The Dashboard column names the rail tab (Instance, Backups, Services, Users,
Logs, Consoles, Help, All Instances, Workspace File Explorer, Plugins, Isolated Installations, Advanced) and the block on it; "Backups" is
the Backups tab. A dash means "not there, on purpose" (the reason follows
the table row) and **gap** means "missing, to be built". When you add a command, a route or
a dashboard control, add or change its row here; `TestParityMatrixNamesEveryCommand` fails
when a command of the CLI tree is neither in a row nor in the list of exceptions.

Routes are `/api/...`; `:i` is `instances/:name`.

### Instance lifecycle

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| List the instances | `system instances`, `instance check status --all` | `GET /instances` | instance picker |
| Switch the selected instance | `switch` | `POST /instances/:name/switch` | instance picker |
| Create an instance | `instance new fresh` (`--use`, `--port`, `--skip-service`, `--no-start`) | `POST /instances` (`use`, `port`, `skipServices`, `background`, `start`: absent, the instance stays off) | New instance, *Extra options* (the dashboard never starts a new instance by itself: *Start* once its images are there) |
| The ELN's admin account of a new instance instead of the default one, set up once it has started | `instance new fresh` (`--admin-email`, `--admin-first-name`, `--admin-last-name`, `--admin-password-file`; else asked, default no; the onboarding asks too) | `POST /instances` (`admin` with `email`, `firstname`, `lastname`, `abbreviation`, `password`; only with `background`; set up at the end of the setup with `start`, else after the first `POST :i/start` or `restart`; the result in `admin` (`pending`, `done`, `failed`) and `adminError` of `GET /instances/{name}/setup`) | New instance, *Admin account* (set up after the first *Start*) |
| Download the images of a created instance (and start it); retry a failed download | `instance new fresh` (in the foreground) | `GET`, `POST /instances/{name}/setup` | the notice at the top of the page, *Retry* |
| The optional services of a new instance, each with its purpose | the question of `instance new fresh` | `GET /system/optional-services` | New instance, *Extra options* |
| Compose sources for create and upgrade | the menu of `instance new fresh`, `instance upgrade` | `GET /system/compose-sources` (`for`, `instance`) | New instance and Upgrade, *Compose file* |
| Start, stop, restart | `on`, `off`, `restart` (`--force-retired`) | `POST :i/start`, `stop`, `restart` (a start that waits long for the ELN adds `logsHint` to `GET /operations/current`) | Instance, Operations, *Power* (the waiting screen links to the ELN's log) |
| Status, ping, statistics | `instance check status` | `GET :i`, `:i/ping` | Instance, header; Operations, *Ping* |
| Every instance at a glance: status, health, active users, optional services, backups | `instance check status --all` | `GET /system/overview`, `GET :i/health` | All Instances |
| Services, background jobs, disk space | `instance check status` | `GET :i/health` | Instance, header, *Health* |
| Remove an instance | `instance maintain remove` (`--force`, `--with-backups`; refuses the selected instance) | `DELETE :i` (`force`, `withBackups`; the selected one may go: the first instance that is not retired, by name, is selected afterwards; the only instance is refused) | Instance, *Danger zone*, *Remove instance* |
| Reset ELN's code (reset app volume) | `instance maintain reset` | `POST :i/reset` | Instance, *Danger zone*, *Reset ELN's code (reset app volume)* |
| Upgrade | `instance upgrade` (`--use`, `--pull-only`, `--prepare`, `--upgrade-only`, `--start`, `--no-backup`) | `POST :i/upgrade` (`use`, `action`, `startAfter`; `noBackup` = `--no-backup`, leaves out the snapshot of `all`) | Instance, Operations, *Upgrade* (the box *Take a snapshot first*) |
| Duplicate on this host | `instance new duplicate local` | `POST :i/duplicate` | Instance, Operations, *Duplicate* |
| Duplicate to another host | `instance new duplicate remote` | - | - (the ssh/scp steps and their prompts live in the CLI; a route needs them in engine first) |
| Copy files in and out | `instance maintain files ...` (`in`, `out`) | `POST :i/copy/in`, `GET :i/copy/out` | Workspace File Explorer |
| Console (psql, rails, shell) | `instance maintain console ...` (`psql`, `rails`, `shell`) | `GET :i/console/ws` | Consoles |

### Backups

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| Snapshot | `instance backup snapshot` (`--db-only`, `--verify`) | `POST :i/backup` | Backups |
| Archive (restic) | `instance backup archive` | `POST :i/backup` (type) | Backups |
| List snapshots, archives | `instance backup list` (`--type`) | `GET :i/backups` (`type`: snapshot, archive, restorable) | Backups |
| Where each backup is, and what is not sent yet | `instance backup list` (`--remote`): *here and there*, *there only*, *NOT YET SENT* | `GET :i/backups`: `where` on each entry (`here`, `there`, `both`, `unsent`; empty when the remote place could not be read or did not answer within `core.BackupWhereTimeout`) | Backups, the *Where* column of the list (the two halves joined by stamp, or by an archive's `key`) |
| Prune | `instance backup prune` | `POST :i/backups/prune` | Backups, *Delete Old Snapshots Now* / *Delete Old Archives Now* (asks for each place on its own) |
| Schedule and retention | `instance backup schedule` (`--snapshot`, `--verify`, `--archive`, `--keep-*`, `--default-retention`) | `:i/backups/schedule` (`snapshotVerify`), `:i/backups/retention` | Backups, *Schedule* (*Verify each scheduled snapshot*) and *How long they are kept* |
| Prune of each place on a schedule | `instance backup schedule` (`--prune-snapshot-local`, `--prune-snapshot-remote`, `--prune-archive-local`, `--prune-archive-remote`) | `:i/backups/schedule` (`prunes`, with `pruneJobs` and `pruneDefaults` in the answer) | Backups, *How long they are kept*, *Clean-up* of each place |
| All instances: run once | `--all-instances` of `backup snapshot`, `archive` | `/system/backups/run` (`job`: `snapshot`, `archive`); `/system/backups/schedule` shows, and turns off, a schedule that is still there | Backups: *Snapshot All Instances* and *Archive All Instances* |
| Restore by replacement | `instance backup restore` | `POST :i/replace` | Instance, Operations, *Restore from Backup*; Backups, *Restore* in a backup's row |
| Restore into a new instance from files | `instance new from-backup` | `POST /instances/from-backup` | Backups, *From Backup Files…* |
| Verify (read through) | `instance check backups`, `snapshot --verify` | `GET`, `POST :i/backups/verify` | Backups |
| Encryption on, off, status | `instance backup encryption ...` (`on`, `off`, `status`) | `GET`, `POST :i/backups/encryption` | Backups |
| Export the encryption key | `instance backup encryption key export` | - | - |
| Places of the backups | `instance settings backups snapshots ...`, `instance settings backups archives ...` (`show`, `set` with `--keep-local`, `test`, `both`, `remote-only`, `local`) | `GET`, `POST :i/backups/location` (`kind`: snapshot, archive), `POST :i/backups/location/test`, `POST :i/backups/location/local`, `DELETE :i/backups/location` (`kind`; kept only at the place: 409 `confirm: leaveOnlyCopies` until `leaveOnlyCopies=true`; the answer adds `keptKey` and `message`); `GET :i/backups/places` | Backups, *Where they are kept*, *At a remote place* |
| Folders of the backups on this computer | `instance settings backups snapshots folder`, `instance settings backups archives folder` (`--path`, `--default`, `--move`) | `GET :i/backups/folder?kind=`, `POST :i/backups/folder/check`, `POST :i/backups/folder` (409 `confirm: "move"`) | Backups, *Where they are kept*, *On this computer* |
| Send to the remote places | `instance backup snapshot`, `instance backup archive` (each run writes to every place of its kind) | `POST :i/backup` | Backups, *Full Snapshot*, *Archive* |
| List, prune the remote places | `instance backup list --remote`, `instance backup prune --remote` (`--type`) | `GET :i/backups`, `POST :i/backups/prune` (`type`: remote-snapshot, remote-archive) | Backups, the list (rows at the remote place) and *Delete Old ... Now* |
| Restore from a remote place | `instance backup restore --remote` (a stamp or an archive ID) | `POST :i/replace` (`remote`) | Backups, *Restore* in the row of a backup kept only there |
| Retention of each place | `instance backup schedule` (`--place` with `--keep-*`) | `:i/backups/retention` (`place`) | Backups, *How long they are kept*, each place |
| Recover from an archive location | `instance new from-backup --archive-location` | `POST /system/recovery/scan`, `POST /system/recovery/run` (`location`, `variables`, `keyFile`, `password`), `GET /system/recovery/storages` | Getting started (*Recover Instances*), Backups (*Recover a Whole Site…*) |
| Recover from a snapshot location | `instance new from-backup --snapshot-location` | `POST /system/recovery/scan`, `POST /system/recovery/run` (`kind`: snapshot) | Getting started (*Recover Instances*), Backups (*Recover a Whole Site…*) (*Snapshots at a bucket or server*) |
| Recover with a copy of the credentials file | `instance new from-backup --credentials-file` | `POST /system/recovery/scan`, `POST /system/recovery/run` (`credentialsFile`) | Getting started (*Recover Instances*), Backups (*Recover a Whole Site…*) (*Copy of the credentials file*) |

The key export is CLI-only: the key never travels over HTTP.

### Instance settings

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| Address and port | `instance settings address` | `GET`/`POST :i/address` | Instance, Operations, *Address* |
| Route the instance through chemOrc's reverse proxy, or keep it out at its own port (`no_proxy` in chem_orc.yml) | `instance settings address` (`--route`, `--no-route`, `--restart`); `instance new fresh --no-proxy` (else asked when a proxy is set up and the host name is public) | `POST :i/proxy-routing` (`routed`); `routed`, `noProxy` in `GET :i/address`; `proxy` in `POST /instances`; `publicHost` in `POST /system/address-check` | New instance, *Reach it through the reverse proxy*; Instance, Operations, *Address* |
| Check a web address as it is typed | the prompts for an address (prefilled `https://`, re-asked with the reason) | `POST /system/address-check` `{address}` -> `{ok, reason}` | the address fields (checked as you type, starting with `https://`) |
| Services: list, enable, disable | `instance settings services ...` (`list`, `enable`, `disable`) | `GET :i/services`, `POST :i/services/:service/source` (`source`: `here`, `elsewhere` or `off`), `POST :i/services/sources` (several, all or none), `toggle` | Services |
| A service from another server; ask it first | `instance settings services address` (asks the server, then for a confirmation) | `POST :i/services/:service/source` (`address`), `POST :i/services/:service/check` | Services, *Comes from* |
| Service image: change, roll back | `instance settings services ...` (`version`, `rollback`) | `POST :i/services/:service/version`, `rollback` | Services |
| Privileges | `instance settings privileges ...` (`minimal`, `standard`) | `GET`, `POST :i/privileges` | Instance, *Advanced*, *Minimal privileges* |
| Networks | `instance settings networks ...` (`shared`, `per-link`) | `GET`, `POST :i/networks` | Instance, *Advanced*, *Per-link networks* |
| ELN config files | `instance settings config ...` (`list`, `view`, `set`, `test-mail`, `delete`) | `:i/configs`, `:i/configs/file`, `:i/config/:kind` (POST takes an optional `section`, DELETE an optional `?section=`), `:i/config/:kind/sections` (`{"shared", "production"}`), `:i/config/:kind/image-keys` (the keys the image's file has, in all and per section: Reset or Clear) | Services, *Edit Settings File*; `.env`: Instance, *Settings File (.env)* |
| Welcome message on the ELN's start page | `instance settings config` (`view`, `set --file`, `delete`) with `welcome-message.md` | `GET`, `POST`, `DELETE :i/configs/file?filename=welcome-message.md` (`live` in the answer: no restart needed) | Instance, *Welcome Message* |
| Settings of the ELN's `.env` (accounts, e-mail, appearance, jobs) | `instance settings config set .env` (questions by group; with `--key` a warning when the ELN would not understand the value) | `GET`, `POST :i/env-settings` (`values`; the answer has the settings, `changed` and `wasRunning`) | Instance, *Settings File (.env)*, Edit, the form above *Other variables* |
| Test e-mail | `instance settings config test-mail --to`; the questions' *Send a test e-mail* (with the unsaved answers) | `POST :i/env-settings/test-mail` (`to`, `values`) | the E-mail group of that form, *Send a test e-mail* |
| Patches | `instance settings patch ...` (`list`, `add`, `available`, `revert`, `reset`; `--restart`) | `:i/patches`, `patches/add`, `available`, `feed`, `revert`, `reset`, `restart` | Instance, Operations, *Patches* |
| Parcel request | `system maintain parcel request` | `GET :i/parcel-request`, `parcel-request/targets` | Isolated Installations, *Parcel request* (on an air-gapped installation) |
| Users: list, create, update, unlock, reset two-factor sign-in, delete | `instance users ...` (`create --admin`; `describe`, `update`, `unlock`, `reset-2fa` and `delete` take `--user` or `--email`: an address or an abbreviation) | `:i/users`, `:i/users/:user`, `:i/users/:user/reset-2fa` (`:user` is an address or an abbreviation; 404 when none matches, 409 with the matches when several do) | Users, *Statistics* (with the abbreviation) and *Management* (search by name, address or abbreviation) |
| Secure the ELN's default admin account | `instance users update` | `PUT :i/users/:user` | Users, *Secure the admin account* (shown while the default admin exists) |
| Service logs, log dump | `instance check logs`, `instance check log-dump` | `GET :i/logs`, `:i/logs/dump` | Logs, service logs |

### System

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| Onboarding before the first instance | the bare interactive `chemOrc` (the first instance, every step, then the download; the proxy via `system plugins proxy configure`) | `GET /system/onboarding`, `POST /system/onboarding/:step` {choice: do, skip, background} | Getting started (the first instance, then the steps while it downloads, plugins queued behind it; the proxy opens Plugins) |
| Host information | `system check info` | `GET /system/info` | rail footer |
| Outgoing internet addresses, and a test of them | `system check addresses` (`--test`, `-n`) | `GET /system/addresses`, `POST /system/addresses/test` | Advanced, *Outgoing addresses* |
| The log | `system check log` (`--limit`, `--run`, `--op`, `--instance`, `--level`, `--since`) | `GET /system/log` (`run`, `op`, `instance`, `level`, `since`, `limit`) | Logs, *chemOrc's own log*: lines, since, instance, and *Error reference* (run and op sent apart; `ErrorText` makes a reference in an error message a button that opens it) |
| Proxy: status, start, stop, configure, remove | `system plugins proxy ...` | `/system/proxy/...` | Plugins |
| Containers of your own behind Traefik: what they need, who uses it, confirm before it stops or goes | `system plugins proxy status`; `proxy stop`/`remove` ask (`--force` in quiet mode); uninstall asks | `GET /system/proxy/status` `shared`; `POST /system/proxy/stop`, `/remove` {force}: 409 `otherContainers` | Plugins, the proxy's card |
| Guided Shibboleth setup: the checklist | `system plugins sign-in shibboleth status` (and the bare command, a menu whose first entry is the next thing to do) | `GET /system/sign-in/shibboleth` | Plugins, *Sign-in*, *Set up Shibboleth sign-in* |
| The Apache the browsers reach, and the files for one of the institution | `system plugins sign-in shibboleth apache [chemorc, own, own-shibboleth]` (`--elsewhere`, `--show`) | `POST /system/sign-in/shibboleth/apache` {apache, elsewhere}; the files are in the checklist's `own` | Plugins, the guide, steps *Choose the Apache* and *Put the files into your Apache* |
| The IdP: check its metadata, then use it; take Shibboleth off | `system plugins sign-in shibboleth idp [address or file]` (`--contact`, `--key-bits`, `--off`) | `POST /system/sign-in/shibboleth/idp/check`, `POST /system/sign-in/shibboleth/idp` (`restartInstances` as `proxy/configure`), `POST /system/sign-in/shibboleth/off` | Plugins, the guide, step *Name your IdP* |
| The registration with the IdP | `system plugins sign-in shibboleth register` (`--save`, `--state`) | `GET :i/sign-in/shibboleth/metadata` (the file), `POST :i/sign-in/shibboleth/registration` {state} | Plugins, the guide, step *Register* |
| The ELN's Shibboleth button | `system plugins sign-in shibboleth sign-in` (`--label`, `--uid`, `--email`, `--first-name`, `--last-name`, `--off`) | `POST :i/sign-in/shibboleth` | Plugins, the guide, step *Switch the sign-in on* |
| The instance's applicationId | `system plugins sign-in shibboleth app-id [id]` | `POST :i/sign-in/shibboleth/app-id` | Plugins, the guide, step *Register* (*Advanced*) |
| The checks of the finished setup | `system plugins sign-in shibboleth check` (exit status not zero on a failure) | `POST :i/sign-in/shibboleth/check` | Plugins, the guide, step *Try it* |
| Guided OpenID Connect sign-in: the checklist, the return address, the text for the provider | `system plugins sign-in oidc show` (and the bare `system plugins sign-in oidc`, a menu whose first entry is the next thing to do) | `GET /system/sign-in/oidc` | Plugins, *Sign-in*, *Set up OpenID Connect sign-in* |
| Save the OpenID Connect sign-in in the ELN | `system plugins sign-in oidc set` (`--issuer`, `--client-id`, `--label`, `--secret-file`; the secret is asked for hidden; never a flag) | `POST :i/sign-in/oidc` {issuer, clientId, label, secret} (empty secret keeps the saved one) | Plugins, *Sign-in*, step 3 |
| Switch it off | `system plugins sign-in oidc disable` | `POST :i/sign-in/oidc/disable` | Plugins, *Sign-in*, step 3 |
| The checks of the finished sign-in | `system plugins sign-in oidc test` (exit status not zero on a failure) | `POST :i/sign-in/oidc/test` | Plugins, *Sign-in*, step 4 |
| Restart the instances after a change of the proxy's type | the question of `system plugins proxy configure` | `POST /system/proxy/configure` names them (`restartInstances`); `POST /instances/:name/restart` each | Plugins, *Restart ...* in the notice |
| The user's own certificate | `system plugins proxy configure --ssl-cert --ssl-key --ssl-chain` (and its questions) | `POST /system/proxy/certificate/check`; `POST /system/proxy/configure` `certificate`; `GET /system/proxy/status` `certificate` | Plugins, the proxy form (User-provided Certificate) |
| Traefik's dashboard port | `system plugins proxy configure --dashboard-port` (and its question) | `POST /system/proxy/configure` `dashboardPort`; `GET /system/proxy/status` `configured.dashboardPort`, `dashboardDefaultPort` | Plugins, the proxy form (Traefik only) |
| Traefik's dashboard | `system plugins proxy status` prints its loopback URL and `/traefik/` | `/traefik/` (the dashboard itself, proxied; not under `/api`); `GET /system/proxy/status` names it as `dashboardPath` | Plugins, *Open Traefik Dashboard* |
| Dozzle: status, start, stop, configure | `system plugins dozzle ...` | `/system/dozzle/...` | Plugins |
| Network Dashboard: status, start, stop, configure | `system plugins goaccess ...` (its first `configure` needs a reverse proxy) | `/system/goaccess/...` (likewise: 400 with the reason) | Plugins (the card is blocked, with its reason, until a reverse proxy is set up; the onboarding offers it only with one) |
| Network Dashboard's page | `system plugins goaccess status` names `/goaccess/` | `/goaccess/` (not under `/api`); `GET /system/goaccess/status` names it as `path` | Plugins, *Open Network Dashboard* |
| System Dashboard: status, start, stop, configure | `system plugins glances ...` | `/system/glances/...` | Plugins |
| System Dashboard's page | `system plugins glances status` names `/glances/` | `/glances/` (not under `/api`); `GET /system/glances/status` names it as `path` | Plugins, *Open System Dashboard* |
| Dozzle's pages | `system plugins dozzle status` prints its loopback URL and `/dozzle/` | `/dozzle/` (Dozzle itself, proxied; not under `/api`); `GET /system/dozzle/status` names it as `path` | Plugins, *Open Dozzle* |
| Alerts about failed scheduled jobs: status, by e-mail, through a webhook, test, remove | `system plugins alerts ...` (`status`, `mail`, `webhook`, `test`, `remove`; secrets asked for hidden or from `--password-file`, `--url-file`) | `GET /system/alerts`, `POST /system/alerts/{mail,webhook,test,remove}` | Plugins, *Alerts* |
| Telemetry: status, preview, enable, disable, register | `system telemetry ...` | `/system/telemetry...` | Advanced |
| Clean up stale resources, images, retired instances | `system maintain cleanup` | `/system/cleanup/...` | Advanced, *Cleanup* |
| Files of the working directory | `system maintain files ...` (`list`, `view`, `edit`) | `/workspace/files` (`instance` on the entries of an instance's folder: the name the `copy` routes take), `/workspace/file` | Workspace File Explorer |
| History of chemOrc's files | `system history ...` | `GET /system/history`, `history/show`, `history/diff`, `POST history/{enable,disable,prune,restore}` | Advanced, *History of chemOrc's Files* |
| Update chemOrc | `system maintain update` | `GET`, `POST /system/chemorc-update` (the check; the replacement and the restart of the dashboard on the new program) | the button *Update chemOrc to x* at the foot of the rail |
| Uninstall | `system maintain uninstall` | - | - |
| Support bundle | `system maintain support-bundle` | `GET /system/support-bundle[?with-pii=true]` | Help |
| Links to documentation and helpdesk | - (the dashboard's) | `GET /system/help-links` | Help |
| Credentials file: is a copy kept | `system maintain credentials status`; a notice after a command that changed it | `GET /system/credentials`, `credentials` in `GET /system/info` | the notice at the top of every page |
| Credentials file: write a copy | `system maintain credentials copy --output <file>` | `POST /system/credentials/download` | the notice, *Download a copy* |
| Credentials file: a copy is kept elsewhere | `system maintain credentials acknowledge` | `POST /system/credentials/acknowledge` (`version`) | the notice, *I keep a copy already* |
| Credentials file: drop the entries a removal kept | `system maintain credentials forget [key]` (`--force`) | `GET /system/credentials/kept`, `POST /system/credentials/forget` (`key`) | Instance, *Kept Logins* (listed only when there are any) |
| Parcels (export, image, import, load, upgrade) | `system maintain parcel ...` | `POST /system/parcel/{load,import,export,image}` (`format` as `--format`), `POST :i/parcel/upgrade` {path, startAfter} (paths on the chemOrc host; a running instance is turned off after the parcel is loaded; CLI `--start` = `startAfter`). `export` takes the request as `requestContent` or as a path (`request`). With `out`, `export` and `image` write the parcel and its checksum there; without it, the stream's result carries `download` {id, name, keptMinutes} for `GET /system/parcel/download?id=<id>` (`&check=true` only asks whether it is still kept) | Isolated Installations, *Use the parcel* (on an air-gapped installation), *Build the parcel* (on a networked one; it downloads the parcel) |
| Scan a folder for backups | `instance new from-backup --scan` | `POST /system/recovery/scan`, `POST /system/recovery/run` (`folder`; `instances`, `stamps`, `recreateSchedules`, `copyBackups`, `keyPaths`, `adoptInstallation`) | Getting started (*Recover Instances*), Backups (*Recover a Whole Site…*) |

### Intentionally one-sided

- `gui`, `gui headless`, `gui connect`: they start or reach the dashboard itself; the API has
  no use for them.
- `system completion ...` (`enable`, `disable`): it changes the shell of the person typing.
- `system telemetry send` (hidden) and `system maintain check-installation` (hidden):
  run by the scheduler and the installer, not by people.
- `system maintain uninstall`: it removes the program that serves the API. (`system maintain
  update` replaces it and the dashboard restarts on the new one, so it has a button.)
- Images are removed by `system maintain cleanup` only interactively (quiet mode lists
  none and removes none); the API removes the images named by ID, the dashboard asks.
- `POST /operations/current/cancel-pull`: Ctrl-C in the CLI.
- `GET /operations/current`, `/auth/exchange`, `/shutdown`, `/system/client-log`,
  `/system/cron-failures/clear`, `/system/known-bad-images/clear`: the dashboard's own
  session and housekeeping. The CLI says the failed scheduled jobs and the known-bad
  images once, itself.
- Takeover of a chemCLI installation (`initialize`): the first run of the CLI, before an
  API exists.
