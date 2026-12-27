# Architecture and conventions

The layers and packages, the global state, and the conventions every part follows: running programs, dry run, errors, logging, validation and requests.

## Architectural layers

```mermaid
graph TD
    A[cli - Cobra console front] --> C[engine - orchestration logic]
    B[api - Marten REST backend] --> C
    D[frontend - Svelte SPA web UI] -- "/api requests" --> B
```

- **`engine/`** — all business logic: instance lifecycle, configuration
  (`core.Conf`), compose file generation/rewriting, backup/restore, users, patches,
  proxy/web tools, self-update. Knows nothing about Cobra or HTTP. Does not prompt for
  input and does not call `os.Exit` (see [Execution and error-handling conventions](#execution-and-error-handling-conventions) on the error model).
- **`cli/`** — Cobra command tree. Captures flags/args, drives interactive prompts
  (`charm.land/huh/v2`), and calls into `engine`. This is the primary consumer of
  `engine`'s public API and the only place user interaction happens.
  The tree (`cli/tree.go` builds the groups and wires the commands defined in the other
  files; `cli/menu-style.go` gives every command its category):

  ```text
  chemOrc
  ├── on · off · restart · switch
  ├── instance            what acts on the chosen instance (-i), and making a new one
  │   ├── check           status · logs · log-dump · backups
  │   ├── backup          list · snapshot · archive · schedule · prune · restore
  │   │                   · encryption (status · on · off · key export)
  │   ├── settings        config (list · view · set · test-mail · delete) · address
  │   │                   · services (list · enable · disable · version · rollback)
  │   │                   · patch (list · available · add · revert · reset)
  │   │                   · privileges (minimal · standard) · networks (shared · per-link)
  │   │                   · backups (snapshots · archives: show · folder · set · test · both · remote-only · local)
  │   ├── users           list · describe · create · update · unlock · reset-2fa · delete
  │   ├── upgrade
  │   ├── maintain        console (shell · rails · psql) · files (in · out) · reset · remove
  │   └── new             fresh · from-backup · duplicate (local · remote)
  ├── system              what acts on the whole installation
  │   ├── instances
  │   ├── check           info · addresses · log
  │   ├── plugins         proxy · dozzle · goaccess · glances (status · configure · start · stop)
  │   │                   · alerts (status · mail · webhook · test · remove)
  │   │                   · sign-in oidc (show · set · test · disable)
  │   │                   · sign-in shibboleth (status · apache · idp · register · sign-in · app-id · check)
  │   ├── history         list · show · diff · enable · disable · restore · prune
  │   ├── telemetry       status · preview · enable · disable · register
  │   ├── completion      enable · disable
  │   └── maintain        cleanup · update · parcel (request · export · import · upgrade · image · load)
  │                       · files (list · view · edit)
  │                       · credentials (status · copy · acknowledge · forget)
  │                       · support-bundle · uninstall
  └── gui                 gui · connect · headless
  ```

  Rules: `on`/`off` are reserved for starting and stopping the ELN instance; flags only
  supply input in quiet mode and never replace a subcommand; a menu has at most 7 items
  (`TestNoMenuHasMoreThanSevenItems`); `instance` (acts on the chosen instance, and makes new ones) is kept
  apart from `system` (acts on the whole installation). `commandCategories` maps every command
  that does something to a category (diagnostic blue, upgrade/update green, changes
  yellow, attention red; a menu has none), which the interactive menus and the `--help`
  command lists render in colour (`menuLabel`, `helpName`); the state of the instance can
  override it (`upgrade` is red below ELN 4). `--accessible` (stored as
  `cli_state.accessible` like `--airgap`, via `core.PersistAccessible`, never bound with
  `Conf.BindPFlag`) adds a marker per category and the Okabe-Ito palette, and `newForm`,
  `runField` and `newSpinner` run every huh form, field and spinner in huh's accessible
  mode; `core.NoColorTerminal` (`NO_COLOR`, `TERM=dumb`, or no colour on stdout) turns it on
  for that run only (`core.AccessibleRun`), never stored. A prompter that also
  implements `styledSelector` gets the coloured labels; test stubs get the plain ones.
- **`api/`** — an HTTP server (the [Marten](https://github.com/gomarten/marten) Go
  web framework) that is **not a standing service**: it exists only while `chemOrc
  gui`/`gui headless` is running, is loopback-only by default, and shuts itself down
  after 5 minutes of inactivity (`gui`; `gui headless` stays) ([The GUI server](dashboard-server.md#the-gui-server-idle-shutdown-session-state-and-the-single-operation-gate)). It calls the exact same `engine` functions the
  CLI does — the GUI is a second front end onto `engine`, not a separate
  implementation of instance management.
- **`frontend/`** — Svelte 5 SPA, embedded into the binary via `//go:embed
  all:frontend/dist` in `main.go` and served by `api/api.go`'s fallback handler.
  Its internals are covered in [Frontend architecture (Svelte 5 dashboard)](dashboard-server.md#frontend-architecture-svelte-5-dashboard).

### Package layout of `engine`

`engine` is a set of packages, not one folder of files. Each package sits at a rank, and a
package may import only packages of a lower rank, never one above. The compiler would
catch a cycle, but the ranks also forbid sideways habits that are legal Go;
`internal/guards/layering_test.go` fails the build if a package breaks them.

| Rank | Package | Imports (inside chemOrc) |
| --- | --- | --- |
| 300 | `cli` | `api`, `engine` and its packages, `core` |
| 200 | `api` | `engine` and its packages, `core` |
| 100 | `engine` | all packages below |
| 96 | `engine/signin` | `proxy`, `compose`, `core` |
| 96 | `engine/takeover` | `backup`, `compose`, `config`, `core` |
| 95 | `engine/parcel` | `compose`, `config`, `core` |
| 90 | `engine/patch` | `backup`, `compose`, `patchfeed`, `core` |
| 85 | `engine/proxy` | `compose`, `goaccess`, `webtool`, `config`, `core` |
| 80 | `engine/backup` | `compose`, `core` |
| 70 | `engine/compose` | `dozzle`, `config`, `core` |
| 60 | `engine/dozzle`, `engine/goaccess`, `engine/glances` | `webtool`, `core` (`dozzle` also `config`) |
| 55 | `engine/alerts` | `config`, `core` |
| 55 | `engine/webtool` | `core` |
| 50 | `engine/config`, `engine/history` | `core` |
| 10 | `engine/patchfeed` | nothing |
| 0 | `core` | nothing |

The ranks allow more than is used today: a package may import any package of a lower rank.
`config` and `history` share a rank, so neither may import the other.

| Package | What it holds |
| --- | --- |
| `core` | The foundation. Shared state (`Conf`, `WorkDir`, `CurrentInstance`), every named constant (`core/constants.go`), logging, the `OpError` type, the exec and Docker seams, the `Instance` model, ELN version parsing and the ELN minimum, crontab helpers, `ProxyPublicURL`, `InstanceStatus`, file locks. |
| `engine/config` | Reading, writing and validating the config files chemOrc edits. |
| `engine/alerts` | Messages (mail, webhook) when a scheduled job fails. |
| `engine/history` | The local git history of chemOrc's own files. |
| `engine/webtool` | What the plugins that are web tools share: a loopback port, start, stop, restart, pull, status, read from the compose file. |
| `engine/dozzle` | The Dozzle log viewer. |
| `engine/goaccess` | The Network Dashboard (GoAccess), from the proxy's access log. |
| `engine/glances` | The System Dashboard (Glances): everything Glances shows of the machine. `Configure` asks the engine whether it shares the machine's network and file systems (not Docker Desktop, not a rootless one) and writes the compose file for either. |
| `engine/compose` | Parsing compose files and the override file (`WriteOverrideCompose`, services on/off). |
| `engine/backup` | Snapshots, active restore, external backup, restic archive, schedules, backup secrets. |
| `engine/proxy` | The Apache, nginx and Traefik proxy set-up. |
| `engine/patch` | `chemotion patch` management. |
| `engine/patchfeed` | The format of the ELN patch feed (trailers, index, ranges, dependencies), shared with `tools/patchfeed`. |
| `engine/parcel` | Parcel packaging: requests, export, verify, archive, the platform and image checks. |
| `engine/signin` | The guided sign-in set-ups, Shibboleth (with any of the three kinds of Apache) and OpenID Connect, and their checks. |
| `engine/takeover` | The takeover of a chemCLI 0.2 folder; removable in one piece. |
| `engine` | The top: instance lifecycle (new, duplicate, rollback, restore, remove, upgrade, power), the instance commands, system commands (info, update, uninstall, cleanup), telemetry, onboarding, parcel import and upgrade. |

Duplicate, rollback and restore-into-a-new-instance live in `engine`, not in `backup`,
because they combine backup, compose and instance creation.

**Who calls what.** `cli` and `api` call each package directly: `core.X` for the shared
state, the seams and the constants, `engine.X` for operations, and a sub-package (`backup.X`,
`proxy.X`, `signin.X`, …) for what lives there. There is no re-export layer. Named
constants (image names, URLs, defaults, file names) live only in
`core/constants.go`; `TestNoHardcodedValuesOutsideCoreGo` (in `internal/guards/`, with the other source-scanning guards) guards that.

**Test seams and helpers.** The seams are package variables in `core`:
`core.ExecCommand(Dir)` runs a command, `core.CallVirtualizer(Dir)` runs
`docker`. A test swaps the variable and restores it; no test needs Docker. Helpers that
several packages' tests share (fake backups, compose fixtures, stub setup) live in
`core/coretest`. Only `_test.go` files may import it, never production
code; the layering test checks this.

**Tests that stay in `engine` on purpose.** The golden command tests, the dry-run harness
and the config round-trip tests exercise many packages at once. They stay in `engine`
because it is the one place that can see all of them. Tests of a single package live
next to that package.

**File names in `cli` and `api`.** `cli` and `api` stay single packages (they are the top
layers and share their state), but their file names follow the structure. A `cli` file is named
after the command path it implements (`instance-backup-restore.go` for `instance backup restore`,
`system-plugins-proxy.go`); an `api` file after the `engine` package it serves (`backup-restore.go`,
`web-tools.go`, `compose-services.go`), with `instance-`/`system-` for `engine`'s own code.

**Adding a package.** Pick the packages it needs to import and the packages that will
import it, then give it a rank strictly between them (the ranks have gaps for this).
Add one row to `layers` in `internal/guards/layering_test.go`, put its files under `engine/<name>/`,
and run `go test ./engine/...`. `cli` and `api` import it directly.

**Companions: one registry (`core/companions.go`).** chemOrc's own
services next to the instances (the reverse proxy, Dozzle, GoAccess, Glances) are entries of
`core.Companions`: a name, a folder of the work folder, a compose file, the value of
`ComponentLabel` its containers carry (and `SubComponents`, the proxy's
certbot), a menu summary, the image constants it writes (`Images`), its other configuration
files (`ExtraFiles`), and two hooks its package sets in an `init`: `Configured` (default: its
compose file exists) and `StaleContainer` (default: "not configured"). Everything that must
know the companions reads the registry, never a list of its own: the log name of an operation
run in a companion's folder (`GetInstanceNameFromDir`), the dashboard's lock and stream key,
uninstall (compose down, the folder, then the containers, volumes and networks with its
component label and this installation's id), cleanup's stale containers, the image record (a
companion's compose file is an image source, recorded under its name) and the kept image
constants, the support bundle (its files and the tail of its containers' logs), the history's
allowlist (`HistoryPatterns`), the plug-in menu, and the reserved instance names (every
companion's name is reserved). To add a companion: add its entry (constants in
`core`), give it a package at a rank below `engine` that sets its hooks and writes its
compose file with `ComponentLabel` and the installation's label on every container, import
that package from `engine` (as `system-cleanup.go` does for the four today, so its `init` runs),
and add its `cli` command under `system plugins` with `Use: core.<X>Companion.Name`.
Tests can add a third entry with `coretest.FakeCompanion`; the uninstall, cleanup, image
and support-bundle tests do. Not in the registry yet (with the first companion that needs them): proxy routes
for a companion, a companion on an instance's network, backing up a companion's database.

**Reserved instance names (`core/reserved-names.go`).** `ReservedInstanceNames`
is the one list (with reasons, a trailing `-` marks a prefix: `retired-`), compared without
regard to case, plus every companion's name. `NewInstanceNameValidate` is the one validator
of a new name (the CLI's and the dashboard's); `RefuseReservedName` logs the refusal as a
decision and is called by every engine entry point that takes a new name before it changes
anything (`InstanceCreate`, `InstanceRestore`, `InstanceDuplicate`, `InstanceReplace` with a
new name, `RecoverInstance`; `RecoverySource.Recoverable` says so in the scan). A
replacement that takes over the old name passes `NewInstance.KeepsName`. Existing instances keep
reserved names; the takeover and `--all-instances` warn once (`ReservedNamesWarning`).

## Global state: `core.Conf`, `WorkDir`, and why `SafeViper` exists

Two package-level globals in `core/constants.go` anchor almost everything:

- `core.WorkDir` — the directory chemOrc treats as its root (instances, backups,
  the config file, the log file are all resolved relative to it).
- `core.Conf` — the parsed `chem_orc.yml` configuration (instances, selected
  instance, service toggles, GUI state, ...).

`Conf` is not a bare `*viper.Viper`. That would be fine for the CLI (one process, one
command, exits when done) but not for the GUI server, where every HTTP request runs
on its own goroutine and multiple requests can be in flight concurrently. `viper.Viper`
has no internal locking, so a config write racing a concurrent read is a real data
race — it shows as a spurious "instance not found" panic and, in the worst case, an
unrecoverable "concurrent map read and write" crash.

**`core.SafeViper`** (`core/safe-viper.go`) fixes this: a `*viper.Viper` wrapped in a
`sync.RWMutex`, with every method used anywhere in the codebase (`Get`, `Set`,
`WriteConfig`, `UnmarshalKey`, ...) mirrored so call sites are unchanged. Reads take
`RLock` (any number run concurrently); writes take the exclusive `Lock`. This is
deliberately narrower than serializing *whole HTTP requests* against each other — the
lock is held only for the instant a call actually touches `Conf`, not for the
duration of whatever the request is doing before/after that touch. This distinction
matters in practice: gating every `/api` request through the single-operation gate
([Instance lifecycle](lifecycle-and-backups.md#instance-lifecycle)) for its *entire* duration would close the race, but a slow read (e.g. listing
users boots a fresh Rails process, taking 3–6+ seconds) would hold the gate for that
whole time, blocking every unrelated request and surfacing as recurring "connection
lost" / "another session is running" errors. So the operations gate serializes only
mutations against each other, and `Conf` access itself is safe at the granularity
where it's actually touched (`SafeViper`).

`SafeViper.WithReadLock(fn func(*viper.Viper))` is an escape hatch for APIs
`SafeViper` doesn't itself wrap (e.g. passing the raw `*viper.Viper` to
`GetSubHeadings`) — callers must not retain the pointer past `fn`.

### Configuration file shape and validation

- `chem_orc.yml` (`core.DefaultConfigFilepath`), schema-versioned (`VersionConfig =
  "3.0"`). Top-level keys: `version`, `cli_state` (debug/quiet/dry-run/selected
  instance/first port/latest known ELN version/the onboarding's answers, [Execution and error-handling conventions](#execution-and-error-handling-conventions)), `gui_state` (headless GUI session
  port+token, see [The GUI server](dashboard-server.md#the-gui-server-idle-shutdown-session-state-and-the-single-operation-gate)), `instances` (per-instance name/access address/image/port/
  services (the service model, [Compose file handling](compose-and-services.md#compose-file-handling))).
- `core.ConfigJSONSchema` (`core/initialize.go`, embedded from `core/schema.json`
  via a local `//go:embed` — not routed through `DefaultConfigsFS`, since this
  package's own tests exercise `ValidateConfig` directly with no fixture for that)
  is a JSON Schema validated against the parsed YAML (lowercased keys first, since
  YAML keys are case-preserving but the schema is written lowercase) by
  `core.ValidateConfig`, called from `InitConf` for any file already at version
  `3.0`.
- **The chemCLI 0.2 takeover** (`engine/takeover/chemcli.go`, `engine/takeover/chemcli-classify.go`, `engine/takeover/chemcli-addresses.go`,
  `cli/takeover-chemcli.go`; deprecated, see "Removing the chemCLI takeover") is the only
  way into chemOrc from another tool. `core.InitConf` only *detects* a chemCLI 0.2 folder
  (`chem_cli.yml`, no `chem_orc.yml`) and sets `core.PendingMigration`; it does not
  prompt, keeping user interaction out of `engine`. The CLI (`cli/root.go`'s
  `PersistentPreRunE` → `handlePendingMigration`) runs, interactively only, after the
checks of Docker and Compose and under `.chem_orc.lock` and the operation lock: the read-only
  preview (`takeover.PreviewChemCLITakeover`), the stop of running instances with chemCLI's
  own compose files (`takeover.StopChemCLIInstances`), then `takeover.TakeOverChemCLI`, a
  transaction (claim root-owned folders → archive → write each instance's files → write
  `chem_orc.yml` → retire chemCLI's files; any failure renames back, removes what is new,
  restores archived files byte for byte, and removes the archive), then the report.
  Every 0.2.x `chem_cli.yml` (configuration version 2.0, 2.1, 2.2) converts the same way.
  The classifier sorts each instance's `docker-compose.yml` and `docker-compose.cli.yml`
  by origin — upstream (the published compose file of the ELN release, as chemCLI 0.2.33
  knew it: `core.ChemCLIComposeCommits`, older releases' assets, embedded 4.0.2/3.1.5
  copies pinned by SHA-256), chemCLI-generated (→ `compose.orc.yml`), by hand (→ the
  admin's `compose.override.yml`, a minimal override with `!override`/`!reset` where
  needed) — on `yaml.v3` nodes only, so Compose's tags survive; viper, maps or structs
  would drop them. It also undoes viper's nesting of dotted label keys (chemCLI before
  0.2.10). `engine/takeover/chemcli-classify_test.go` holds a test-only model of Compose's
  merge rules that checks the merged configuration is unchanged but for the label.
  chemCLI 0.1 folders (a `chemotion-cli.yml`, or a configuration of version `1.0`) are
  refused by `InitConf` with `core.ChemCLI01Refusal`; chemCLI 0.2.33 converts them.
- Writes go through `core.WriteConfig`, which takes an on-disk lock file,
  `.chem_orc.yml.lock` (`core/file-lock_unix.go` / `_windows.go`; not the same file as
  the `.chem_orc.lock` of [The GUI server](dashboard-server.md#the-gui-server-idle-shutdown-session-state-and-the-single-operation-gate)), around the read-modify-write so
  concurrent *processes* (not just goroutines) don't corrupt the file, and
  re-indents Viper's output (which hardcodes 4-space YAML) back to the project's
  pinned 2-space convention via `EvaluateYamlExpression` (see [Compose file handling](compose-and-services.md#compose-file-handling)) — otherwise
  `chem_orc.yml` would end up 4-space while every AST-based compose writer stays
  2-space, an inconsistency that was actually shipped once and had to be fixed.

- **A change of settings is one `core.UpdateConfig`** (`core/update-config.go`): the function it is
  given sets and removes keys and writes the files that go with them through a `ConfigChange`; when
  it, or the write of `chem_orc.yml`, fails or panics (what other code sets or writes is noted
  first, with `KeepSetting` and `KeepFile`), each of those keys and files is put back, in
  memory and on disk. Nothing else is touched, so what another request set meanwhile stays. Don't
  pair `Conf.Set` with `WriteConfig` in new code: a failed write leaves the setting in memory, and
  the next write of anything stores it.

### The installation's identity

Every work folder has one signature key, its **installation key** (`core.InstallationKey`:
algorithm and seed). Its algorithm is `InstallationKeyAlg` (`mldsa44-ed25519`, see
"Signatures" below). Its id is the lowercase hex of the first 16 bytes of the SHA-256 of the
whole public key (`core.InstallationIDFor`); the telemetry receiver checks `install_id`
against exactly this, so it must never change.

- **Where it lives.** `chem_orc.yml`'s top-level `installation:` section holds `alg` (the
  algorithm), `key` (the base64 seed of 32 bytes), `id` (beside it for people; the code always
  derives the id from the key) and `previous_ids`. Every copy has the same `alg`/`id`/`key`
  fields. Copies: `.chemorc-installation` in the work folder (mode 0600,
  `core.InstallationFilename`), `<set>.installation.yml` in every snapshot set (written
  like the set's secrets file, listed and pruned with it) and `/archive/installation.yml` in
  every restic archive (the work folder's copy, mounted read-only). The format and the label
  helpers are `core/installation-key.go`; checking and healing is `engine/installation-check.go`.
- **When it is made.** On the first run that may write `chem_orc.yml` (any command, read-only
  ones included, as long as the dashboard doesn't hold the configuration), and in the chemCLI
  takeover's transaction. Telemetry signs with it but no longer makes it; nothing leaves the
  machine unless telemetry is on.
- **The check.** `engine.CheckInstallation` runs in the root pre-run (`installationAtStart`,
  after a pending takeover) and once a day from cron (hidden `system maintain
  check-installation -q`, a job next to the telemetry job, installed by
  `EnsureInstallationSchedule` at the start of a run). It reads the copies only, so the
  everyday path asks Docker nothing. Healing: a missing or damaged key in `chem_orc.yml` is
  restored from the file; a missing file is written from the config; when the two differ,
  the one whose id more of this folder's resources carry wins (`installationLabelIDs`:
  `docker ps -a` / `volume ls` / `network ls` filtered on the label, counting only the
  compose projects of this folder's instances); when both are lost, the newest snapshot
  copy, then restic archive copy, whose id the labels carry; else a new key, the labelled ids
  going into `previous_ids`. The daily job reads no archive (that runs a container) and
  never makes a key; in a folder without `chem_orc.yml` it does nothing.
- **Only hybrid keys.** A key that names `ed25519`, or no algorithm, is not valid: copies,
  snapshot copies and archive copies holding one are ignored, and `AdoptInstallation` refuses
  it.
- **The label.** `net.chemotion.orc.installation=<id>` (`core.InstallationLabel`) is on
  every service and the `chemotion` network in `compose.orc.yml`, on each volume that doesn't
  exist yet (an existing volume keeps the labels it was made with: Docker can't change them
  and Compose would offer to recreate it), on the companions' containers and
  default networks, and on the proxy's instance networks. Existing instances get it at
  their next start.
- **Who uses it.** `system maintain cleanup` removes only resources whose label names the
  current id or a previous one; the others are listed as not this installation's
  (`ListCleanupResources`). `proxy.ProxyProjectName` is `chemorc-proxy-<first 8 hex of the
  id>`, so moving the work folder keeps the proxy's names; a proxy whose compose file names
  another project is stopped under that name when its files are written again and started
  under the new one if it ran (`retireRenamedProxy`).
- **Adopting.** `instance new from-backup` into a folder without instances offers, interactively
  only, to take over the key a snapshot carries (`engine.AdoptInstallation`); the replaced id
  becomes a previous id.

### Cryptography (`core/crypto.go`)

The user-facing summary is [`docs/reference/security.md`](../reference/security.md); keep its table in step with
any change here. The rule: hybrid post-quantum where it exists (key exchange); classical
algorithms stay what clients and CAs expect (P-256, Ed25519), not pushed further (a larger
curve, P-384, adds no quantum safety);
and **crypto agility** — every algorithm chemOrc chooses is a named value in
`core/constants.go` (the "Cryptography" block of constants and `TLSVersions`,
`TLSGroups`, `ShibbolethSPKeyBitsAllowed` among the shared variables), so switching one is a
change there, not a hunt through generators.

- **TLS of the proxy.** `TLSVersions` (oldest first, up to 1.3) and `TLSGroups` (preference
  order) are the policy. `crypto.go` renders them per server: `NginxTLSProtocols`
  (`ssl_protocols`), `ApacheTLSProtocols` (`SSLProtocol`), `TraefikTLSMinVersion`
  (Traefik has a minimum only), `TLSGroupList` (OpenSSL's colon list, for nginx's
  `ssl_ecdh_curve` and Apache's `SSLOpenSSLConfCmd Groups`). Traefik's `curvePreferences`
  take the same names as OpenSSL (`pkg/tls` `CurveIDs` in Traefik 3.7). The generators write
  the policy whenever HTTPS is on: nginx at http level of `nginx.conf`, Apache at server
  level of `httpd.conf` (mod_ssl merges it into every `<VirtualHost *:443>`), Traefik in
  `traefik_dynamic/dynamic.yml` as `tls.options.default` (`GenerateTraefikDynamicConf`; the
  file provider is on for every HTTPS type). A group name the image's TLS library doesn't
  know makes nginx and Apache refuse to start, so check the pinned images (OpenSSL ≥ 3.5,
  Traefik's Go) before adding one.
- **Certificates.** `CertKeyCurve` (OpenSSL name, `secp256r1`) is the curve of every key
  chemOrc makes for TLS: `GenerateSelfSignedCert` via `CertCurve`, certbot's
  `--key-type CertbotKeyType --elliptic-curve CertKeyCurve` (`certbotKeyArgs`; certbot's own
  default, so a renewal changes nothing), and `TraefikACMEKeyType` for Traefik's ACME client
  (`""`: Traefik's default, no flag written). P-384 is `secp384r1` / `EC384` there. Certificates that exist are never
  regenerated for a new key type (no forced reissue): certbot and Traefik apply it at the next
  renewal, a self-signed certificate when it is made again. Certbot refuses to change an
  existing certificate's key *type* (ECDSA↔RSA) without confirmation; a curve change within
  ECDSA happens at renewal.
- **The user's own certificate.** `engine/proxy/custom-certificate.go`. `CheckCustomCertificate` sorts PEM files into the
  certificate that fits the key and the chain behind it; what no web server could use is an error, what browsers
  complain about a warning. `ConfigureProxy` installs it after all other checks. The key is in no answer, log
  line or support bundle.
- **Let's Encrypt.** `engine/proxy/letsencrypt.go`. One certificate per routed host. With nginx and
  Apache, certbot's own folder is `proxy/certbot/conf`; the web server reads
  `proxy/certbot/served/<host>/` (`_default` for unknown hosts), where chemOrc writes self-signed
  placeholders and the certbot container's loop (`certbotEntrypoint`) copies each certificate and
  then signals the web server. So the web server never sees a missing file and one refused host
  holds up no other. The loop is a shell script inside single quotes: it must contain none.
  `CheckLetsEncrypt` refuses what can't work, `ProxyWarnings` lists what may not. When the type
  changes to Traefik, `engine/proxy/acme-handover.go` writes the served certificates into Traefik's
  `proxy/letsencrypt/acme.json` (the resolver's section, account left alone or absent): Traefik asks
  for no certificate it finds there, and renews it.
- **The way back.** `engine/proxy/way-back.go`. `StartProxy` notes the settings the proxy started with
  (`core.ProxyWorkedFile`). With other settings it also watches the web server's container for
  `core.ProxySettleTime`, and on a failure `goBack` writes the files for the noted settings again and
  starts those; the error then is `ErrWentBack` (`wentBack` in the API's answer). A running proxy
  takes a change through `RestartProxy`: it downloads while the former proxy still serves, then
  holds signals from the stop on until a proxy runs again.
- **Shibboleth SP.** Stays RSA (`ShibbolethSPKeyAlgorithm`): the SP signs with RSA-SHA256 and
  IdPs encrypt to RSA. The size is a proxy setting (`ProxySettings.ShibbolethKeyBits`,
  `shibboleth_key_bits` in the proxy compose file's `x-chemorc-settings`; `idp --key-bits`,
  API `keyBits`; 0 keeps the stored size, default `ShibbolethSPKeyBits`). An
  existing SP key is kept when the setting changes (re-registration with the IdP).
  The contact on the SP's error pages is a setting too (`ProxySettings.ShibbolethContact`,
  `idp --contact`, API `contact`; absent keeps it, empty names nobody and warns).
- **The guided Shibboleth setup** (`engine/signin/shibboleth-setup.go`; `GET /system/sign-in/shibboleth`; the
  dashboard's `ShibbolethGuide.svelte`, the CLI's `system plugins sign-in shibboleth`). Registering
  with an IdP takes days, so the state is never stored as "step n of 5": each step's state is worked
  out from facts each time (the proxy's settings and status, the ELN's database, a question to the
  running ELN). The one thing noted by hand is how far the registration is, and it is valid for
  one address and one IdP only (`ShibbolethRegistration.As`): another address or IdP is a
  registration of nothing. The titles and texts of the steps belong to the engine; the dashboard and the
  CLI only show them. The ELN's database is read with one query that never touches the settings of
  other sign-in services, because they hold secrets; they are named only (`otherSignIns`) and stay as
  they are when the Shibboleth setting is written. The proxy is asked over its loopback address
  (`proxy.AskProxy`) for its metadata and for where the button leads, so the checks need neither DNS
  nor the proxy's certificate. Metadata that describes several IdPs (a federation's) is refused,
  by size before it is read and by content: the button needs one, and whoever runs any of the
  others could sign in as any user.
- **Whose Apache** (`engine/signin/shibboleth-apache.go`, `engine/proxy/own-apache.go`; section `shibboleth` of
  `chem_orc.yml`, `core.ShibbolethSettings`). Shibboleth is not a setting of the proxy:
  `shibbolethFront` is the Apache the browsers reach, chemOrc's own (its settings are the proxy's) or
  one of the institution. For that one chemOrc writes files into the work folder `shibboleth/` and
  shows the commands; it never touches `/etc` and needs no root. `RefreshProxy` makes the files again,
  so they follow the instances. Setting up chemOrc's proxy ends the use of an own Apache, because
  `PUBLIC_URL` follows the proxy.
  The ELN believes the headers of every request to `core.ElnShibbolethCallbackPath`. Hence: every
  proxy chemOrc sets up without Shibboleth refuses that address; `SetELNShibboleth` switches the button
  on behind an own Apache only when a request without a session is sent to the IdP
  (`shibbolethFront.guarded`); the ELN's port is bound to loopback when that Apache is on this machine
  (`core.BehindLocalApache`); and the checks send a request with made-up names and look for the
  ELN's port on the machine's network addresses.
- **The guided OpenID Connect sign-in** (`engine/signin/oidc-setup.go`; `GET /system/sign-in/oidc`, `POST
  :i/sign-in/oidc[/disable|/test]`; the dashboard's `OidcGuide.svelte` with `oidc-guide.svelte.js`, in
  *Sign-in* on the Plugins page, under the reverse proxy; the CLI's `system plugins sign-in oidc`; the parts both guides share are
  `sign-in-guide.svelte.js` and the components `SignIn*.svelte`). It reuses the step and
  check types of the Shibboleth setup and works out each step's state from facts, as it does. It
  does not depend on a proxy of chemOrc's: only the instance's address counts (`ProxyPublicURL`),
  which has to be https, localhost excepted. The ELN's own setting `userProvider` holds the block
  `openid_connect`; chemOrc reads it with one query that answers only *whether* a client secret
  exists (`hasSecret`), never the secret, and the writing goes through the seam `writeELNOIDC`
  (`block`, `secret`: an empty secret keeps the stored one). The secret comes only in the body of
  the API request, from a hidden prompt or from the first line of `--secret-file` (the convention
  of `--archive-password-file`; never a flag), is not logged, and is scrubbed from any error text.
  `ReadOIDCProvider` reads `<issuer>/.well-known/openid-configuration` with `core.NetClient`
  (https only, no redirect followed, a size limit, certificate checked, the document's `issuer`
  equal to the given one) and refuses what the ELN cannot use (no https, no `code`
  response type, no `openid` scope). The checks ask the ELN at its own published port
  (`core.InstancePingURL`), not through any proxy, and the provider's host from inside the ELN's
  container (`core.ProbeInContainer`). Tests of other packages replace the two outside calls with
  `signin.SetOIDCSeamsForTest`.
- **Traefik's dashboard port.** `ProxySettings.DashboardPort` (`dashboard_port` in the same record;
  `--dashboard-port`, API `dashboardPort`), default `TraefikDashboardDefaultPort`, published as
  `127.0.0.1:<port>:TraefikInnerPort` and read back from the record (`TraefikDashboardPort`). 0 keeps
  the stored port, else the next free one is taken (`FreeDashboardPort`). It is never a web tool's
  port, and the tools never get it (`webtool.ProxyPorts`), checked by `proxy.CheckPorts`.
- **State pages** (`engine/proxy/state-pages.go`). What the proxy answers while it can't reach an ELN:
  switched off, starting, under maintenance or not reachable. No chemOrc process runs all the time, so
  chemOrc writes the state of each address to `proxy/pages/<host>/state.html` and `state.json`
  (`core.ProxyPagesFolder`) and the proxy serves the file. `core.ActionStart` tells
  `core.OnAction` of every action; `actionStates` says which of them can take an ELN away, and of
  nested ones the outermost counts. `core.StartStep` adds the step of a start. A state that chemOrc
  causes ends after `StatePageLease` unless it is renewed, so that an interrupted chemOrc does not leave
  "starting" for ever. A new action that stops an ELN needs an entry in `actionStates`. nginx and Apache
  serve the files themselves; Traefik can't serve files, so a small nginx container (`proxy-pages`) does,
  behind routers of the lowest priority. An answer of the ELN itself is never replaced.
- **SSH.** chemOrc never passes algorithm options to `ssh`/`scp`; `internal/guards`
  `TestNoPinnedSSHAlgorithms` fails on any literal carrying `KexAlgorithms`, `HostKeyAlgorithms`,
  `PubkeyAcceptedAlgorithms`, `Ciphers`, `MACs` (or relatives) with a value, and
  `cli` `TestSSHArgsPinNoAlgorithms` checks the argv builders.
- **Signatures** (`core/signature.go`). The installation key and telemetry reports
  use `InstallationKeyAlg` (`SignatureAlgMLDSA44Ed25519`); `SignatureAlgMLDSA44` and
  `SignatureAlgEd25519` name its components, which are not valid on their own. The library is Go's standard library: Go 1.27 ships `crypto/mldsa`
  (FIPS 204), so there is no new dependency (the alternative would have been
  `github.com/cloudflare/circl`). One 32-byte seed makes a key of any algorithm. Ed25519 uses
  the seed as it is, and every other component uses HKDF-SHA256(seed, info
  `SignatureSeedInfo`+name). Quantum
  recovery of the Ed25519 scalar doesn't reveal the seed, so the ML-DSA half stays secret.
  A hybrid's public key and signature are the components' concatenated (ML-DSA-44 first),
  ML-DSA signing is hedged with the empty context, and `VerifySignature` requires the exact
  lengths and **every** half to verify. `NewSigner` and the `signatureComponents`/`signatureAlgs` tables are the extension points:
  a new algorithm is a table entry plus a constant.
- **Telemetry contract v1** (`engine/telemetry.go`; the receiver is `chemorc-callhome`, whose
  `CONTRACT.md` is the reference). Reports go to `/v1/report` and `/v1/withdraw`.
  `X-Telemetry-Signature` carries the hybrid signature, and `X-Telemetry-Signature-Alg`
  (`TelemetrySignatureAlgHeader`) names `mldsa44-ed25519`, the only algorithm the receiver
  accepts. The receiver checks `install_id` against the whole public key and answers 401 to a
  different key for an id it already knows. chemOrc uses only these two routes, never the
  receiver's admin API.
  `preview` (CLI, API, dashboard) shows both headers.
- **Test installations.** An installation used for testing chemOrc marks its reports with
  `"test_install": true` (`TelemetryTestInstall`), and the receiver keeps them out of its
  statistics (its admin page can include them, or delete them all). The mark comes from
  `cli_state.telemetry.test_install: true` in `chem_orc.yml`, or for one run from
  `CHEMORC_TEST_INSTALL=1`; a scheduled send reads only the file, so set it there on a test
  machine whose telemetry is on. `system telemetry status` and the dashboard's settings say so;
  other reports leave the field out. Every manual or scripted test that turns telemetry on
  uses a test installation, with `CHEMORC_TELEMETRY_URL` pointing at the receiver under test.
- **Decision lines.** `ConfigureProxy` logs `proxy tls policy` (versions, groups),
  `certificate key` (the key in use, `CertKeyDescription`: a description such as
  `ECDSA P-256`, never key material; `kept` with `wanted` when an older key stays) and
  `shibboleth sp key` (shown to the admin when an existing key differs from the setting).
  `installation key` lines carry `alg`. The secrets
  scan (`engine/log-secrets_unix_test.go`) checks that neither the seed nor the derived ML-DSA
  seed reaches the log, in base64 or hex.
- **Switching an algorithm.** Change the constant or list in `core/constants.go`; update the golden
  tests (`engine/proxy/tls-policy_test.go`, `cert-keys_test.go`, `core/crypto_test.go`)
  and the table in `docs/reference/security.md`; for a new TLS group or curve, check every proxy image
  supports it (above). Existing certificates and keys follow at their next renewal; say so in
  the decision line and the docs rather than forcing a reissue.
- **Backup encryption** (snapshot sets, age with the hybrid ML-KEM-768 + X25519 recipient):
  see [Snapshot encryption](lifecycle-and-backups.md#snapshot-encryption-enginebackupencryptiongo).

## Execution and error-handling conventions

### Mockable execution seams

All process execution and container invocation goes through a small set of
package-level function variables in `core`, never direct `exec.Command` calls at
call sites — this is what lets the test suite override system interaction cleanly
without spawning real processes or requiring Docker:

- **`core.ExecCommandDir`/`core.ExecCommand`** (`core/exec-seams.go`) — runs an
  arbitrary command directly (bypassing the shell entirely — always argv, never a
  shell string) with optional stdin, in an optional working directory.
- **`core.CallVirtualizerDir`/`core.CallVirtualizer`** (`core/virtualize.go`) —
  specifically for invoking `docker` (`core.Virtualizer` is a compile-time
  constant, not a runtime-injectable setting — there is currently no supported way
  to swap in `podman` or another OCI tool without changing this constant and
  rebuilding). Handles dry-run short-circuiting,
  and per-instance output-writer registration (`InstanceOutputWriters`) so the GUI can stream a running operation's stdout/stderr to
  the specific browser tab that started it.
- All of these consult `core.DryRun()` (backed by `Conf`'s `cli_state.dry-run`) and
  either log what *would* run (returning a synthetic success) or actually run it —
  every execution seam and every destructive filesystem/config operation must check
  this, not just the ones that happen to call `CallVirtualizerDir` for a `docker`
  invocation.
- Every argument reaching these seams travels as **argv, never a shell string** —
  no production call site builds a command by string interpolation into a shell.
  Combined with `core.TextValidate`'s denylist (rejects whitespace, the
  characters `'`, `"`, `\`, `$`, `` ` `` and the shell metacharacters `;`, `&`, `|`,
  `<`, `>`, `(`, `)`), this is the project's actual defense
  against shell/SQL injection
  from user-supplied instance names, emails, service names, etc. — not a firewall
  around a shell, but never invoking a shell with untrusted data in the first
  place.

### Dry run

`--dry-run` is a persistent flag bound to `cli_state.dry-run` in `Conf` (`bindFlags`);
`core.DryRun()` reads it. Nothing else carries it: every function that changes
something asks `DryRun()` itself and logs `[DRY-RUN] would …` instead. The seams are the
last line: `ExecCommandDir` and `CallVirtualizerDir` run only the version probes and
`DryRunQueries` in a dry run, `WriteCrontab`, `WriteConfig`, `CopyFile` and the
state-file writers write nothing. A function that writes a file itself (`os.WriteFile`,
a download, a rename) needs its own check.

**Per request in the dashboard.** A request with `?dry-run=true` runs dry on its own:
the `dryRunPerRequest` middleware (`api/handlers.go`, before the operation gate) runs
the rest of the request inside `core.RunDry`, and `DryRun()` is true for the
goroutine that runs it, while the requests answered meanwhile (a status poll) run for
real. The dry run belongs to the goroutine (`core.Scoped`, `core/operation-scope.go`)
rather than to a parameter, so no engine function needs one. The key and credentials
files a request was given are scoped the same way (`backup.GivenForRequest`), so
requests that overlap don't see each other's. A goroutine an operation starts
must be started with `core.Go` to stay dry and to find what was given; the guard
`TestCoreStartsGoroutinesThatKeepTheDryRun` lists the plain `go` statements in engine
that change nothing. A server started with `--dry-run` runs every request dry.

Below those checks sit `core.RunProcess` (the process `ExecCommandDir` and
`CallVirtualizerDir` let through) and `core.InstallCrontab` (the `crontab -` that
`WriteCrontab` lets through). A test that wants the checks to run for real fakes these
instead of the seams above them.

**The sweep** (`cli/dry-run-sweep_test.go`) runs every command of
`cli/testdata/command_tree.txt` with `--dry-run`, interactively (every question answered
by the stub prompter) and with `--quiet`, each in a fresh work folder with `HOME` inside
it. Only the process, the crontab, downloads, HTTP and SSH are faked, below the dry-run
checks. A command fails the sweep when it writes, changes or removes a file in the work
folder (the log aside), changes the crontab, runs a process that is not read-only, sends
a request other than GET or downloads anything. `dryRunSweepTable` gives each command
its arguments, a `prepare` step run for real (encryption on, the history on, a snapshot
taken) or the reason it is left out. A command added to the tree without an entry fails
the sweep, so add the entry with the command. `SWEEP_DEBUG=1` prints each command's
output, to see how far it got.

### Failures are returned (no `os.Exit`, no `LogFatal` in `engine`)

`engine` never calls `os.Exit` and never ends an operation by a panic: an action that fails
returns its error, `core.Failure(err, "what failed", …)` where the user needs words of its own
(`core.Stopped` for a cancelled download), and the interface that called it reports it once.
`internal/guards/dropped-errors_test.go` fails on a call of such an action whose error is not
looked at.

What is left of `core.LogFatal` (`core/log-api.go`) are the checks of the start (`InitConf`:
there is no configuration to work with), `GetInternalName`, for an instance that vanished under a
command, and `SplitAddress` and `ToBool`, for a value that was checked before and is none after all. It logs the error and then **panics** with an
unexported `*fatalError` type, the one `Failure` returns. The `*fatalError`
keeps its cause (`Unwrap`), so the boundary can `errors.Is`/`errors.As` it (a lock
conflict, an `OpError`'s exit code) rather than match text. The command boundary
recovers this:

- **CLI** — `cli.Execute()`'s deferred recover checks `core.FatalToError(r)`; a
  `*fatalError` becomes a normal returned `error` (which `main` turns into the
  process's single `os.Exit` call); anything else re-panics, because a non-fatal
  panic reaching this boundary is a real bug, not a controlled abort.
  `zerolog.FatalExitFunc` is likewise redefined (in `cli/gui.go`) to panic instead
  of exiting, so a `.Fatal()` zerolog call inside the GUI server's code path doesn't
  take the whole server down either.
- **API** — Marten's `middleware.RecoverJSON` recovers a panic per-request into a
  JSON error response, so one failed operation inside a request handler doesn't kill
  the server process. Long-lived **background** goroutines that don't run on a
  request's stack (the PTY reader, the idle monitor) are not covered by that
  per-request middleware, so they each carry their own `defer recoverToLog(...)`
  (`api/operations.go`) — an unrecovered panic in one of those would otherwise take
  the whole server down.

This design is why the GUI server, unlike a typical short-lived CLI invocation, can
survive a `core.LogFatal` from deep inside, e.g. an instance that is gone, without the
whole dashboard going dark for every other open tab/instance.

### Logging conventions

chemOrc's own log is shown in Dozzle by a busybox container of Dozzle's compose project
(`dozzleLogService`): it mounts only the `logs/` folder of the work folder read-only, not the single file (a file mount stays on the
old inode after a rotation, a folder mount lets `tail -F` follow the name), runs with
`network_mode: none`, a read-only root, `cap_drop: [ALL]` and, on Unix, the user and group that own
`logs/chem_orc.log` (created 0600 by the log writer in a 0700 folder, so only its owner can read it); the rest of the
work folder (`chem_orc.yml` with the installation key, the backup credentials) is not mounted.

chemOrc writes one JSON log, `logs/chem_orc.log` (the folder is `core.LogFolder`; the log files, their rotations and the lock file all live in it), through zerolog. Importance is the level,
not a separate file:

| Level | What goes there |
| --- | --- |
| info | the run header (`LogRunHeader`, once per run: version, commit, OS/arch, Docker Engine and Compose versions, work folder, installation id, config version, air-gap/quiet/dry-run/accessible/debug, the command line with `SecretFlags` redacted); start and end of every state-changing action (`ActionStart`); decisions (`LogDecision`/`LogInstance`); slow steps (`TimeStep`); every Docker command that changes something; configuration writes; a scheduled job's summary; failed dashboard requests (status ≥ 400 but 401, 409, 429); GUI server start/stop, idle shutdown, non-loopback binds, shutdown requests |
| warn | as before, plus security events — failed GUI logins and lockouts — through `core.LogSecurity` |
| error | failures, including `Execute`'s final line, "`` `<command>` failed (reference <run>/<op>); details in logs/chem_orc.log ``", with `ref` and its cause |
| debug | only with `--debug`: prompts and non-secret answers, menu hops, queries (`ps`, `inspect`, `--version`) and their failures |
| trace | only with `--debug`, **dropped when the log rotates**: GUI requests (method, path, status, duration — never the query string), WebSocket/console chatter, spinner/progress, command output of queries, status polling |

`--debug` sets the global level to trace. The console shows engine's `NotifyUI` messages
and the CLI's own lines (debug only with `--debug`, trace never); quiet runs show nothing.

**Where it goes.** `core/log-writer.go` rotates the file at `LogMaxBytes` into
`logs/chem_orc.log.1.gz` … `.LogKeepRotated.gz` (gzip; constants in `core/constants.go`), 0600.
Several processes share the file, so every write holds `.chem_orc.log.lock` and stats the path
to follow a rotation done by another process. Rotation happens under that lock: the file is
renamed to `.1`, then rewritten to `.1.gz` without its trace lines (`compressRotated`; the
plain file is removed only once the `.gz` is in place, and a plain `.n` left by a failed
compression is shifted like the others and still read). A failed write never fails the
command. `plainLogWriter` strips colour codes before the writers.

**Warn file.** `splitLogWriter` (`core/log-files.go`) sends every line to
`logs/chem_orc.log` and warn, error, fatal and panic lines also to `logs/chem_orc.warn.log`, a second
`rotatingLogWriter` on the same lock with its own, smaller size and longer count
(`LogWarnMaxBytes`, `LogWarnKeepRotated`). Lines are written twice rather than moved, so
each file is complete on its own and a reader of the full log needs no merge; only a reader
that wants history older than the full log keeps (`system check log`) looks at the warn file too.

**Readers.** Everything that reads the log goes through `core.OpenLogParts` (opens every
file under the lock, oldest first, `LogPart.Reader` gunzips), and everything that deletes it
through `core.LogFileNames`: the support bundle (compressed files are added
decompressed, redacted), `instance check log-dump` (files as they lie on disk), `system check log`,
uninstall, and the secrets test (`engine/log-secrets_unix_test.go`). Add a file to the family
there, not at the call sites.

**Is 5 MiB x 30 enough?** What matters is how far back the log reaches, not its size. An
info line is about 250-400 bytes. A quiet site writes a run header (about 1 KiB) and a few
lines per command, so a few hundred KiB a day; a busy one (hourly snapshots of several
instances, a dashboard in use, daily jobs, failed-request lines) a few MiB a day. Ten plain
5 MiB files, the earlier layout, held days on a busy site, and with `--debug` (debug lines
are kept; only trace is dropped) hours. JSON log lines compress about 10:1, so the same
disk now holds 30 files for about 15 MiB plus the 5 MiB live file: three times the history
for a third of the disk. The file size stays 5 MiB: a rotation compresses a file under the
lock, which at 5 MiB takes well under a second, and a bigger file would make every other
chemOrc process wait longer. Warn and error lines are a few percent of the volume, so the
warn file (2 MiB, 20 files, about 6 MiB of disk) reaches back at least ten times as far as the
full log; that is where a failure from last month is found. If a site needs more, raise
`LogKeepRotated`; nothing else depends on it.

**`system check log`** (`cli/system-check-log.go`, the reading in `core/log-query.go`) is the
admin's filter: `--run`, `--op` (also `<run>/<op>`, and the lines of the operations inside),
`--instance`, `--level` (minimum), `--since` (a duration, `Nd` days, or a time), `--json`.
`ReadLog` reads the family oldest first; warn-file lines older than the oldest line of the full
log come first, newer ones are skipped (they are in the full log too). It is a *start-up-free*
command (marked `startupFree`): the root pre-run returns before the Docker check, the
configuration lock, the history hook and the welcome, and `initConf` skips `core.InitConf` for it
(it asks `rootCmd.Find` about the command line, since a cobra initializer has no command), so a
broken `chem_orc.yml` or a missing Docker cannot stop it. Such a command must not set
`lastCommand`, whose deferred cleanups touch the configuration. `gui connect` is a
*client-only* command (`clientOnlyCommands`): the pre-run writes the run header and the welcome
and returns before the Docker check, the migration, the identity key, the image and telemetry
questions, since the machine may hold no installation. The dashboard's equivalent is
`GET /api/system/log?run=&op=&instance=&level=&since=&limit=` (`api/system-log.go`): the newest
`limit` matching lines (default `LogViewDefaultLines`, at most `LogViewMaxLines`) as JSON, each with
`line`, the text the CLI prints for it (`FormatLogEntry`), and `truncated` when older ones were
left out; the dashboard's Logs tab shows them. The raw file stays in the workspace view.

**Dashboard errors** (`api/client-log.go`, `frontend/src/lib/util/client-errors.js`). The page reports
uncaught errors, unhandled rejections and failed API calls (any status from 400 but 401, 409 and
429, or no answer while the page believes it is connected) with `POST /api/system/client-log`; the
server logs one line, `iface` `dashboard` (`core.DashboardLog`, the same file and context as
`ZLog` with its own `iface`, so the line never carries two), at warn for a 4xx answer and at error
otherwise, with `kind`, `page`, the failed call's `method`/`path`/`status`/`ref` (the
`X-Chemorc-Ref` the server returned for it) and the report's own `req`. Limits: the body is capped
(`ClientLogMaxBytes`, 413), texts are cut (`ClientLogMax…`), every text goes through
`RedactText`, URLs lose their query, and at most `ClientLogRateLimit` reports per
`ClientLogRateWindow` are logged (429; the next accepted line says how many were `dropped`). The
route is exempt from the operation gate, so a page that fails during an operation can still say
so. It cannot loop: the page sends a report with the original `fetch`, which its failed-call hook
doesn't see, the hook skips the report's URL, a failed report is dropped without retry, and the
page rate-limits and de-duplicates before sending. Tests that read the log use
`core.SetLogWriterForTest`.

**Operation references** (`core/op-ref.go`). `ActionStart` makes each action an
operation with a short random id (`NewOpID`, `OpIDBytes` bytes); every line written while
it runs carries it as `op`, and the enclosing operation's as `parent_op` (`opHook`, added in
`withContext`). An `OpError` records it as `op_id` (its `op` is the operation's name). The
ids live on one stack per process (`PushOp`/`CurrentOp`), since engine has no context to pass
down. `ReferenceFor(err)` is what the user quotes: `<run>/<op>` of the OpError's operation,
else of the innermost failed action whose error `err` carries, else of the last failed
action, else just `<run>`. `cli.Execute` writes it on the final line (with `ref`); quiet runs
print nothing. The dashboard's server gives each request an id (`req`, in `requestLog`),
returns `<run>/<req>` as `X-Chemorc-Ref` (`RefHeader`) and as `ref` in a JSON error body
(`refWriter`, which passes `Flush`/`Hijack` through), and the operation gate makes a
mutating request's id the current op. The frontend's `errorText` (`http-error.js`) puts
"(reference …)" after an error. **Known limit**: GETs are not serialised by the gate, so a
line a concurrent GET writes can carry the running action's `op`.

**Scheduled jobs** (`cronJobEnded` in `cli/root.go`). A run with `iface` `cron` ends with one
info line: `job` (the command path), `instance`, `result`, `duration_ms`, `ref`. A failure is
remembered in `CronFailuresFilename` (0600, in the work folder, under a file lock; not in
`chem_orc.yml`, which can't be written while the dashboard holds its lock) and cleared by
the job's next success; the next non-quiet interactive run (`announceCronFailures`) and the
dashboard (`cronFailures` in `GET /api/system/info`, cleared by
`POST /api/system/cron-failures/clear`) say it once. Uninstall removes the file.

**Backup freshness** (`engine/backup/freshness.go`) complements it: a job that never
runs fails nowhere. `BackupFreshness` compares the newest full snapshot (by its stamp) and
the newest archive (`ArchiveStampFilename` in the archive folder, written after each
successful archive: restic's own files are root's and private) with twice the interval of
the recorded schedule (`backup_schedule`, `CronInterval` walks two years of the cron
expression), or `BackupStaleDays` without one. `announceStaleBackups` (next to
`announceCronFailures`, same conditions) writes one warning line per run;
`instance check status` and `GET /api/instances/:name` (`backupFreshness`) show the ages.
The schedule is recorded in `chem_orc.yml` by `SetBackupSchedule`/`SetAllInstancesSchedule`
(the crontab still runs the jobs), so the snapshots' settings files carry it.

**Recovery** (`instance new from-backup --scan`; `engine/recover-scan.go`, `recover-prepare.go`,
`recover-site.go`): `ScanForRecovery`
reads a folder (sets by the `name` in their settings files, `backup.SnapshotsIn`; archives
by their folder's name, opened with `backup.ResticRepo` and the password from the credentials
files given for the run (the scanned folder's own `chem_orc.credentials`, `--credentials-file`),
then from this work folder's own file;
chemCLI 0.2's loose files); `PrepareRecovery` picks the set, or turns the newest archive
into one (`backup.ArchiveToSet`, into `instances/.recover-<internal>`); `RecoverInstance`
builds with `InstanceRestore` and starts with the restore's seams (`replaceStart`).
`RecoverSite` is what all three interfaces call once the questions are answered: it prepares every
chosen source first, offers the installation identity (`SiteRecoveryOptions.OfferAdoption`, only
for the first instances), rebuilds one after the other, a failure not stopping the rest, and
always cleans up. The facts a form needs come from `RecoverySource` (`HasSchedule`,
`HasBackupsToCopy`, `KeepsArchiveAt`, `MissingKeys`), `CanAdoptInstallation` and
`StillMissingKeys`. The API is stateless: `POST /system/recovery/scan` and `/run` both take the
place (a `folder`, or `location` with `variables`, `keyFile` and `password`, which are never
logged or answered) and the run scans again; unknown or unrecoverable names are 400 before
anything is made, a missing key is 422 with `missingKeyIds`, and a run answers 200 with an
outcome per instance and `failed`. `GET /system/recovery/storages` lists the storages for the
form, which has no instance to ask. The dashboard's dialog is `RecoverSiteModal.svelte` with
`recover-site.svelte.js`; its fields of the place are `PlaceFields.svelte`, shared with the
places of an instance's snapshots and archives (`BackupPlace.svelte`).

**The support bundle** (`engine.SupportBundle`, `system maintain support-bundle`): the log
and rotated files, `chem_orc.yml`, each instance's compose files and `docker compose
config` (`backup.ComposeConfig`), container log tails (`ContainerLogTail`, as in every backup), docker
version/info, `ps -a`/networks/volumes filtered by `InstallationLabel`, free space, each
companion's files (`core.Companions`, minus `HistoryNeverTrack`) and container log tails. `--with-pii` (`SupportBundle(dest, true)`) adds the last `SupportBundleELNLogTail` lines of each
ELN log file (`shared/log`, `tailFile` reads from the end), as `instances/<name>/eln-logs/`, secrets still
redacted; README.txt and the file name (`SupportBundlePIIInfix`) say so. YAML goes through
`core.RedactYAML` (every value under a secret-named key, `IsSecretName`, also where an alias
leads there or the key is a collection or binary; comments too, commented-out settings and
sections included), everything else through `RedactText`. `TestSupportBundleHoldsEverythingAndNoSecret` plants fake
secrets in every source and fails if one reaches any member: extend it with any new member.

**Rules** (the guard test `internal/guards/log-guard_test.go` enforces the first three):

- **Typed fields only**: `.Str`, `.Int`, `.Err`, `.Dur`, … Never `.Interface(`, `.Any(`
  or `.Fields(` with a map — reflection can dump whole structs, secrets included.
- **Never zerolog's `.Fatal()` or `.Panic()`**: `.Fatal()` calls `os.Exit` (skipping every
  deferred cleanup and the config lock release), `.Panic()` panics outside the recover
  model. Return the error (`core.Failure`); `core.Fatal`, in the interfaces only, logs at error and
  raises a `*fatalError` that keeps its cause.
- **Wrap, don't flatten**: an error passed to `core.ToError`/`fmt.Errorf` uses `%w`, never `%v`
  or `%s`, so `errors.Is`/`errors.As` work up to `Execute` and the API.
- **The error goes in `.Err(err)`, not in the message.** The message says what chemOrc was
  doing, the `error` field why it failed. `LogWarn(err, …)`/`LogFatal(err, …)` do this;
  `LogDebugErr` is the debug variant. The console prints the error's message after the
  line.
- **Errors with facts are an `OpError`** (`core/errors.go`): `Op`, `Instance`, `Cmd`,
  `ExitCode`, `Output` (the first `OpErrorHeadLines` and last `OpErrorTailLines` lines with "… N lines …" between, redacted; `OutputExcerpt`), `Err`. A failed Docker
  command returns or logs one (`NewCommandError`); `zerolog.ErrorMarshalFunc` writes it as
  an object (`{"error":{"message":…,"op":"docker compose up","exit_code":1,"output":…}}`),
  any other error as its text. Return it up unchanged and **log it once, where it is
  handled**. Several errors: `errors.Join` or `.Errs`, not a joined string.
- **Core actions** start with
  `done := ActionStart("snapshot", givenName); defer func() { done(err, recover()) }()`:
  an info line at the start and one at the end with `action`, `instance`, `outcome`,
  `duration_ms` and `op` (a fatal is reported as the failure and raised again). Pass the
  action's error result, not `nil`, or a failure reads "done" and its reference is lost.
  `WithInstance(name)` is the logger with `instance` set for other lines about one instance.
- **Slow steps inside an action** (a pull, `compose up`, waiting for the instance, a dump,
  a restore, an archive) are timed: `timed := core.TimeStep(givenName, "database
  dump")`, then `timed(err)` writes one info line with `step`, `duration_ms`, `outcome`.
- **Core helpers notify the interface through a zerolog hook** (`uiHook`): one call writes
  the line and shows it, so log and screen can't drift apart. Lines that are for the file
  only use `ZLog` directly.
- **Decisions chemOrc takes on its own** are one line each, with typed fields `decision`
  (what was decided), `choice`/`kind`, `reason` and the facts it rests on (`file`, `line`,
  `network`, `id`, …). One the user should see goes through
  `core.LogInstance(givenName, level)` (shown like `LogInfo`): which `compose.yml` a new
  instance gets, what happens to the admin's file, each tied entry, each clash, proxy
  networks connected or removed. One for the log only goes through
  `core.LogDecision(givenName, decision)` (info; `givenName` "" for the installation):
  the upgrade target and why, the eln port binding in `compose.orc.yml`, a proxy network
  created or kept, the installation key kept/healed/made, the takeover's classification per
  instance, a skipped step (an upgrade's pull, telemetry). **Every new branch that chooses
  gets one**.
- **Secrets**: never log tokens or passwords; `InfoWithSecret` shows a message with a
  secret on the console and writes it redacted. `RedactSecrets` masks `…password=…`-style
  values, secret-named JSON fields and URL passwords in command lines and output; every
  command line, command output (OpError, trace, a quiet run's streamed lines) and error
  text built from output goes through it. `TestNoSecretReachesTheLog`
  (`engine/log-secrets_unix_test.go`) runs representative flows with planted secrets in the
  configuration, the environment, the command line and a fake docker's output, then scans
  every line of `logs/chem_orc.log`: add a flow there when you add a path that logs what a
  command prints.
- Recovered panics (real bugs) are logged at error with `debug.Stack()` as a `stack` field;
  nothing else logs stacks.

### Input validation (`core/validate.go`)

- `core.TextValidate` — rejects empty input, whitespace, the shell/Ruby
  metacharacters `'`, `"`, `\`, `$`, `` ` ``, and `;`, `&`, `|`, `<`, `>`, `(`, `)`
  (a generated crontab line runs through `/bin/sh -c`). Used for instance names, service
  names, and other identifiers that flow into `argv`-based container commands.
- `core.EmailValidate` — `TextValidate` plus a regex allowlist for email shape.
- `core.PasswordValidate`/`core.NameValidate` — deliberately permissive (allow
  spaces/quotes) since these values are marshaled as JSON and piped to a Rails
  script via stdin ([Talking to Rails](lifecycle-and-backups.md#talking-to-rails-runrailscommand-and-the-user-management-commands)), never interpolated into a shell command or SQL string —
  there's nothing to inject into.
- `core.InstanceValidate`/`core.AddressValidate` — instance-existence and
  URL-shape checks respectively, layered on top of `TextValidate`.
- `core.NewInstanceNameValidate` (`core/reserved-names.go`) — a new
  instance's name: `TextValidate`, no `.`, `/`, `\`, `:`, lowercase, not taken, not
  reserved. The CLI and the dashboard both use it.

### Outbound requests (`core/net-client.go`)

Every request chemOrc makes to the outside goes through this file, never through
`http.DefaultClient` or a client with its own limits, so that each has a time limit and a decided
way to carry on:

- **`core.NetClient()`** — a client cloned from `http.DefaultTransport` with the connect, TLS
  and first-byte limit (`NetConnectTimeout`). The proxy variables are read each time it is made
  (`HTTPS_PROXY`, `HTTP_PROXY`, `NO_PROXY`). It has no overall timeout; bound the request with a
  context, or set `Client.Timeout` for a call that has its own limit (IdP metadata, ping).
- **`core.NetGetBytes(url, headers, limit)`** — a small API or JSON request, limited in total by
  `NetRequestTimeout`; a status of 500 or above is an error, any other status is handed back.
- **`core.DownloadFile(url, dest)`** — a file. It ends when no byte arrives for
  `NetStallTimeout` (a stall limit, not a total one), writes to `dest + NetPartialSuffix`, checks the
  length the server promised, and renames into place only when complete; a failure removes the
  temporary file and leaves an existing `dest` alone. The error says what failed and what to do.
  It is a variable: tests stub it, or wrap the original to point it at an `httptest` server.

The limits are constants in `core/constants.go`; the working values are the fields of
`core.NetTimeouts`, which tests shorten (a few hundred milliseconds). What the caller does with
a failure is its own decision, logged as a decision line (`network request failed`: url, time
taken, error): background checks fall back (`GetLatestVersion` reports the running version,
`FetchMatrix` the embedded matrix, the image history the embedded list); what a command needs
returns the error before anything is changed. `core.GitHubFailedThisRun()` tells a background
check that GitHub just failed, so that it skips its further requests instead of waiting again.
Tests that need a server to count as GitHub add its host to `core.GitHubHosts`.

Every request to a GitHub address (`GitHubHosts`) records its outcome in the state section of
`chem_orc.yml` (`core/github-reach.go`): `GitHubReachedKey` on success, rewritten only when it
moved by more than `GitHubReachedWriteInterval`, and `GitHubFailingSinceKey` on the first failure. A
failure with the last success more than `GitHubUnreachableWarnDays` ago (or, with none, the first
failure that long ago) gives one warning per run. `core.GitHubUnreachableNotice(now)` returns the
same line for `instance check status` and the dashboard (`githubNotice` in `/api/system/info`); it is
empty on an air-gapped installation and when `--disable-autocheck` is set.

### History of chemOrc's files (`engine/history/history.go`)

An opt-in (`history.enabled` in `chem_orc.yml`, default `core.HistoryEnabledDefault`)
git repository at `<work folder>/.chemorc/history.git` whose work tree is the work
folder. It uses the system `git` binary, never a Go git library.

- **The git helper.** Every git call goes through `historyRepo.run`: the binary's
  absolute path from `exec.LookPath` (once per process, version-checked against
  `core.HistoryMinGitVersion`), explicit `--git-dir`/`--work-tree`, an environment
  with every `GIT_*` variable removed and `GIT_CONFIG_NOSYSTEM=1`,
  `GIT_CONFIG_GLOBAL=<os.DevNull>`, `GIT_TERMINAL_PROMPT=0`, a fixed author and
  committer (`chemOrc <chemorc@localhost>`), `-c` overrides for signing, hooks,
  autocrlf, fsmonitor and automatic gc/maintenance, a timeout
  (`core.HistoryGitTimeout`) and no stdin. Errors are wrapped (`%w`) with the git
  command and its stderr. It is not one of the execution seams above on purpose:
  tests run a real git in a temp folder (skipped when git is absent) and swap
  `historyLookPath` to simulate a missing git.
- **The allowlist.** `core.HistoryAllowlist` (gitignore patterns rooted at the work
  folder) is written to the repository's `info/exclude` as `*` plus re-includes, then
  `core.HistoryNeverTrack` (keys, certificates, locks). Staging empties the index and
  adds exactly the allowlisted files that exist, ignoring the user's own `.gitignore`;
  a file over `core.HistoryMaxFileSize` is skipped with a warning. **To track another
  file, add its pattern to `HistoryAllowlist`** (files only, never a whole folder)
  and extend `TestHistoryAllowlist`.
- **The hooks.** Recording is central, never per command. CLI: the root
  `PersistentPreRunE` calls `historyBeforeCommand` (commits hand edits as "changes
  made outside chemOrc") for every command not marked `readOnly`
  (`cli/command-traits.go`), under the locks `lockConfigFor` took; `historyAfterCommand`
  runs when the command ends — in `dispatch` for a command picked from a menu, and
  in `Execute` otherwise, so failed commands are recorded (marked "(failed)").
  API: the single-operation gate middleware ([The GUI server](dashboard-server.md#the-gui-server-idle-shutdown-session-state-and-the-single-operation-gate)). Nothing is recorded under
  `--dry-run`, and a recording failure is only a warning. An action can name its
  entry with `history.HistoryNote` (the upgrade does: "ELN 3.1.5 → 4.0.2"); otherwise
  the entry lists the changed files. Trailers: `Chemorc-Version`, `Chemorc-Run`
  (`core.RunID()`, one random id per process) and `Chemorc-Iface` (`cli`, `gui`, or
  `cron` for a quiet backup command without a terminal).
- **Restore** (`HistoryRestore`) writes each changed file from `git cat-file blob`
  itself (keeping the mode of the file it replaces, 0600 for a new one) rather
  than `git checkout`, which would reset `compose.orc.yml` to 0644. Which
  instances it touches: their folders' files, or their entry in `chem_orc.yml`
  (compared parsed); running ones make it refuse (`historyInstanceRunning`, a
  seam). It then reloads `Conf` with `SafeViper.Reload` — `ReadInConfig` alone
  would keep values `Set` earlier in the process, which win over the file.
- **Prune** (`HistoryPrune`) re-roots: `write-tree` of the staged current state,
  `commit-tree` without a parent, `update-ref HEAD`, then `reflog expire
  --expire=now --all` and `gc --prune=now` — the only place gc runs. `instance
  maintain remove` offers it interactively (`offerHistoryPrune`).
- **Secrets.** `.chemorc/` is 0700 and the repository is created with
  `--shared=0600`, so its files stay readable by the owner only.

### The onboarding (`engine/onboarding.go`)

Before the first instance exists, the CLI and the dashboard walk through the same short list
(`engine.OnboardingSteps`, in that order). The first step, outside that list, is the first
instance itself: it is made with its image download deferred (`NewInstance.DeferSetup`), and the
optional steps follow while the images come: the history of chemOrc's files, the System Dashboard,
the reverse proxy, Dozzle, the Network Dashboard, and what to share with the developers. The last
screen follows the instance's setup (and the plugins') until the instance runs. Core owns
the steps and their wording: `engine.OnboardingStatus()` returns the `Welcome` and `FirstInstance`
texts and each step with `Title`, `Text` (what it is, why it helps), `Cost`, `UndoCLI`,
`UndoDashboard`, `Place` (where the dashboard has it), `Action` (what "yes" does, the button's
text), `Recommended` (the suggested answer), `Plugin` (an add-on with containers of its own,
marked as one on both sides), for the proxy `Choices` (nginx, Traefik, Apache) and
for the telemetry step `Sharing` (its two questions with what each sends). Neither side keeps a
copy of the texts.

- **State.** One key per step, `cli_state.onboarding.<step>`, `done` or `skipped`
  (`engine.RecordOnboarding`, which writes `chem_orc.yml` and logs a decision line with the
  choice and the reason; a dry run stores nothing). A step's state is, in this order: `done`
  when its feature is on (`history.enabled`, the tool's or the proxy's compose file), whatever
  was answered; the stored answer; `unavailable` with a `Reason` when it can't be done here
  (air-gapped without the companion's images, checked with `core.MissingImages`); else `pending`.
- **Left out.** A step that is of no use here is not in the list at all, so it is never counted,
  shown or reported; a debug line says why. That is the history while git is missing or too old
  (`engine.OnboardingGitCheck`, a seam for tests), and the telemetry step where nothing can be sent
  (air-gapped, no receiver address), and the Network Dashboard while no reverse proxy is set up and
  the step is unanswered: it reads the proxy's log, so its step appears once the proxy step is done
  (`engine.OnboardingStartTool` refuses it without one). The Plugins page keeps its card but blocks
  setting it up, with the reason, while there is no proxy (the CLI and the API still accept it).
  Everywhere else the history reports a git problem with
  one message (`history.GitError`, texts `core.HistoryGitMissingMsg`/`HistoryGitOldMsg`);
  `GET /api/system/history` carries it as `gitProblem` (empty when git is fine).
- **Show and Offer.** `Show` is true while no instance exists: the dashboard then has its page.
  `Offer` is true when a step is pending too: the CLI then asks. Unavailable steps don't keep it
  open. The dashboard keeps its page after the first instance is made from it (a page-local
  flag, `onboarding.active`, until **Open the instance**), though `Show` is false by then.
- **Actions.** `engine.OnboardingEnableHistory(iface)` is `HistoryEnable` (writing
  `chem_orc.yml` first if there is none) and `done`. `engine.OnboardingStartTool(step)`
  configures the step's web tool (`engine.OnboardingTool`) with its usual settings on the first free
  port from its default, starts it, logs the start's duration
  (`TimeStep`, it may pull the image) and stores `done`. A failed action stores nothing, so
  the step is offered again; the configuration of a tool that didn't start is taken back, as it
  would count as done. The dashboard sets a plugin up in the background (see API); the CLI collects
  the plugins answered yes and starts them at the end, after the instance. The proxy has no engine action of its own: the CLI runs
  `system plugins proxy configure --type <type>` through
  `dispatch`, and stores `done` when it succeeds; the dashboard opens the Plugins page's
  Reverse Proxy form with the type chosen, and the step counts as done once the proxy is
  configured.
- **Telemetry and the mailing list.** `engine.OnboardingShare(telemetry, email)` is the step's yes,
  `engine.OnboardingShareNothing()` its no. Both note the two questions as asked at this version
  (`asked_version`, `register_asked_version`), so they come back only after an upgrade. While
  there is no instance, only the onboarding asks them: the pre-run (`telemetryAtStart`) asks once an
  instance exists, if they were never answered, and after each upgrade. The monthly report
  waits for the first instance too (`SendTelemetry`).
- **CLI** (`cli/onboarding.go`, `offerOnboarding`). Called from the root command's run
  (the bare `chemOrc`) when no instance is selected, at the top level only. Not in quiet mode,
  without a terminal, in a dry run, while a takeover is pending or while the dashboard holds
  the configuration. It first makes the instance (`processInstanceCreateCmd`, `freshExtras`,
  `InstanceCreate` with the setup deferred; seam `onboardingCreateInstance`; declining the first
  question makes none), then asks the steps, then runs `setUpFirstInstance` (`engine.InstanceSetup`
  with Docker's own progress, then the start; seam `onboardingSetUpInstance`; a failure is said and
  does not end the run) and the plugins. Each step's state is read again when its turn comes: a
  proxy set up in its step makes the Network Dashboard a question. Each question carries its explanation as the huh
  description (`confirmDescribed`, `selectDescribed`; in accessible mode, whose plain prompts show no
  description, the explanation is printed first). Then the root menu offers install.
- **API** (`api/onboarding.go`). `GET /api/system/onboarding` answers
  `{onboarding}`; `POST /api/system/onboarding/:step` takes `{"choice": "do"|"skip"}`
  and answers the same plus `message`. `telemetry` with `do` also takes `telemetry` (bool) and
  `email`; `proxy` takes `skip` only. A plugin's `do` may add `"background": true`: the request
  answers at once and a job (`api/onboarding-tool-jobs.go`) runs `engine.OnboardingStartTool`. Like
  the setup of an instance (`api/instance-setup.go`) it waits for the gate with `waitForGate`, and it
  does not ask for it while an instance is being set up, so the instance comes first. Both answers
  carry `toolJobs`, `{step: {state: waiting|downloading|failed, error}}`; a failed job leaves the
  step pending and a new `do` runs it again; a dry run describes it and starts none. The POSTs
  go through the single-operation gate and the history hook like every other.
- **Dashboard** (`frontend/src/lib/state/onboarding.svelte.js`, `GettingStartedView.svelte`). The
  "Getting started" page is the first of the installation's pages in the navigation while `Show` is true, and the page opened on
  load then. Its first step is the first instance (the New Instance dialog, `background: true`);
  once it is made the page stays, with the other steps (a plugin's yes sends `background: true`
  and the state polls `toolJobs` every two seconds while one waits or runs) and a last section that
  follows `instance-setup.svelte.js` (`InstanceSetupNotice`) and the jobs; **Open the instance**
  (`onboarding.finish()`) ends it and the dashboard goes to Instance. On any other page the global
  setup notice is shown as before. `PluginBadge.svelte` marks the plugins here and on the
  Plugins page.
