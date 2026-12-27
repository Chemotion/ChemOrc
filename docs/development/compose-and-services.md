# Compose files and services

How chemOrc writes the compose files of an instance, and how services, privileges, networks and the ELN's configuration files work.

## Compose file handling

An instance's Compose project is three files in `instances/<internal-name>/`, merged in
the order of `core.InstanceComposeFiles`. Every compose command chemOrc runs in an
instance folder names them: `core.InstanceComposeArgs` puts `-f compose.yml -f
compose.orc.yml [-f compose.override.yml, if it exists]` after `compose`, and
`CallVirtualizerDir`, `ExecCommandDir` and the dashboard's console go through it (a
command that names its own files is left alone). It refuses every command when
`compose.yml` is missing, and when `compose.orc.yml` is: "compose.orc.yml is missing; run
`chemOrc on -i <name>`" (`on`, `instance upgrade` and every other path that calls
`WriteOverrideCompose` write it again first). chemOrc never relies on the folder's
`.env`: its `COMPOSE_FILE` (with `COMPOSE_PATH_SEPARATOR=:` so Windows reads it too;
`core.EnsureComposeLayout` writes those two lines and keeps the others) is only there
so a hand-typed `docker compose` in the folder sees the same project. It reads the lines
as Compose does (`core.EnvLine`: `export`, spaces around `=`, quotes, a trailing
comment), leaves its two lines once, and sets a `COMPOSE_FILE` that named other files
back with one warning; it keeps no extra files.
`core.ComposeEnv` keeps a `COMPOSE_FILE` of chemOrc's own environment from Docker.

- **`compose.yml`** (`core.ComposeFilename`) — the upstream Chemotion ELN
  compose file, downloaded/copied verbatim (or loaded from the binary's embedded
  default, `use == "embedded"`, via `config.GetEmbeddedCompose`), with the instance's port.
  Which files can be used is one list, see [Compose sources](lifecycle-and-backups.md#compose-sources-chemorc-installs-only-the-eln-versions-it-ships).
- **`compose.override.yml`** (`core.AdminComposeFilename`) — the admin's own file.
  `EnsureComposeLayout` creates it once (`core.AdminComposeContent`: a comment and
  `services: {}`; an empty file is not a valid compose file) at mode 0600, and nothing in
  chemOrc writes it again: **chemOrc writes only `compose.orc.yml`**. As the last file it wins: keyed lists (`labels`,
  `environment`) merge by key, other lists (`ports`, `cap_add`, `cap_drop`,
  `security_opt`, …) are appended to unless tagged `!override` (or emptied by `!reset []`).
  Code reads it only, to report what it changes (privileges, networks in the way).
  The one exception: a NEW instance made from a snapshot set (rollback, restore into a
  new instance, duplicate) gets the set's copy, whole (`prepareCopiedCompose` in
  `engine/instance-compose-copy.go`, put in place by `InstanceCreate` from
  `NewInstance.AdminCompose` before `EnsureComposeLayout` would make an empty one).
  `compose.LabelTiedEntries` (`engine/compose/compose-tied.go`) marks the entries tied to
  the old instance with a line comment `# tied to "<old>": same <what>`, through
  yaml.v3 nodes so tags and the admin's comments stay; a file without such entries is
  copied byte for byte. Tied: Traefik router/service labels (`traefik.http.routers.*`,
  `traefik.http.services.*`, `traefik.tcp.*`), host `ports`, `container_name`, and an
  explicit `name:` of a volume or of a non-external network.
- **`compose.orc.yml`** (`core.OrcComposeFilename`) — chemOrc's own overlay:
  per-project labels (`net.chemotion.orc.project=<name>`, and the installation label of [Global state](architecture.md#global-state-coreconf-workdir-and-why-safeviper-exists)), generated secrets
  (`SECRET_KEY_BASE`, `OTP_SECRET_KEY`, per-service `SECRET_KEY`), the access-address
  environment variable, service enable/disable overrides and, with minimal privileges, each
  service's `cap_drop`/`cap_add`/`security_opt`. Services and networks carry
  `net.chemotion.orc.managed=true` (`core.LabelManaged`); so does a volume chemOrc makes,
  but a volume that exists keeps exactly the labels it was made with (Docker can't change
  them and Compose refuses a mismatch), so nothing may rely on a volume carrying it. `eln` and `worker`
  get the same `PUBLIC_URL`/`SECRET_KEY_BASE`/`OTP_SECRET_KEY`. There is no `executor`
  service: one-off `chemotion` subcommands — backup, restore,
  patches — run as `docker compose run --rm --no-deps eln …` (`compose.ElnOneOffArgv`),
  so they see eln's own environment, volumes (incl. `/backup`) and secrets. `--no-deps`
  starts nothing else, so a caller that needs the database starts `db` first; no
  `--service-ports`, so a one-off publishes no port. Every one-off gets
  `--cap-add DAC_OVERRIDE` (`core.OneOffCapability`), whatever `compose.override.yml` does to
  eln's capabilities: without it root in the one-off can't write the host user's `/backup` (`compose run`
  exits 0 all the same; the snapshot and archive code catch a missing or damaged file). With
  standard privileges it is in Docker's default set anyway. `WriteOverrideCompose` drops an
  `executor` left by an older override (chemCLI 0.2). While chemOrc's proxy (nginx, Apache
  or Traefik) routes the instance, it also holds the routing: `eln` joins the instance's
  own network with the proxy (key `core.ProxyNetworkKey`, declared external, named
  `<ProxyProjectName>-<instance folder>`) under the alias `<instance folder>-eln`, which
  nginx and Apache target at port 4000; for Traefik also Traefik's labels on `eln`,
  `traefik.docker.network` among them. The proxy (`engine/proxy`, above `engine/compose`) hands
  them over through the seam `core.ProxyRouteFor`, which it sets at init and which
  also creates the network when missing (not under `--dry-run`);
  `proxy.syncProxyRouting` rewrites the file of every instance whose routing changed when
  the proxy is configured or refreshed. The networks live outside both Compose projects
  (`engine/proxy/networks.go`): the proxy's compose file joins the proxy to all
  of them, they stay while the proxy is stopped, and `pruneProxyNetworks` removes the
  unused ones (and a leftover network shared by all instances) once nothing is attached.
  Tests stub `core.ExecCommand`; `stubNetworkDocker` in the proxy tests fakes the
  networks. Under `--dry-run` `WriteOverrideCompose`
  writes nothing. Mode 0600 (its secrets). Everything that reads chemOrc's settings of an
  instance (secrets, `PUBLIC_URL`, the service toggles) reads this file; the backup's
  lookups of the eln mounts and the volume names read every file of
  `InstanceComposeFiles` in merge order, a later file's value winning, since the admin
  may move them in `compose.override.yml`.

All targeted YAML rewrites go through the same `go.yaml.in/yaml/v3` `yaml.Node`-tree
approach (`core/yaml-node.go`'s `EvaluateYamlExpression` does not use
`github.com/mikefarah/yq/v4/pkg/yqlib`: its dependency tree — hcl, a Lua interpreter,
go-toml, gojsonschema, none of it reachable from chemOrc's actual usage — would
account for roughly a third of the release binary's size):

- **`EvaluateYamlExpression` (`core/yaml-node.go`) and `ChangeExposedPort` (`core/port-exposure.go`)** and
  **`core/gui-state.go`'s `ClearGUIState`** — single-purpose rewrites (re-indent,
  port substitution, top-level key delete) implemented as direct `yaml.Node` walks
  using the same helpers below.
- **AST-based override-compose writer (`engine/compose`)** — built on the
  `ReadYamlNode`/`EncodeYaml`/`WritePrivateYamlNode`/`FindMapValue`/`SetMapValue`/`SetPathValue`/
  `DeleteMapKey` helpers in `core/yaml-node.go`. `WriteOverrideCompose` (`services.go`, the function that (re)generates
  `compose.orc.yml` on every instance create/start/upgrade/service-toggle) uses
  this AST approach specifically because it must **merge into**, not replace, an
  existing hand-edited override file — preserving comments, formatting, and any
  custom YAML tags the user or a previous run added, rather than clobbering the file
  with a fresh `viper.Viper`-serialized one.
  A file that is there but can't be used (not readable, not YAML, empty, no mapping) is
  never replaced, since the instance's keys are in it: `readOrcDocument` refuses before
  anything changes. A command that changes something else first asks `checkOrcFile` before it.
  `WriteOverrideCompose` is the list of its steps: the files (`orc-file.go`), the values
  kept and handed over (`orc-values.go`), the services' entries (`orc-services.go`), images,
  privileges, networks and volumes (`orc-volumes.go`). `services-golden_test.go` holds what
  it writes, logs and asks Docker for many settings, in `testdata/override/`; after an
  intended change, `go test ./engine/compose -update-golden` writes those files anew.

Both the writer's helpers and the single-purpose rewrites above rely on
this same `!override`/comment/order-preservation guarantee — confirmed directly
(round-tripped a document containing `environment: !override` through a mutation
and back) before the yq replacement landed.

### Minimal privileges in `compose.orc.yml` (`engine/compose/privileges.go`)

chemOrc writes only `compose.orc.yml`, and minimal privileges are no exception.
`instance settings privileges minimal|standard` (and the API's `/instances/:name/privileges`,
and the dashboard's switch) records the level in `chem_orc.yml`
(`instances.<name>.privileges`, `core.PrivilegesKey`, `minimal` or `standard`; absent is
standard) and writes `compose.orc.yml` again (`compose.SetPrivileges` → `WriteOverrideCompose`).

- **The keys.** `applyPrivileges` gives each service of `compose.yml` that has a set in
  `core.PrivilegeSets` (not `InPayload`) and that the orc file leaves on `cap_drop: [ALL]`,
  its `cap_add` (when the set has any) and `security_opt: ["no-new-privileges:true"]`,
  as yaml.v3 nodes like every other key there. A service turned off (`!reset null`) gets
  nothing: a key under it would bring it back without an image. `standard` deletes the three
  keys, and a service only they brought into the file (dbupgrade). Each write logs one
  `decision=privileges` line with the level and the services.
- **The admin still wins**, by Compose's merge rules for these keys (compose-go
  `override/merge.go` and `override/uncity.go`; the spec's "Merge" chapter only says
  sequences are appended): `cap_add`, `cap_drop` and `security_opt` from a later file are
  *added* to the earlier ones — `cap_add`/`cap_drop` without repeating a value,
  `security_opt` without repeating an identical entry. So a plain `cap_add: [NET_ADMIN]` in
  `compose.override.yml` adds a capability, but dropping fewer or lifting
  `no-new-privileges` needs the key tagged `!override` (replaces the list) or `!reset []`
  (empties it); a whole service tagged `!override` replaces chemOrc's keys too.
  `ReadPrivileges` parses the admin's file read-only: `PrivilegesState.AdminKeys` names their
  keys of the hardened services, and `Warnings` say what the merged result takes away (a
  `cap_drop` without ALL, a missing capability of the set with `Missing`, what happens then,
  a `security_opt` without `no-new-privileges`). dbupgrade with no capabilities exits 0
  without doing its work; `TestDBUpgradeKeepsItsPrivileges` keeps its five in the table.
- **Carried over.** A copy or restore takes the level from the set's settings file, else from
  its `compose.orc.yml` (`compose.PrivilegesFromOrc`: a service with `cap_drop: [ALL]`), as
  `NewInstance.Privileges`.
- The CLI logs the restart decision; `SetPrivileges` reports `changed` when the level or a
  file changed.

### The `!override`/`!reset` tag and disabling a service

Docker Compose **merges** (unions) sequence-typed fields like `depends_on` across
the instance's compose files, it does not replace them. Disabling a
service (`compose.ToggleService`) writes a `!reset` `null` node for that service's key
in the override file — that's how Compose expresses "delete this service entirely."
But merging still applies to any *other* service's `depends_on` list that still
names the disabled one: e.g. disabling `spectra` doesn't remove `spectra` from
`eln`'s/`worker`'s `depends_on: [db, spectra]`, because Compose unions the override's
(absent) `depends_on` with the base file's list — Compose then refuses to start
("service eln depends on undefined service spectra"). This broke the *entire*
compose project for the instance, not just the disabled service. The fix,
generalized to every service with a base list-form `depends_on` (not special-cased to
`eln`/`worker`): when `WriteOverrideCompose` sees a base `depends_on` referencing a
disabled service, it writes the **filtered** list back with an explicit `!override`
tag, which forces full replacement instead of merge.

A service that is turned off while it was on also has its container stopped and removed
(`compose rm -s -f <svc>`, through `core.CallVirtualizerDir`) *before* compose.orc.yml
drops it: once the service is `!reset null`, Compose no longer knows it and its container
would keep running. A failure is a warning; the service is still turned off. Under test,
`CallVirtualizerDir` panics on a real `compose … rm`: stub it.

### The service model (`core/service-model.go`, `engine/compose/service-model.go`)

`instances.<name>.services.<svc>` in `chem_orc.yml` is an object, `core.ServiceModel`:

| key | meaning |
| --- | --- |
| `enabled` | on or off; `eln`, `worker` and `db` are always on |
| `image` | the admin's pin; empty follows the matrix (compose.yml's image, or the replacement of a known-bad one) |
| `previous_image` | the image before the last pin change or before a pin was dropped, for a rollback of that one service |
| `unsupported` | the admin accepts a pin outside the matrix (never for coupled services) |

The model stays a plain object. The networks are a setting of the instance, not of a service:
`instances.<name>.networks` (see "Per-link networks" below), and so are the privileges:
`instances.<name>.privileges` (see "Minimal privileges" above). The ELN config files stay under
`instances.<name>.config.<kind>`, not under a service: every one of them is
a file of the eln image's app folder that `configure.sh` copies from `shared/pullin/`, read by
the ELN (and worker), never by the companion it may be about. `spectra.yml` is eln's client
setting for spectra; pinning or disabling spectra changes nothing in it, and its base is the eln
image's file. The only clean owner of all of them is `eln`, which would add a level and no
meaning. `compose.orc.yml` is generated from it by
`WriteOverrideCompose`: `applyServiceToggles` writes the on/off (`!reset null`), and
`resolveImages`/`applyImages` the images. A service without a model entry keeps what
`compose.orc.yml` says (on unless it is `!reset null`). Who writes the model: `InstanceCreate`
(every service of compose.yml on; an instance made from a snapshot or another instance
carries the services that were off and the pins its `compose.orc.yml` had,
`compose.ServiceModelFromOrc`, then `ReconcilePins`), the takeover (all on),
`ToggleService`, `ReconcilePins` after a full upgrade.

**Images.** `compose.orc.yml` carries `image:` for a service only when it runs something
other than compose.yml's image (`ImageChoice.Why`):

- `pinned`: the model's pin, which the matrix row of the instance's ELN release allows (the
  default, an alternative or a known-bad replacement);
- `unsupported`: a pin outside the matrix with `unsupported: true` (a warning each time);
- `known bad`: no pin, and the matrix lists compose.yml's image as known bad: its replacement;
- `pinned back`: an explicit pin of the known-bad image itself wins (a warning);
- `pin refused`: the pin breaks a rule; the matrix decides (a warning saying why).

Coupling: `eln` and `worker` share one image and are pinned only together;
`db` and `dbupgrade` (the data format) take no pin but the matrix's own known-bad replacement,
`unsupported` or not. `ValidateServicePin` is the check a command that sets a pin calls first.
`ReconcilePins` moves a pin the release doesn't allow to `previous_image` (with
`dropUnsupported`, after a full upgrade, unsupported pins too), and clears a pin that equals
the matrix's own known-bad replacement (so the instance follows the matrix when the entry
goes). Snapshots record the images: `compose.orc.yml` is a member of the compose archive as
it is, beside `compose.config.yml`.

**Known-bad images reach running instances** through `engine.ApplyKnownBadImages`: on an
interactive run (`announceKnownBadImages` in `cli/root.go`; never in quiet mode or cron) every
instance whose `compose.orc.yml` still names an image the matrix now lists as known bad gets
`compose.orc.yml` written again, the user is told once per service and is offered a restart of
a running instance. This replaces chemCLI 0.2's patch mechanism (`fix-173-ketcher`) for image
problems; `chemotion patch` stays for code fixes. Privileges (`core.PrivilegeSets`) are
determined for the default images only; see "Per-service versions" for a pin.

### Per-service versions (`engine/compose/service-change.go`)

`instance settings services list|version|rollback`, `GET /api/instances/:name/services`,
`POST .../services/:service/version|rollback` and the dashboard's `ServicesPanel.svelte` share
`ListServiceDetails` (per service but dbupgrade: `ServiceStatus` plus product, pin,
previous_image, unsupported, the matrix's options with `relation` newer/older/current by product
version, else tag version, `movable`, `moves_with`, and the container's `runtime` from one
`docker ps`) and `ChangeServiceVersion`/`RollbackService`. Each entry also carries `optional`
(the service has a row in `core.ServiceElnLinks`) and `file` (that row's ELN config file,
absent for msconvert and the core services); the list is the core services in compose order,
then the optional ones in `ServiceElnLinks` order. The Services page is built from this alone: a
line per entry, in the API's order; the state of its `file` (own copy or the image's) and its kind
come from `GET .../configs`.

#### Where the ELN gets a service (`engine/compose/service-eln-link.go`)

`source` is `here` (the instance's container), `elsewhere` (another server, at `address`) or `off`. **The
ELN's own file decides**, since that is what the ELN reads: `serviceUse` reads the key of the service's row in
`core.ServiceElnLinks` from the instance's copy. An address that is not the instance's container is
`elsewhere`; an empty one is `off`; without a copy the image's file counts, which names the container, so
`enabled` (the container is on) decides. So an address written by hand is seen, too. `unused` is a container
that is on although the ELN doesn't use it: it is reported, never stopped by itself, and
`instance-health.go` doesn't watch it.

`SetServiceUse` writes the ELN's file first (`syncElnFile`), then the service model and
`compose.orc.yml`; a failure takes the file back. The model keeps the `address` while the service is
off, for `ToggleService` to go back to. What "off" is depends on how the ELN reads the key (the row's
`OffValue`): `ConfigNoValue` where an empty text would count as an address, an empty text for pdftext.
A new instance made without some services gets the same from `SyncElnFiles`.

`ProbeService` asks a server whether it is the service. There is no common way: the row's `Probe` names a page
and a word its answer holds, or, for ketchersvc, which has no such page, a molecule to draw. It runs `curl`
in the eln container, because the ELN's network, name resolution and certificates count. The answer is `works`,
`answers` (something is there, but it doesn't look like the service), `fails` or `unknown` (the
instance is off); only `fails` is a health problem.

#### Changing a version

1. `ResolveServiceTarget`: an option's image, or the option whose product or tag version is
   the target; anything else with a `:` is an image (the pin check decides).
2. `movingServices`: eln and worker together; db and dbupgrade refused ("full ELN upgrade").
   `ValidateServicePin` (unsupported only as the caller says; the CLI asks, or needs
   `--unsupported` in quiet mode).
3. The new model per moving service: `previous_image` = the image it runs now; `image` =
   the target, or "" when the target is compose.yml's own (not known-bad) image, so the
   instance follows the matrix again; `unsupported` only when the matrix doesn't allow it.
4. `applyServiceImage`: air-gapped and the image not on the host (`imageOnHost`) → refused
   before anything changes; write the model and `compose.orc.yml`; `docker pull <image>`
   (not when air-gapped; a failure writes the model back); if the services' containers run,
   `compose up -d --no-deps <services>` and `waitServicesHealthy` (healthy, or running for
   `ServiceRunSettle` without a healthcheck; unhealthy/exited fail at once; at most
   `ServiceHealthTimeout`, both in core/constants.go); not healthy → the model before is written back,
   the services recreated and checked again, and the error says whether they recovered.
   `eln` and `worker` are never taken back this way: their new image may have migrated the
   database, or still be at it when the wait ends. They stay on it and the error says so.
   Decision lines: `service version|rollback`, `service image source`, `service recreate`,
   `service health`, `service rollback` (automatic, or none for eln and worker); `TimeStep`s for pull, up and the waits.
   An ELN that still prepares its start is waited for: `StartupPhase`
   (engine/compose/startup-phase.go) reads the container's processes (`docker top`) and knows the
   image's `make all-eln`/`all-worker` with its steps; a container Docker restarted counts as
   failing. `serviceStates` turns Docker's "unhealthy" into "starting" meanwhile, and
   `InstanceStart` uses the same wait (`WaitWhilePreparing`) when compose gave up on an
   unhealthy eln or the instance doesn't answer in time. It runs compose up again only when
   the eln was not healthy and then got so (`WaitWhileUnhealthyRunning` gives false for an eln
   healthy at the first look), at most `core.StartUnhealthyRetries` times with
   `core.StartRetryPause` between; otherwise it fails naming `compose.UnhealthyServices`.
   For `eln` and `worker` a full snapshot comes before the model is written
   (`SnapshotBeforeELN`, set by `engine/backup`; a failure changes nothing), so that it holds the
   image before too. The companions hold no data and get none.

Seams for tests: `imageOnHost`, `serviceStates` and `core.CallVirtualizerDir`.

**Privileges for a pin**: `PrivilegeSets` stay keyed by service: a set is determined for one
image, and a pin is rare, so a pin keeps its service's set and `pinWarnings` (in
`ReadPrivileges`, `SetPrivileges` and after a change) says "privileges not determined for this
image; re-run privilege determination" for each hardened service whose image differs from
compose.yml's and from its set's.

**Air-gap**: `system maintain parcel image <image>` (`parcel.ExportImageParcel`, the same
manifest and checksum, no ELN version) and `parcel load` (`engine.LoadParcel`: verify and
`docker load`, nothing else).

**Downloading a parcel** (`engine/parcel/prepared.go`, `api/parcel-download.go`): the dashboard
stores no parcel. `PrepareParcel`, `PrepareRequestParcel` and `PrepareImageParcel` pull, check the
free space, `docker save` the images to `chemorc-parcel-download-<id>.images.tar` in the work folder
and write the manifest (it is the first entry and holds the images' checksum, so this file can't be
avoided). `Prepared.Pack` writes the parcel to the response as it is sent; there is no `.sha256`.
The file is removed after a download that wrote everything, `ParcelDownloadKept` after the last one
that did not, when the next parcel is about to be saved and when the server stops; a download under
way keeps it until it ends. A leftover of a crash goes at the next server start, by that prefix and
suffix only. A failed download aborts the connection (`http.ErrAbortHandler`), so that the browser
does not take it for a whole file. The id is secret: it goes in the query, which the request log
leaves out, and the log gets its first characters only.

**The parcel file** (`engine/parcel/parcel-format.go`): the tar is gzipped as a whole (`BestSpeed`) unless
`--format`, the request's `format` or a file name ending with `.tar` says otherwise; reading goes by
the first bytes. A parcel is several gigabytes, so it is only ever a stream: the checksums are
computed while it passes, and `TestParcelIsNeverHeldInMemory` limits what may be allocated. The
free space is checked against the size inside, not that of the file. `docker save` gets `--platform`
where client and engine have API 1.48 (`core.SavesOnePlatform`): the containerd image store
would save every platform of an image it has.

**Parcel requests and platforms** (`engine/parcel/parcel-request.go`, `parcel-check.go`): the
air-gapped side builds a `ParcelRequest` (`BuildParcelRequest`): the services an instance
runs at a target ELN version, from `compose.InstanceImagesFor` (the instance's service model
and compose.orc.yml over the target's compose.yml, `resolveImages` for pins and known-bad
replacements, unsupported pins left out for an upgrade; `dbupgrade` always), and the engine's
platform (`core.EnginePlatform`, `docker version` with a format of the server's `.Os` and `.Arch`,
also a dry-run probe). The targets (`RequestTargets`) are this chemOrc's release (the embedded
compose file, what `parcel upgrade` installs) and the instance's current version (its own
compose.yml, for `parcel load`); nothing that needs a download. `ExportRequestParcel` refuses a
request of another chemOrc version and pulls its images plus `HelperImages`; every export
pulls image by image with `--platform` (`pullImages`) and compares `docker image inspect`'s
Os/Architecture afterwards. The manifest records `platform` and, for a request parcel, the
request. `VerifyParcel` refuses a parcel whose platform is not the engine's, or that has none
(`CheckParcelPlatform`); `ImportParcel` and `UpgradeFromParcel` then check the images the
instance needs (`compose.NewInstanceImages` / `InstanceImagesFor` with the embedded compose
file) against the parcel and the host (`CheckParcelImages`), and `UpgradeFromParcel` refuses a
request parcel for another ELN version, all before `docker load`; only after the load does `UpgradeFromParcel` turn a running instance off (`InstanceStop`, as the staged upgrade does). The dashboard serves the
request file (`api/parcel-request.go`) and lists the targets; both routes are allowed below
the ELN minimum. Field keys are the struct tags of `ParcelRequest`/`ParcelManifest` (Go tags
can't name constants); file names, the header comment and platform strings are in `core/constants.go`.

**Known-bad notice in the dashboard**: `api.Start` calls `engine.ApplyKnownBadImages` once and
keeps the notices; `GET /api/system/info` returns them as `knownBadImages` until
`POST /api/system/known-bad-images/clear` (exempt from the operation gate: memory only).

### Per-link networks (`engine/compose/service-networks.go`)

`instances.<name>.networks` is `shared` (unset means the same; the default, compose.yml's one
`chemotion` network) or `per-link` (opt-in). The schema refuses
anything else; `core.InstanceNetworks` reads it.

**The link table** is `core.ServiceLinks` in `core/constants.go`, beside
`PrivilegeSets`: one entry per callee with its callers (`Key`, `Callers`, `Callee`, `Internal`,
`Why`), plus `egress-eln-worker` (no callee: the internet for eln and worker, and a network
that isn't internal, which eln's published port needs). `core.NoNetworkServices`
(dbupgrade: it upgrades the files in its volume with its own postgres before db starts) get
`network_mode: none`. It is Go data, not part of `payload/matrix.yml`: the call graph is a
fact of the ELN code chemOrc supports, not an image choice, and a fetched matrix must not be
able to change who can reach whom. One network per callee (not per caller–callee pair) keeps
an instance at eight networks. **Same image, same networks:** a service built from eln's image
(today only the worker) joins every link network eln joins, needed by today's calls or not, since
code in that image may call any service eln can. The table lists the worker anyway
(`TestServiceLinksWorkerJoinsEveryLinkOfEln`); `applyNetworks` adds any other service whose image
(pin or `compose.yml`) is eln's (`runsELNImage`). Only the link networks of the table: external
networks eln is on (the proxy's, or one an admin adds) stay eln's alone.

| key | members | internal | why |
| --- | --- | --- | --- |
| `egress-eln-worker` | eln, worker | no | look-ups, mail, data collectors; eln's port |
| `link-eln-worker-db` | eln, worker, db | yes | `database.yml`; chemOrc's one-off `compose run --no-deps eln` too |
| `link-eln-worker-ketchersvc` | eln, worker, ketchersvc | yes | `svg_renderer.rb` (rescued: falls back to Indigo) |
| `link-eln-worker-indigo_service` | eln, worker, indigo_service | yes | `svg_renderer.rb` (rescued: falls back to OpenBabel) |
| `link-eln-worker-spectra` | eln, worker, spectra | no | `jcamp.rb`, `chem_spectra_api.rb`; spectra's NMR prediction calls NMRShiftDB (`URL_NSHIFTDB` in the bakery's `spectra_config.py`) |
| `link-eln-worker-converter` | eln, worker, converter | no | `converter_client.rb`; converter-app 1.9.3 fetches the RDF vocabulary at start (falls back) and OLS terms when migrating an old profile (raises) |
| `link-eln-worker-pdftext` | eln, worker, pdftext | yes | `SdsExtractor` (web requests only; the worker is there by the rule above); the payload has pdftext on the shared network, the bakery on an internal one of its own |
| `link-spectra-msconvert` | spectra, msconvert | yes | `MSC_HOST`/`MSC_PORT`; the files go through their shared volume |

No link where the call graph of the ELN release shows no use: ketchersvc → eln (its `depends_on` is
start order only), eln ↔ worker (they share the database).

**The generator.** `WriteOverrideCompose` calls `writeNetworks`, which calls `applyNetworks` after
the proxy network is set.
It first drops every top-level network key starting with `core.LinkNetworkPrefix` or
`EgressNetworkPrefix`. Per-link then declares each *active* link (its callee on, or no callee,
and at least one caller on) with `internal: true` where the table says and chemOrc's labels, and
gives each service that is on `networks: !override` with its links (eln: the proxy network with
its alias first). `!override` is needed: Compose merges a service's networks across files, and
compose.yml's `chemotion` would stay. A service that is off (`!reset null`) gets nothing, and a
link without its callee is not declared. A service of compose.yml in no link keeps compose.yml's
networks, with a warning. Shared removes `networks` from every service but eln and dbupgrade's
`network_mode`. Each service's networks are a `decision=networks` line with the reason per link.

**The admin's file** is merged last. `adminNetworkEntries` reads it: a tagged (`!override`,
`!reset`) top-level `networks` or service `networks`, or a `network_mode`, would undo or clash
with the links — `SetNetworks` refuses per-link while one is there, and every per-link write
warns; a plain `networks:` of a service adds to its links (an info line: it works, the
service is just less isolated). The proxy's own refusal (`adminNetworksTagged` in
`engine/proxy`) still covers eln.

**Switching** (`compose.SetNetworks`; CLI `instance settings networks shared|per-link`, API
`GET/POST /api/instances/:name/networks`, the dashboard's switch) writes the setting and
compose.orc.yml and returns whether anything changed; the CLI offers the restart like
`instance settings privileges`. Compose doesn't remove a network the files no longer name, and
each one left holds an address pool (Docker's defaults hold about 30 networks), so
`InstanceStart` calls `compose.PruneStaleNetworks` after `compose up -d`: it lists the project's
networks (`com.docker.compose.project` label) and removes the link networks not active now,
Compose's unused `default` and, in per-link mode, `chemotion`; one still in use stays (a
decision line). The key comes from the label `com.docker.compose.network` (a `.Label` in the format): in `network ls
--format`, `.Labels` is one string, and `index .Labels …` fails the template (the first
version did, and pruned nothing live). `compose down` likewise removes only the current files'
networks, so `InstanceRemove` (and with it the uninstall) and a failed `InstanceCreate` call
`compose.RemoveProjectNetworks` afterwards: every network of the project goes. Tests stub
`core.ExecCommand` (the seam panics on a real `network rm` under test).

**Carried over**: `prepareCopiedCompose` reads the snapshot's compose.orc.yml with
`compose.NetworksFromOrc` (a declared link network means per-link) into `NewInstance.Networks`, and
`setInitialServiceModels` sets it, so rollbacks, restores into a new instance and duplicates
keep it. The chemCLI takeover starts shared (0.2 had one network).

**When the call graph changes** (a new ELN release, a new service, a service that calls a new
one): measure it again (read the ELN code that calls the service, then watch the
traffic on a live instance), change `ServiceLinks` (a new callee: a new entry; a new caller:
add it to `Callers`; a service that needs the internet: its link not `Internal`), run the
tests (`TestServiceLinksCoverThePayload` fails for a service of payload/compose.yml in no link;
`TestServiceLinksMatchTheCallGraph` holds the graph as measured — update it with the table;
regenerate the golden files with `go test ./engine/compose -update-golden` and review them),
update the table above and the one in [Services](../instance/services.md#per-link-networks-instance-settings-networks), and drive every path on a live per-link
instance: a missing link fails silently (the ELN rescues the errors).

### What a service means to the ELN (`core.ServiceElnLinks`)

Turning a service off changes the container side; the ELN's own files may also point at it.
`core.ServiceElnLinks` (`core/constants.go`) has one row per optional service: the ELN
file and key that point at it, the value to write when it is off (`OffValue`), and
`Stops`, one line on what stops working without it. `compose.ToggleService` (which
`ToggleService` wraps) reads the row and nothing else: a service with an off value gets it
written through the config editor when it goes off (the file is the pulled-in copy, starting
from the image's file) and the key deleted, which gives the image's value back, when it comes
on; the file goes first, so a file that can't be written leaves the service as it was. A
changed file means the ELN needs a restart (it reads the file at boot): the CLI offers it, the
API answers `elnFileChanged`. Turning a service off also logs a line with what stops working
(`decision=service off`) and returns it as `warnings`; `services list` and the API show the same
text as `stops`. Every row with a key has an off value: no value at all (`~`,
`core.ConfigNoValue`), and for pdftext an empty text: with `:url:` set in `config/sds_text_service.yml`
the ELN never runs Ghostscript, so a missing pdftext answers 503; an empty `:url:` makes it use
Ghostscript in its own container. A module that adds a service adds a row; the test
`TestServiceElnLinksCoverThePayload` fails for an optional service of payload/compose.yml
without one.

### ELN config files (`engine/config`)

The eln image's `configure.sh` copies `shared/pullin/` (`core.PullinFolder`) over
`/chemotion/app` (`core.ElnAppDir`, the `chemotion_app` volume) at every start, so a pulled-in
file **replaces the image's file whole**, and removing it never brings the image's file back
(the volume keeps the last copy). Hence:

- **One table**, `configFiles` in `engine/config/config.go`: name (its path in the app
  folder), structured `Kind` (every editable file has one), `ColonKeys` (Ruby-symbol
  keys, the default for a new key in an empty section). The table is everything chemOrc keeps:
  `AllowedConfigs`, `RebuildPulledInConfigs`, the pulled-in mounts, backups, takeover and the
  history patterns use all of it. What the user may edit is `configFile.Editable()`: the `File`
  values of `core.ServiceElnLinks` plus `.env` (computed, no second list), in that order. Only
  the user-facing functions (`ListInstanceConfigs`, `AllowedConfigNames`, `GetInstanceConfig`,
  `GetConfigBase`, `WriteInstanceConfig`, `DeleteInstanceConfig`, the structured get/set/delete)
  check it and answer `ErrNotEditable` otherwise (CLI error, API 400 naming the Workspace file
  explorer and `system maintain files`). The frontend keeps no list of its own.
  `user_props.yml` stays out (`!ruby/regexp`).
- **The base of every edit** is `GetConfigBase`: the pulled-in copy, else the image's own file,
  else empty. The image's file comes from `config.ImageFileReader`, which package `engine` sets
  (`engine/config-image.go`; `config` ranks below `compose` and can't run Docker): a plain
  `docker run --rm --network none --entrypoint /bin/sh <eln image>` printing the file after a
  `core.ConfigImageMarker` line (`found`/`missing`), with no instance volumes, since they would
  show the volume's copy. The image is `compose.yml`'s eln image or `compose.orc.yml`'s pin; the
  result is cached per image and file for the process. Dry runs read nothing.
- **YAML edits** (`key-edit.go`) work on `yaml.v3` nodes, never a decoded map:
  `keySegments` (`\.` escapes a dot, the leading `:` is optional, numbers index lists),
  `chooseSection` (the section holding most of the key, production on a tie, a new key to
  production unless the file keeps everything under `shared:`), `valueNode` (a string stays a
  string with its quotes, YAML 1.1 booleans like `no` are quoted when they must stay text,
  `[`/`{` values are parsed as YAML and get the file's `:` keys in block style). Rendering is
  2-space; yaml.v3 keeps comments but drops blank lines between sections. A file that doesn't
  parse is an error (`parseError`), never an empty import.
- **`.env`** is edited line by line (`parseEnvLine`/`setEnvValue`): the variable's last line gets
  the new value in its own quote style (single quotes literal; double quotes escape `\ " $` and
  newlines; unquoted only for plain values); comments and other lines stay.
- **Deleting**: `DeleteStructuredConfigKey` (`delete --key`) gives the key the image's value in
  every section (`revertYAMLKey`/`revertEnvValue`); without a pulled-in copy it does nothing.
  `DeleteInstanceConfig` reads the image's file, writes it into the app volume through
  `config.AppFileRestorer` (a `compose.ElnOneOffArgv` one-off: `cat > file` from stdin, or `rm -f`
  when the image has no such file), and only then removes the pulled-in copy; a failed restore
  leaves the copy.
- **`chem_orc.yml`** keeps `instances.<name>.config.<kind>` as a list of `key=value` strings
  (`recordSet`/`recordDelete`; a list, because Viper lowercases map keys and splits dots). It
  records what was set through chemOrc; the pulled-in file is what the ELN reads. Storage stays
  here, not under a service ("The service model" says why); an upgrade renders from these.
- **Sections.** `SetStructuredConfigValue` and `DeleteStructuredConfigKey` take a section: ""
  (the automatic `chooseSection`), `shared` or `production`; anything else, or any section for
  `.env`, is `ErrBadSection` (API 400). A set with a section is recorded as `shared:key=value` /
  `production:key=value` (`formatRecord`, `parseRecord`; a key whose own text starts with
  `shared:` or `production:` is recorded with `\:`), and `recordsWithout` works per section: an
  automatic set or delete drops the key's records in every form; a set with a section drops that
  section's record only; a delete with a section drops that section's record and the automatic
  one when `chooseSection` places the key in that section. `RebuildPulledInConfigs` replays a
  record in its section. `GetConfigSections` gives both sections (keys without `:`),
  `ImageStructuredKeys` the image's keys per section.
- **Logging**: `decision=config set` (`file`, `base`, `section`, `key`, `reason`, `changed`),
  `config delete key`, `config restored` (`pulled_in_removed`, `app_copy`), `config image file`
  (`image`, `found`); the two Docker steps are `TimeStep`s. **Never a value**: these files hold
  database passwords and keys.
- **At an upgrade** (`InstanceUpgrade`, after the compose swap and `compose up --no-start`),
  `RebuildPulledInConfigs` renders every pulled-in copy that has recorded keys again from the
  new image's file plus those keys in order (`renderFromImage`), so values the admin never set
  (NMRium wrapper path, Ketcher `extSrc`) follow the new release. A copy without recorded keys
  (edited as a whole) is kept with a user-visible decision line; a file that
  fails keeps its old copy (warning). `decision=config rebuilt` per file, never a value.
- Tests stub both seams (`stubImage` in `engine/config`, `apiTestSetup`, `cli` `testSetup`); golden
  files in `engine/config/testdata` (`UPDATE_GOLDEN=1 go test ./engine/config`).

### Settings of the ELN's `.env` (`engine/config/env-settings.go`, `engine/send-test-mail.go`)

`.env` is a key by key file like the others; on top of that the engine has a **catalogue** of the
variables worth a form: groups of settings, each with a title, an explanation, a kind (`switch`,
`choice`, `number`, `text`, `secret`) and what makes a value wrong. The dashboard's
`EnvSettingsForm` and the questions of `config set .env` are both built from it and repeat none
of its words; a text that reads badly in the form is improved in the catalogue. The catalogue
describes **the ELN's code**, not its `.env.production.example` (which leaves settings out and
lists some that do nothing); `tools/envsettings` compares the two at release time.

- **Unknown values are kept.** A value the ELN doesn't understand is shown as it is (a `problem`
  beside it, a choice keeps it as "As it is now") and stays until someone changes it; only a value
  that differs from the file is checked, and a check that fails names every setting at fault and
  writes nothing (`ErrEnvSetting`, a 400 for the API).
- **Empty numbers are written as the default**, because the ELN doesn't start with an empty one.
  A variable the file doesn't set and that stays empty (or at its default, or a switch at the
  ELN's own position) is not added. A secret is never sent to the dashboard: `hasValue` says that
  there is one, and an empty answer keeps it, `""` removes it.
- **`managed` and `warnings`.** `PUBLIC_URL`, `SECRET_KEY_BASE` and `OTP_SECRET_KEY` are set by
  chemOrc for the containers and win over `.env`; a value there is a warning, as are settings that
  don't go together (confirming e-mail addresses without e-mail) and variables of older guides that
  do nothing in this ELN.
- **The test e-mail** (`engine.SendTestMail`) is sent from the running ELN's container by the mail
  library the ELN itself uses (`bundle exec ruby -e`, without starting the ELN), with the saved
  settings and the typed, unsaved values over them. The settings go on **stdin**, never in argv: they
  hold the password. The answer is one JSON line; the library's error class becomes a sentence
  (`testMailReasons`), and a password the server repeats is blanked in it. The log gets the decision,
  never a password. A test e-mail changes nothing in the instance.
