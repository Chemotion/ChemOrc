# Chemotion ELN CLI & Dashboard Developer Guide

This is a reference manual for developers working on the `chemOrc` repository: the
internal design of `engine` (business logic), the parts of `api` (the GUI's HTTP
backend) that are load-bearing for understanding `engine`'s design, `frontend`
(Svelte 5 dashboard) internals, and the conventions the codebase follows. It is
organized by subsystem, not chronologically. Why the big things are the way they are is in
[Design decisions](design-decisions.md).

---

## 1. Architectural layers

```mermaid
graph TD
    A[cli - Cobra console front] --> C[engine - orchestration logic]
    B[api - Marten REST backend] --> C
    D[frontend - Svelte SPA web UI] -- "/api requests" --> B
```

- **`engine/`** — all business logic: instance lifecycle, configuration
  (`core.Conf`), compose file generation/rewriting, backup/restore, users, patches,
  proxy/web tools, self-update. Knows nothing about Cobra or HTTP. Does not prompt for
  input and does not call `os.Exit` (see §7 on the error model).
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
  │   │                   · archives (show · set · test · local)
  │   ├── users           list · describe · create · update · unlock · reset-2fa · delete
  │   ├── upgrade
  │   ├── maintain        console (shell · rails · psql) · files (in · out) · reset · remove
  │   └── new             fresh · from-backup · duplicate (local · remote)
  ├── system              what acts on the whole installation
  │   ├── instances
  │   ├── check           info · addresses · log
  │   ├── plugins         proxy · dozzle · goaccess · glances (status · configure · start · stop)
  │   │                   · sign-in oidc (show · set · test · disable)
  │   │                   · sign-in shibboleth (status · apache · idp · register · sign-in · app-id · check)
  │   ├── history         list · show · diff · enable · disable · restore · prune
  │   ├── telemetry       status · preview · enable · disable · register
  │   ├── completion      enable · disable
  │   └── maintain        cleanup · update · parcel (request · export · import · upgrade · image · load)
  │                       · files (list · view · edit) · support-bundle · uninstall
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
  after 5 minutes of inactivity (§6). It calls the exact same `engine` functions the
  CLI does — the GUI is a second front end onto `engine`, not a separate
  implementation of instance management.
- **`frontend/`** — Svelte 5 SPA, embedded into the binary via `//go:embed
  all:frontend/dist` in `main.go` and served by `api/api.go`'s fallback handler.
  Its internals are covered in §11.

### Package layout of `engine`

`engine` is a set of packages, not one folder of files. Each package sits at a rank, and a
package may import only packages of a lower rank, never one above. The compiler would
catch a cycle, but the ranks also forbid sideways habits that are legal Go;
`internal/guards/layering_test.go` fails the build if a package breaks them.

| Rank | Package | Imports (inside chemOrc) |
| --- | --- | --- |
| 300 | `cli` | `api`, `engine`, `core` (package variables), `engine/proxy` (one sentinel error) |
| 200 | `api` | `engine`, `core` |
| 100 | `engine` | all packages below |
| 95 | `engine/parcel` | `compose`, `config`, `core` |
| 90 | `engine/patch` | `backup`, `compose`, `core` |
| 85 | `engine/proxy` | `compose`, `config`, `core` |
| 80 | `engine/backup` | `compose`, `core` |
| 70 | `engine/compose` | `config`, `core` |
| 55 | `engine/webtool` | `core` |
| 60 | `engine/dozzle`, `engine/goaccess`, `engine/glances` | `webtool`, `config`, `core` |
| 50 | `engine/config`, `engine/history` | `core` |
| 10 | `engine/patchfeed` | nothing |
| 0 | `engine` | nothing |

The ranks allow more than is used today: a package may import any package of a lower rank.
`config` and `history` share a rank, so neither may import the other.

| Package | What it holds |
| --- | --- |
| `core` | The foundation. Shared state (`Conf`, `WorkDir`, `CurrentInstance`), every named constant (`core/constants.go`), logging, the `OpError` type, the exec and Docker seams, the `Instance` model, ELN version parsing and the ELN minimum, crontab helpers, `ProxyPublicURL`, `InstanceStatus`, file locks. |
| `engine/config` | Reading, writing and validating the config files chemOrc edits. |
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
services next to the instances (the reverse proxy, Dozzle, GoAccess, Glances; ShuttleBuilder in 3.1) are entries of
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
`engine`), give it a package at a rank below `engine` that sets its hooks and writes its
compose file with `ComponentLabel` and the installation's label on every container, import
that package from `engine` (as `system-cleanup.go` does for the two today, so its `init` runs),
and add its `cli` command under `system plugins` with `Use: core.<X>Companion.Name`.
Tests can add a third entry with `coretest.FakeCompanion`; the uninstall, cleanup, image
and support-bundle tests do. Not in the registry yet (3.1, with ShuttleBuilder): proxy routes
for a companion, a companion on an instance's network, backing up a companion's database.

**Reserved instance names (`core/reserved-names.go`).** `ReservedInstanceNames`
is the one list (with reasons, a trailing `-` marks a prefix: `retired-`), compared without
regard to case, plus every companion's name. `NewInstanceNameValidate` is the one validator
of a new name (the CLI's and the dashboard's); `RefuseReservedName` logs the refusal as a
decision and is called by every engine entry point that takes a new name before it changes
anything (`InstanceCreate`, `InstanceRestore`, `InstanceDuplicate`, `InstanceReplace` with a
new name, `RecoverInstance`; `RecoverySource.Recoverable` says so in the scan). A
replacement that takes over the old name passes `DetailKeepsName`. Existing instances keep
reserved names; the takeover and `--all-instances` warn once (`ReservedNamesWarning`).

**Removing the chemCLI takeover.** The takeover of chemCLI 0.2 folders is deprecated: it is
for the move from chemCLI to chemOrc, and goes once the maintainers decide chemOrc is the
standard (no date is set). It is kept removable in one piece:

- Delete: the package `engine/takeover/` (the classifier, its tests and test data included),
  `cli/takeover-chemcli*.go`, `core/coretest/takeover-chemcli.go`, the
  `.gitignore` line that lets the test data in and
  `payload/chemcli/` (ELN 3.1.5's compose file).
- Cut the call sites: `main.go`'s embed of `payload/chemcli/*.yml`;
  `handlePendingMigration` in `cli/interactive.go` and its call in `cli/root.go`, and
  `takeoverHint()` in `cli/root.go`'s menu; `core.PendingMigration` and the
  `PendingMigration` checks in `PersistAirgap` and `PersistAccessible`;
  `core.ChemCLIRecommended*` and `InstanceEnvFilename` if nothing else uses it; every name
  marked "ChemCLI takeover only" (`git grep "ChemCLI takeover only"` finds them all), among them the
  constants in `core/constants.go` (`ChemCLILabelProject`,
  `ChemCLIComposeFilename`, `ChemCLIOverrideFilename`, `ChemCLILogFilename`,
  `ChemCLITakeover*`, `ChemCLIPullinFolder`, `ChemCLIRecommended*`, `ChemCLIComposeURL*`,
  `ChemCLIReleaseCompose*`, `ChemCLIConfigVersions`, `ChemCLILeftovers`,
  `ChemCLIInstanceLeftovers`, `ChemCLIComposeCommits`, `ChemCLIEmbeddedCompose`,
  `EmbeddedFile`) and `config.GetEmbeddedFile` if unused.
- The tests that go with them are those files' own; nothing else depends on the fixtures.
- Keep: the refusal of chemCLI 0.1 (`ChemCLI01*`, `InitConf`), and turn the detection of
  `chem_cli.yml` into a refusal of the same kind ("take this chemCLI 0.2 folder over with
  chemOrc <last version with the takeover> first"), so that a chemCLI folder is never
  taken for a fresh install. Keep `WriteOverrideCompose`'s check for volumes chemCLI made
  (they carry `net.chemotion.cli.project` for good). The three-file layout, the plain-HTTP
  warning and the admin's `compose.override.yml` are not part of the takeover.

---

## 1a. Building from source

End users install a prebuilt release binary (see `docs/user-guide.md`) — building
from source is only needed when developing chemOrc itself:

```bash
cd frontend && npm run build && cd ..   # build the embedded Svelte dashboard into frontend/dist/
CGO_ENABLED=0 go build -o chemOrc main.go
```

- `main.go` embeds the Svelte build output via `//go:embed all:frontend/dist`, so the
  frontend must be built *before* `go build` picks up a fresh copy of it; `api/api.go`
  serves it (with SPA fallback routing to `index.html`) from that embedded filesystem.
- `CGO_ENABLED=0` produces a pure-Go static binary with no dynamic dependency on host
  C libraries (`glibc`, etc.), which is what makes the same binary portable across
  Linux distributions without a matching runtime.
- Regenerate the Cobra command-reference Markdown (`docs/cli/`) after any change to a
  command's `Use`/`Short`/`Long` text or its flags — see §10.
- `.vscode/launch.json`/`tasks.json` (checked in, not personal config) provide ready
  debug configurations for the CLI (`gui`, custom args, per-package test debugging,
  the opt-in Docker integration test) and the frontend (Vitest, Playwright, Chrome
  against the Vite dev server, plus a full-stack compound) — note their header
  comment: every Go config needs `frontend/dist` to already exist, since the
  `go:embed` above is resolved at compile time.

### Releasing

Pushing a tag runs `.github/workflows/release-cli.yml`. The tag becomes the binary's
version through `-X $(go list -m)/core.VersionCLI=<tag>`. The release fails if the
Linux binary's `--version` output isn't "chemOrc version <tag>". That catches a `-X`
path Go silently ignored, as happened in 0.2.x after a repository rename. The workflow
builds one asset per entry in `core.ReleaseAssets` (OS/arch to file name), which
`system maintain update` downloads. A test (`TestReleaseAssetsMatchReleaseWorkflow`) fails if
the workflow and that table drift apart, so change both together.

A tag with a hyphen (`3.0.0-rc.1`) is published as a pre-release: GitHub doesn't make it the
latest release, so no installation is offered it. A pre-release is tagged on its own branch and
leaves `main` alone (the workflow regenerates the command reference on `main` only for a full
release); a full release reaches `main` through a pull request, and its merge commit is tagged. Whoever runs it is offered the final release,
and `system maintain update` never goes back to an older one (`OlderThanThis`).

Everything to do for a new ELN release, for a chemOrc release and regularly between releases is
listed in the [release checklist](release-checklist.md).

---

## 2. Global state: `core.Conf`, `WorkDir`, and why `SafeViper` exists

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
(§4) for its *entire* duration would close the race, but a slow read (e.g. listing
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
  instance/first port/latest known ELN version/the onboarding's answers, §7), `gui_state` (headless GUI session
  port+token, see §6), `instances` (per-instance name/access address/image/port/
  services (the service model, §3)/restic password).
- `core.ConfigJSONSchema` (`core/initialize.go`, embedded from `core/schema.json`
  via a local `//go:embed` — not routed through `DefaultConfigsFS`, since this
  package's own tests exercise `ValidateConfig` directly with no fixture for that)
  is a JSON Schema validated against the parsed YAML (lowercased keys first, since
  YAML keys are case-preserving but the schema is written lowercase) by
  `core.ValidateConfig`, called from `InitConf` for any file already at version
  `3.0`.
- **The chemCLI 0.2 takeover** (`engine/takeover/chemcli.go`, `engine/takeover/chemcli-classify.go`,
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
  the `.chem_orc.lock` of §6), around the read-modify-write so
  concurrent *processes* (not just goroutines) don't corrupt the file, and
  re-indents Viper's output (which hardcodes 4-space YAML) back to the project's
  pinned 2-space convention via `EvaluateYamlExpression` (see §3) — otherwise
  `chem_orc.yml` would end up 4-space while every AST-based compose writer stays
  2-space, an inconsistency that was actually shipped once and had to be fixed.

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
  and Compose would offer to recreate it), on the proxy's and Dozzle's containers and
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

The user-facing summary is [`docs/security.md`](security.md); keep its table in step with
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
  complain about a warning. `ConfigureProxyAt` installs it after all other checks. The key is in no answer, log
  line or support bundle.
- **Let's Encrypt.** `engine/proxy/letsencrypt.go`. One certificate per routed host. With nginx and
  Apache, certbot's own folder is `proxy/certbot/conf`; the web server reads
  `proxy/certbot/served/<host>/` (`_default` for unknown hosts), where chemOrc writes self-signed
  placeholders and the certbot container's loop (`certbotEntrypoint`) copies each certificate and
  then signals the web server. So the web server never sees a missing file and one refused host
  holds up no other. The loop is a shell script inside single quotes: it must contain none.
  `CheckLetsEncrypt` refuses what can't work, `ProxyWarnings` lists what may not.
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
  the *Sign-in* section of Plugins; the CLI's `system plugins sign-in oidc`). It reuses the step and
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
  and the table in `docs/security.md`; for a new TLS group or curve, check every proxy image
  supports it (above). Existing certificates and keys follow at their next renewal; say so in
  the decision line and the docs rather than forcing a reissue.
- **Backup encryption** (snapshot sets, age with the hybrid ML-KEM-768 + X25519 recipient):
  see §5.5.

---

## 3. Compose file handling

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
  Which files can be used is one list, see "Compose sources" in section 4.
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
  `details[DetailAdminCompose]` before `EnsureComposeLayout` would make an empty one).
  `compose.LabelTiedEntries` (`engine/compose/compose-tied.go`) marks the entries tied to
  the old instance with a line comment `# tied to "<old>": same <what>`, through
  yaml.v3 nodes so tags and the admin's comments stay; a file without such entries is
  copied byte for byte. Tied: Traefik router/service labels (`traefik.http.routers.*`,
  `traefik.http.services.*`, `traefik.tcp.*`), host `ports`, `container_name`, and an
  explicit `name:` of a volume or of a non-external network.
- **`compose.orc.yml`** (`core.OrcComposeFilename`) — chemOrc's own overlay:
  per-project labels (`net.chemotion.orc.project=<name>`, and the installation label of §2), generated secrets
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

All targeted YAML rewrites go through the same `gopkg.in/yaml.v3` `yaml.Node`-tree
approach (`core/yaml-node.go`'s `EvaluateYamlExpression` does not use
`github.com/mikefarah/yq/v4/pkg/yqlib`: its dependency tree — hcl, a Lua interpreter,
go-toml, gojsonschema, none of it reachable from chemOrc's actual usage — would
account for roughly a third of the release binary's size):

- **`EvaluateYamlExpression` (`core/yaml-node.go`) and `ChangeExposedPort` (`core/port-exposure.go`)** and
  **`core/gui-state.go`'s `ClearGUIState`** — single-purpose rewrites (re-indent,
  port substitution, top-level key delete) implemented as direct `yaml.Node` walks
  using the same helpers below.
- **AST-based override-compose writer (`engine/compose/services.go`)** — built on the
  `ReadYamlNode`/`WriteYamlNode`/`FindMapValue`/`SetMapValue`/`SetPathValue`/
  `DeleteMapKey` helpers in `core/yaml-node.go`. `WriteOverrideCompose` (the function that (re)generates
  `compose.orc.yml` on every instance create/start/upgrade/service-toggle) uses
  this AST approach specifically because it must **merge into**, not replace, an
  existing hand-edited override file — preserving comments, formatting, and any
  custom YAML tags the user or a previous run added, rather than clobbering the file
  with a fresh `viper.Viper`-serialized one.

Both the `services.go` helpers and the single-purpose rewrites above rely on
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
  `details[DetailPrivileges]`.
- The CLI logs the restart decision; `SetPrivileges` reports `changed` when the level or a
  file changed.

### Determining privileges (repeat on every image pin change)

`core.PrivilegeSets` (in `core/constants.go`) holds, per service of
`payload/compose.yml`, the capabilities it needs after `cap_drop: [ALL]` and
`no-new-privileges`, with the image and digest they were found for. They are only valid for
those images. `TestPrivilegeSetsMatchThePayload` fails ("re-run privilege determination")
when a pin in the payload differs from the table's image, when a service is added or gone.
The procedure, on a host with Docker and the
chemOrc verify kit (`chemorc-verify`, set up in its `.venv-eln4`; `KIT` points at it), never on a
production host; nothing is built, images are pulled when missing:

1. Pull the new images and look at the digests: `tools/privileges/determine.sh digests`
   (compares each pulled image with the table).
2. For each new or changed image, find its set. Start the stack hardened with the current
   table (`KIT=… tools/privileges/determine.sh up`), then let `determine.sh ablate <service>`
   remove one of Docker's 14 default capabilities at a time on the live stack, keeping it only
   when the service's acceptance check fails without it (write a check in `accept()` for a
   service that has none). By hand, `source tools/privileges/lib.sh` gives `try_svc`,
   `try_oneshot` and `try_yaml`: read `docker logs`, the restart count and the process's
   `CapEff`. Watch for silent failures: a service that keeps running, or exits 0, without
   doing its work (dbupgrade, indigo's redis, the converter's profiles). Files of the host
   user are the usual trap: root without `DAC_OVERRIDE` can't read a private file nor delete in
   a folder of another user (`shared/pullin`, data collector folders).
3. Write the set, the image, the full digest, why each capability is there (`Why`) and what
   happens without it (`Missing`) into `PrivilegeSets`. `go test ./engine/...` must pass.
4. Check the keys chemOrc now writes end to end: `KIT=… tools/privileges/determine.sh run`
   (fresh volumes, the kit's seed and verify, structure rendering, JCAMP and RAW through
   spectra and msconvert, the converter, the host user's private files, SDS text through pdftext, the one-off backup and a
   restore, a stop/start cycle, dbupgrade on existing data; exit 0 when every PROBE is OK).
   `determine.sh baseline` runs the same without them, to tell a broken probe from a
   missing capability. `determine.sh down` tears the project `privtest` down (volumes too).
5. Record the run (date, digests, result) in the commit message.

The scripts work in `WORK` (default `${TMPDIR:-/tmp}/chemorc-privtest`), never in the
repository, and touch only the compose project `privtest`; `tools/privileges/table` prints the
table (`sets`) and the very keys chemOrc writes into `compose.orc.yml` (`orc`, through
`compose.PrivilegesCompose`), so the run checks chemOrc's keys, not a copy of them.

### The `!override`/`!reset` tag and disabling a service

Docker Compose **merges** (unions) sequence-typed fields like `depends_on` across
the instance's compose files, it does not replace them. Disabling a
service (`compose.ConfigureService`) writes a `!reset` `null` node for that service's key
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
`instances.<name>.config.<kind>`, not under a service (decided in wave 2A): every one of them is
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
`ConfigureService`, `ReconcilePins` after a full upgrade.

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
then the optional ones in `ServiceElnLinks` order. The dashboard's Services and Configurations
block is built from this alone (`buildServiceConfigRows` in `services-configs.js`): one row per
`optional` entry, in the API's order, with its toggle and its `file` (the **Edit** button opens
the config editor; the file's own/image state and kind come from `GET .../configs`), then the
`.env` row `GET .../configs` lists, and nothing else. The link is on the services list, not on
`/configs`, because the row, its toggle and its file are one thing; `/configs` stays a plain list
of the editable files.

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
   unhealthy eln or the instance doesn't answer in time.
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

### The service matrix (`payload/matrix.yml`, `engine/compose/matrix.go`)

The only list chemOrc acts on of which image may run as which service: per ELN release
chemOrc supports, per service of its compose.yml, the `image` (the default), its `digest`, the
`product` inside where one exists (spectra: chem-spectra-app, converter:
chemotion-converter-app, indigo_service: indigo-service; ketchersvc, db, dbupgrade, msconvert
and pdftext have none), `alternatives` (`{image, digest, product}`) and `known_bad`
(`{image, replacement, reason}`):

```yaml
schema: 1
releases:
  "4.0.2":
    services:
      spectra:
        image: complat/chemotion:spectra-4.0.1
        digest: sha256:c9641876e3b2…
        product: {name: chem-spectra-app, version: 1.6.0}
        alternatives: []
        known_bad: []
```

It is embedded (`main.go`) and published with every release like compose.yml
(`.github/workflows/release-cli.yml`): `core.MatrixURL` is the latest release's,
`MatrixReleaseURL(tag)` a given release's. `FetchMatrix` fetches either, falling back to the
embedded copy (no network, air-gapped, unreadable), with a decision line. The generator uses
the embedded rows; only for an ELN release newer than every embedded row (an instance made
from a later release's compose.yml) does it fetch the latest release's matrix, once per run.
chemOrc never reads the ELN repository at run time. A new allowed combination is a chemOrc
release. Tests (`engine/compose/matrix_test.go`) fail with "update the matrix" when the row of
payload/compose.yml's release disagrees with its images or lacks a digest, or a digest
disagrees with `core.PrivilegeSets`.

**Drafting a row** (`go run ./tools/matrix -tag v4.0.2 [-compose <path or URL>]`): it reads
the release's compose.yml (images), the ELN repo's `.service-dependencies` at the tag
(product versions; a developer step, never chemOrc's) and `docker image inspect` of the
pulled images (digests), and prints the row for review. It first compares each service's
environment variable names in the release's compose.yml with payload/compose.yml and with
what the generator sets, and stops (exit 3) on a difference until it is run again with
`-env-reviewed`.

> **AI agents and developers building or updating the matrix:** before adding a row (a new
> ELN release) or an image (a new service version), check the environment variables each
> service needs (required, renamed, removed, new) in its repositories at that version: the ELN
> repo at the tag, chem-spectra-app, chemotion-converter-app, chemotion-ketchersvc,
> indigo-service and the bakery. Compare them with what chemOrc writes: the compose.orc.yml
> generator (`engine/compose/services.go`), payload/compose.yml's environment, and the
> config and `.env` handling (`engine/config`). If they differ, STOP and show the developer the
> differences; never draft the row silently.

### The ELN patch feed (`engine/patchfeed`, `tools/patchfeed`)

The maintainers publish fixes to the ELN's own code between releases on the `patches` branch
of chemOrc's repository; chemOrc tells each installation which of them apply to its
instances and applies them through `chemotion patch` (user guide, "Patches from the feed").
Changes that need a new image (dependencies, the services, chemOrc itself) are not patches:
they are a release and a matrix entry. Every URL and file name is a named constant in
`core/constants.go` (`PatchFeed*`). The trust model is in `docs/security.md`.

**Layout of the branch.**

```
patches/
  index.yml                 written by tools/patchfeed, never by hand
  CP-2026-0001/
    v1.patch                git format-patch output, one commit
    v2.patch
```

A patch is known by its id `CP-YYYY-NNNN` (the year it was first published, then a number
counting up within that year from 0001; never changed, never reused) and has versions `v1`,
`v2`, …; a new version is a new file, and a merged file is never edited or deleted. Each commit
on the branch adds exactly one version and the updated `index.yml`, with the patch's own
commit message.

**The commit message (schema 1).** The subject is `<id> v<n>: <imperative, at most 72
characters>`; `chemotion patch list` shows it once the patch is applied, and that is how chemOrc
recognises which patch and version an instance has. The body says what was wrong, who is
affected and what the fix changes (for an unreleased security fix: a link to the advisory, no
exploit details). The last paragraph is the trailer block:

```
Patch-Schema: 1
Patch-Id: CP-2026-0007
Patch-Version: 2
Applies-To: >=4.0.0, <4.0.5
Fixed-In: 4.0.5
Severity: high
Advisory: GHSA-abcd-efgh-ijkl
Upstream: ComPlat/chemotion_ELN@3f1c9a0e5b2d4c6f8a1b3c5d7e9f0a2b4c6d8e0f
Requires: CP-2026-0003 v1
Supersedes: CP-2026-0002
Migrations: no
Requires-Restart: yes
Scope: global
```

It starts with `Patch-Schema:` and ends with `Scope:`; what comes after `Scope:`
(`Signed-off-by:` …) is ignored. Inside it: one key per line, in this order, each at most once,
no blank lines, no continuations, no other keys. Required: `Patch-Schema`, `Patch-Id`,
`Patch-Version`, `Applies-To`, `Severity`, `Migrations`, `Requires-Restart`, `Scope`. Because
the block is a plain trailer paragraph, git reads it too
(`git log --format='%(trailers:key=Patch-Id)'`).

| Key | Value |
| --- | --- |
| `Applies-To` | comparisons joined by commas, all of which must hold (`>=4.0.2, <4.0.4`); `none` withdraws the patch (not allowed in v1). A pre-release matches only when a comparison names a pre-release of the same release. |
| `Fixed-In` | the first release that contains the fix; never offered there or later. Must lie outside `Applies-To`. |
| `Severity` | `critical`, `high`, `medium`, `low` (security levels, CVSS 9–10, 7–8.9, 4–6.9, 0.1–3.9) or `bugfix`. |
| `Advisory` | the GitHub advisory `GHSA-xxxx-xxxx-xxxx`, once it is public. |
| `Upstream` | `<owner>/<repo>@<40-hex sha>` the fix comes from. |
| `Requires` | `CP-… v<min>, …`: the patches the diff is made on top of (direct ones only), each with its minimum version. |
| `Supersedes` | `CP-…, …`: patches this one replaces as a whole. |
| `Migrations` | `yes`/`no`: whether the diff adds database migrations (a revert does not undo them). |
| `Requires-Restart` | `yes` (the only value of schema 1). |
| `Scope` | `global` (offered to everyone it applies to) or `private` (applied only by a site that names it; not confidential — the branch is public). |

**The index.** `patches/index.yml` has one entry per patch, its latest version, with the file
name, its sha256, the trailers and `older_versions`; `patch_schema` per entry lets an older
chemOrc skip a patch of a schema it does not know, and the top-level `schema` versions the
layout. `engine/patchfeed` reads and writes it (`ParseIndex`, `Index.Marshal`), checks file names
and checksums when reading (chemOrc builds a URL and a path from the first and trusts a file
only by the second), and holds the logic both sides share: the trailer parser
(`ParseMessage`), the ranges (`ParseRange`), the dependency closure in apply order
(`Index.Closure`: requirements before the patches that need them, otherwise by id; a
requirement is followed to the patch that supersedes it), the assessment for one instance
(`Index.Assess`: offered, applied, or why not — not applicable, fixed in, private, superseded,
withdrawn, unknown schema — and the chain severity, the highest among a patch and the offered
patches that require it), and the feed check (`ReadFeed`, `Feed.CheckGraph`).

A schema change never changes the meaning of an existing trailer; it only adds trailers or
values.

**The tool.**

```
go run ./tools/patchfeed -dir <checkout of patches>                 # check, then write index.yml
go run ./tools/patchfeed -dir <checkout> -check [-eln <ELN checkout>] # check only
```

`-check` changes nothing and exits 1 on any error; a warning (rule 12) does not fail it. The
rules (numbers as the tool prints them):

1. the block starts with `Patch-Schema:` and ends with `Scope:`, has no blank or unknown line,
   no missing, repeated, misplaced or malformed key, and a known schema;
2. the subject agrees with the trailers; the branch commit that adds the file has the patch's
   message;
3. the file is `v<Patch-Version>.patch` in the folder of its `Patch-Id`;
4. the id has the right form and is not reused (its folder, the year of v1); versions count up
   from 1 without skipping or repeating;
5. a merged `.patch` file is never changed or deleted (in the history and the working tree);
   a commit adds one version;
6. the file is exactly one `format-patch` commit and touches no `Gemfile*`, `package.json` or
   `yarn.lock`;
7. `Applies-To` reads and matches a released ELN version (`none` only after v1); `Fixed-In`
   lies outside it;
8. each requirement exists at the required version, the requirements form no loop, and they
   cover every released version in the dependant's `Applies-To` (or that release contains them);
9. a global patch requires no private one;
10. each superseded patch exists, none supersedes itself, the supersedes form no loop;
11. no patch both requires and supersedes the same patch;
12. a security fix without `Advisory` (warning: add it once the advisory is public);
13. `index.yml` equals what the tool writes (the `generated` time aside);
14. with `-eln`: `git apply --check` of each patch, after its requirements, on every release
    tag in its `Applies-To`. The ELN checkout is only read: each try uses a temporary index
    (`GIT_INDEX_FILE`) and a temporary object folder that borrows the checkout's objects.

The released versions come from the service matrix (`-matrix`, default `payload/matrix.yml`
when run from chemOrc's checkout), `-releases 4.0.3,…` and the tags of the `-eln` checkout.
Writing without `-check` refuses a feed that fails the check, and keeps the `generated` time
when nothing changed, so running it twice changes nothing. Tests
(`tools/patchfeed/main_test.go`) build small feed and ELN repositories with git in
`t.TempDir()`, with the developer's git configuration kept out.

**Who can publish.** The `patches` branch is protected by two rulesets of the repository: only its
administrators can push to it, directly; nobody can delete it or rewrite its history (no force
push). The two rulesets are "patches: administrators push" (restrict updates; repository
administrators bypass it) and "patches: no deletion, no force push" (no bypass). There are no
pull requests to it: the administrator who publishes runs the checks below
on their own machine. It started as one commit with an empty `index.yml` (`patches: []`), so
that chemOrc finds a valid feed from the first day.

**Publishing a patch (administrator steps).**

1. On a branch of chemotion_ELN that starts at the oldest release tag in `Applies-To`, with its
   requirements applied, make one commit with the subject and trailers above.
2. `git format-patch -1` it into `patches/<id>/v<n>.patch` in a checkout of `patches`.
3. `go run ./tools/patchfeed -dir <checkout>` writes `index.yml`; then
   `go run ./tools/patchfeed -dir <checkout> -check -eln <ELN checkout>` checks everything.
4. Commit the file and the index with the patch's own commit message, and push the commit to
   `patches` (only an administrator can). chemOrc installations see it at their next daily
   check.
5. For a security patch: publish the advisory at the same time, or before.
6. Once the ELN release that contains the fix is out, add a new version with `Fixed-In`.

A revised diff, a wider `Applies-To`, a corrected trailer or an added `Fixed-In` is a new
version; every trailer of the new version applies. To withdraw a patch, publish a version with
`Applies-To: none`. To replace patches by another (the same fix done differently, or several
merged into one), publish the new one with `Supersedes:`.

**chemOrc's side (`engine/patch/feed*.go`, `engine/patch/local-patches.go`).**

- `feed.go` loads the index: `core.NetGetBytes` for `index.yml`, `core.DownloadFile`
  for a patch file, then the sha256 check. A failed download falls back to the cached copy
  (`PatchFeedCacheFilename`, warned once per run); after GitHub failed once in a run the index
  is not asked for again. Air-gapped, only the cache or `--from` is read. Tests stub `feedGet`
  or point `netFeedGet` at an `httptest` server; it refuses any other address under `go test`.
  What the daily check found per instance goes into `PatchFeedStateFilename` (JSON, its own
  file lock), which `instance check status`, the critical line and the dashboard read.
- `feed-check.go` is the daily check (`DailyFeedCheck`, called from `AutoCheckUpdate`; it
  reads only running ELN 4 instances, so it never starts a one-off container in the
  background) and `AvailablePatches` for `patch available`.
- `feed-apply.go` plans `add --feed` (`PlanFeedPatch`: the closure, the reverts of older
  versions and superseded patches, what the admin must agree to as `ConfirmationNeeded`) and
  applies the plan (`ApplyFeedPlan`: fetch and check every file, one snapshot through the
  `FeedSnapshot` seam, then reverts and adds in order). Under `--dry-run` it describes the
  plan and downloads nothing. The revert guard (`revertGuard` in `patch.go`) uses
  the cached index; without one it allows the revert and logs the decision.
- `local-patches.go` keeps `local_patches` in `chem_orc.yml`: after every patch change the entries
  of `chemotion patch list` whose subject is not a feed subject. An upgrade or a reset clears
  it (`AfterFreshAppVolume`); a restore carries it over.
- The API mirrors the CLI: `GET /instances/:name/patches/available`,
  `POST /instances/:name/patches/feed` (a 409 with `confirm` and the plan for what the admin
  has not agreed to yet), `criticalPatches` in the system info and `patchFeed` in the
  instance status.

### Image cleanup: the record and the image history list (`engine/system-cleanup-images.go`)

`system maintain cleanup` (and the dashboard's `GET /api/system/cleanup/images`) sorts the
host's images by ID into **tracked** (this installation's, no longer referenced; selected) and
**untracked** Chemotion images (not selected, a warning before the final yes). Nothing else is
listed.

- **The record** (`core/image-record.go`, `core.ImageRecordFilename` =
  `.chemorc-images.json`, 0600, JSON, under a file lock like the cron-failure file, written
  only when `chem_orc.yml` exists and never in a dry run): not a log of pulls, but every image
  this installation *referenced*. `engine.CurrentImageRefs` reads every instance's three compose
  files, the proxy's and Dozzle's compose files and `core.HelperImages`;
  `engine.RecordImageReferences` adds them, and the CLI calls it in the root pre-run and when
  `Execute` returns, the dashboard when the operation gate is taken and released. So whatever a
  command stops referencing is already in the record; it stays there ("ours, now stale").
  Format: `{"schema": 1, "one_off": "declined"|"done"|"nothing to offer", "one_off_time": …,
  "images": [{"ref", "ids", "first", "last", "by"}]}`; `ref` normalised like `docker image ls`
  (`core.NormaliseImageRef`), `first`/`last` are days, `by` is `instance:<name>`, `proxy`,
  `dozzle` or `helper`, `ids` the image IDs a listing saw for the ref (an old ID of a moved tag
  stays ours). Not in snapshots; uninstall removes it (the CLI reads it first to offer the
  images).
- **The image history list** (`payload/image-history.yml`, `schema: 1`, `images: [{image,
  from}]`): every image an ELN compose file ever named — chemCLI 0.2's `docker-compose.yml`
  (`from: chemcli`) and chemOrc's `payload/compose.yml`, `matrix.yml` and `payload/chemcli/*.yml`
  (`chemorc`). Dozzle's and the proxies' compose files and the helper images (busybox, restic, …)
  are not in it: cleanup offers those only when this installation's record tracks them. Embedded (`main.go`) and published with each release like `matrix.yml`;
  `engine.ImageHistory` reads the latest release's (`core.ImageHistoryURL`) once per process,
  joined with the embedded one, which alone is used air-gapped, in a dry run or when the fetch
  fails (a decision line says which; tests stub `imageHistoryDownload`). Regenerate it at
  release time with `go run ./tools/imagehistory -chemcli <clone of chemCLI 0.2>`: it reads
  `git log`/`git show` of every `payload/docker-compose.yml` of chemCLI and of this
  repository's ELN compose and matrix files, and never writes in either repository.
- **Untracked** means the image carries `core.ImageServiceLabel`
  (`chemotion.internal.service.id`, on every bakery image; indigo has none, the history list
  covers it) or a tag the history list names under one of `core.ChemotionImageRepos`
  (`complat/`, `ptrxyz/`, `epmlsop/indigo-service`). Every other image is general-purpose
  (postgres:13 and pgautoupgrade of old chemCLI files, nginx, busybox, traefik, …): a
  candidate only when the record tracks it (then marked `general`), otherwise never listed, not
  even as kept.
- **Kept** (`keptImageRefs`, checked again by `RemoveImages` just before removing): any image
  a container on the host uses (`docker ps -a -q --no-trunc` + `container inspect`), what
  `CurrentImageRefs` names, `compose.MatrixImages` of each instance's ELN version, every
  current `Image*` constant and, air-gapped, each `previous_image` and the previous matrix
  release's images. A group (ID) goes only if none of its tags is kept.
- **Removal** takes an explicit list of IDs (CLI selection, `POST
  /api/system/cleanup/images/remove {"ids": […]}`; an empty list is refused), lists again and
  skips an ID that is no longer a candidate, then runs `docker image rm <id>`, or `docker image
  rm <tag>…` for an image with several tags (Docker refuses such an ID without `--force`).
  Never `prune`, never `--force`. Decision lines: each image offered or kept and why, each
  removal with its bytes, the total freed.
- **Dry run**: the four listing queries are in `core.DryRunQueries`, so `ExecCommandDir`
  runs them in a dry run (only commands that `CommandOp` calls read-only and that start with
  one of those argument lists); removal is skipped.
- **Interfaces** (`cli/system-maintain-cleanup-images.go`): quiet mode never lists or removes;
  the one-off (`offerImageOneOff`, root pre-run, not for `cleanup`/`uninstall`, not quiet,
  cron or dry run) asks once and keeps the answer in the record; `noteStaleImages` after
  `instance upgrade` and `services version`/`rollback`. Tests stub `listCandidates`,
  `removeImages` and `staleImagesNote` (`testSetup` makes them list nothing); engine's tests
  answer the queries with a fake Docker (`engine/system-cleanup-images_test.go`).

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

**The generator.** `WriteOverrideCompose` calls `applyNetworks` after the proxy network is set.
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
`compose.NetworksFromOrc` (a declared link network means per-link) into `DetailNetworks`, and
`setInitialServiceModels` sets it, so rollbacks, restores into a new instance and duplicates
keep it. The chemCLI takeover starts shared (0.2 had one network).

**When the call graph changes** (a new ELN release, a new service, a service that calls a new
one): measure it again (read the ELN code that calls the service, then watch the
traffic on a live instance), change `ServiceLinks` (a new callee: a new entry; a new caller:
add it to `Callers`; a service that needs the internet: its link not `Internal`), run the
tests (`TestServiceLinksCoverThePayload` fails for a service of payload/compose.yml in no link;
`TestServiceLinksMatchTheCallGraph` holds the graph as measured — update it with the table;
regenerate the golden files with `go test ./engine/compose -update-golden` and review them),
update the table above and the user guide's, and drive every path on a live per-link
instance: a missing link fails silently (the ELN rescues the errors).

### What a service means to the ELN (`core.ServiceElnLinks`)

Turning a service off changes the container side; the ELN's own files may also point at it.
`core.ServiceElnLinks` (`core/constants.go`) has one row per optional service: the ELN
file and key that point at it, the value to write when it is off (`WritesOff`, `OffValue`), and
`Stops`, one line on what stops working without it. `compose.ToggleService` (which
`ConfigureService` wraps) reads the row and nothing else: a service with an off value gets it
written through the config editor when it goes off (the file is the pulled-in copy, starting
from the image's file) and the key deleted, which gives the image's value back, when it comes
on; the file goes first, so a file that can't be written leaves the service as it was. A
changed file means the ELN needs a restart (it reads the file at boot): the CLI offers it, the
API answers `elnFileChanged`. Turning a service off also logs a line with what stops working
(`decision=service off`) and returns it as `warnings`; `services list` and the API show the same
text as `stops`. Only pdftext has an off value: with `:url:` set in `config/sds_text_service.yml`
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
  `ImageStructuredKeySections` the image's keys per section.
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

---

## 4. Instance lifecycle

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
- **Duplicate/Restore by replacement** (`engine/instance-duplicate.go`,
  `engine/instance-replace.go`, §5.2) — both end in *`InstanceCreate` a new instance →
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
  written new; `compose.override.yml` is copied (§3). A set without the archive gets an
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
  `instance` pre-run's check that one exists — and `belowMinimumAllowed` which of those
  still run: upgrade, off, `backup snapshot|archive|list|prune`, `check logs|log-dump`,
  and removing the instance; menus hide the rest), the API from one
  middleware after authentication and before the operation gate (`api/eln-guard.go`,
  `412` with `"status": "upgrade-required"`; its own allowlist), and `GET
  /api/instances/:name` reports `elnVersion`/`upgradeRequired` for the dashboard's
  notice. A version that can't be read from the image tag is allowed (logged at debug);
  a pre-release of 4.0.0 counts as 4.0.0. New `instance` commands and new instance routes
  are refused on such an instance unless added to an allowlist.
- **Upgrade** (`engine/instance-upgrade.go`, `InstanceUpgrade`) — refuses unless the
  instance is stopped; downloads/pulls the new compose file and image; preserves the
  currently-exposed port into the new compose file; renames the old compose file to
  `old.<YYYYMMDD-HHMMSS>.compose.yml` (kept, not deleted — an upgrade failure at any later
  step restores it by renaming back); removes the `_chemotion_app` volume (the app's
  code/asset volume — data volumes are untouched); `compose up --no-start`. Any
  failure along the way triggers the rename-back-to-original-compose-file recovery
  path. `engine.UpgradeRequired()` (checked at CLI startup and surfaced as a warning)
  compares each instance's image tag against `cli_state.latest_eln`, populated by the
  24h self-update check (`engine/system-update.go`'s `AutoCheckUpdate`). It runs before
  every command but only touches the network once every 24 h, and a failed check only
  warns (its compose download goes through `latestElnVersion`, which returns errors,
  not through `ParseCompose`, which aborts).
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

---

## 5. Backup, restore, and archival — three distinct mechanisms

chemOrc has two ways to preserve instance state, snapshot sets and restic archives,
and one way to get it back: **restore by replacement** (§5.2). They use different
retention policies.

**Layout** (`core/backup-layout.go`). An instance's backups live in its own
folder: snapshot sets in `instances/<internal>/backup/` (mounted as `/backup` on `eln`
by `compose.orc.yml`, `./backup:/backup`, so the image's `chemotion backup` writes
there directly) and the restic repository in `instances/<internal>/archive/`, with its
password beside it (`restic-password.txt`). `BackupExcludedFolders` (`backup`,
`archive`) are left out of every folder archive and of duplicates. `instance maintain
remove` keeps the backups, moved aside to `instances/<internal>.removed-<YYYYMMDD-HHMMSS>/`
(`IsRemovedFolder` tells those from instances).

### 5.1 Snapshot (`engine/backup/backup.go`, `TakeSnapshot`/`InstanceSnapshot`)

The everyday backup: runs the instance's own bundled `chemotion backup` container
command (in a one-off `eln` container) to produce `pg_dump` (`.sql.gz`) and
`tar` (`.data.tar.gz`) archives inside the container's mounted `/backup` directory,
and renames them in the instance's backup folder into one **snapshot set**:
`<internal>-<elnVersion>-<YYYYMMDD-HHMMSS>` plus `.sql.gz`, `.data.tar.gz`,
`.folder.tar.gz` (the instance folder: compose files, `shared/`, `services/`, without
`BackupExcludedFolders` and `shared/log`, written by a busybox container),
`.settings.yml` (the instance's section of `chem_orc.yml`, without the archive
password), `.restic-password.txt` (when the instance has an archive), `.logs.tar.gz` (every set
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

### 5.2 Restore by replacement (`engine/instance-replace.go`)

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
5. `InstanceRestore` into the new instance with the old address, the set's settings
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

### 5.3 Restic archive (`engine/backup/restic.go`)

A separate, opt-in **incremental** archival mechanism (distinct from the day-to-day
snapshot mechanism above) using containerized `restic` against a repository stored
at `instances/<internal>/archive/`. Each instance gets its own randomly-generated restic
repository password, created by the first archive and saved to `chem_orc.yml` under
`instances.<name>.resticPassword` (`getResticPassword`) *before* `restic init` runs,
and as `archive/restic-password.txt` (0600) beside the repository and
`<set>.restic-password.txt` in every later snapshot set (`SaveArchivePassword`), so the
password travels with any copy of the archive. A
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
then restored by replacement (§5.2). `ResticPrune` keeps the last 10 snapshots (`restic forget --keep-last 10 --prune`).

#### 5.3.1 Archives in a bucket or on a server (`engine/backup/archive-location.go`)

An instance's archives can live in any restic location of `core.ArchiveBackends`
(S3, SFTP, REST server, Azure, Google, B2, Swift) instead of `instances/<internal>/archive/`.
The design in short:

- **One private file travels with the archive folder.** `archive-location.json`
  (`ArchiveLocationFilename`, 0600) holds the location, the variables restic reads and the
  key file's content. It sits beside the password, so it goes wherever the instance's
  backups go; it is in no archive, duplicate, snapshot set or support bundle, and the file
  explorer does not list it.
- **Credentials only through files.** The CLI reads `--credentials-file`,
  `--storage-key-file` and `--archive-password-file` itself; no flag takes a secret as a
  value, and the prompts for logins stay out of the debug log (`storageLoginPrompt`).
  Restic gets them as an `--env-file` and a mounted key file, both 0600 and removed
  afterwards, never in the docker argv.
- **Try before store.** `CheckArchiveLocation` runs a read-only `restic snapshots` (with
  `--no-lock`); `SetArchiveLocation` repeats it, makes the repository when there is none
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
- Snapshot sets stay in the instance's folder; archives made in the folder before the move
  stay there and are not listed.
- A recovery (`RecoverySourcesAt`) lists the instances at a location from the archives'
  host names; `KeepArchiveLocation` makes the rebuilt instance keep using them.

### 5.4 Scheduling (`engine/backup/schedule.go`)

Optional scheduling for snapshot/prune/archive through `core.Sched`, the
`Scheduler` of the host (`core/scheduler.go`), selected by `runtime.GOOS`; the
backup jobs, the telemetry job and the installation's daily check all use it, and a test
swaps it (`SetSchedulerForTest`).

- Linux/macOS: `crontabScheduler` reads and rewrites the current user's crontab
  (`crontab -l` / `crontab -`) with clearly delimited, chemOrc-managed blocks
  (`# BEGIN CHEMORC <JOB> FOR <instance>` / `# END ...`) so hand-written crontab entries
  around them are left untouched. Cron expressions are validated with an explicit character
  allowlist (digits, `*`, `,`, `-`, `/`) rather than trusting user input into a
  shell-invoked `crontab -`.
- Windows: `schtasksScheduler` (`core/schtasks.go`) keeps one Task Scheduler task
  per job, `\chemOrc\<installation id>\<JOB>.<owner>`, made with the built-in `schtasks.exe`
  through `core.ExecCommand`. A task is made from an XML definition
  (`schtasks /Create /XML <temp file> /TN … /F`; the file is UTF-16 LE with a byte order mark,
  removed after the call), never with `/TR`, which is limited to 261 characters, less than a
  real path and a prune chain need. `/Delete /F` removes, `/Query /FO CSV /NH` lists the
  folder, `/Query /TN … /XML` reads a time back. The cron expression is translated
  (`parseTaskSchedule`: a single minute, a single hour or `*`/`*/N`, a single weekday or day of
  the month; anything else is refused up front) into a `TimeTrigger` with a `Repetition`
  (hourly) or a `CalendarTrigger` (`ScheduleByDay`, `ScheduleByWeek`, `ScheduleByMonth`), and
  `CronFromTaskXML` reads it back exactly (round-trip tested). The action (`TaskXML`) is
  `cmd.exe` with the arguments `/S /C "set CHEMORC_INVOKED_BY=cron && <exe> <args> [&& <exe>
  <args>]"`, every value double-quoted (`SchtasksArguments`; a value with a `"`, a `%` or a
  line break is refused), and `WorkingDirectory` set to the work folder. Tasks run as the user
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
`--all-instances`, the API's `/system/backups/schedule`) is one set of blocks named
`all-instances-<installation ID>` (`AllInstancesCronName`, so work folders sharing a
crontab don't collide), running `ScheduledAllInstancesArgs` (`… --all-instances -q`).
`SnapshotVerify` adds `--verify` to the snapshot job (`withVerify`); it is recorded beside the
cron expressions in `backup_schedule` (`snapshot_verify`), since the crontab holds only command lines.
The CLI's `forEachInstance` runs a job for every instance but retired ones and those
never turned on, goes on after a failure and ends with one summary; the history
records the instance as "all instances". A restore moves an instance's own blocks
(`ScheduleOfInternal`, `SetScheduleOfInternal`).

### 5.5 Snapshot encryption (`engine/backup/encryption.go`)

Per instance and off by default, a snapshot set can be encrypted with
[age](https://age-encryption.org) (`filippo.io/age`, v1.4.0). Restic archives need nothing:
restic always encrypts them with the archive password. The user-facing side is in
`docs/user-guide.md` ("Encrypting the snapshots") and `docs/security.md`.

**Constants** (`core/constants.go`, the "Backup encryption" block). `BackupEncryptionFormat`
(`age`) and `BackupEncryptionAlg` (`mlkem768x25519`: age's hybrid post-quantum `age1pq1…`
recipients; age's classical X25519 keys are never made) name the format and the algorithm. `BackupAgeMinVersion` is the standalone `age` that can
decrypt the hybrid keys (the docs quote it). `BackupEncryptedSuffix` (`.age`),
`BackupManifestSuffix` (`.manifest.yml`), `BackupKeysFolder` (`backup-keys`, a reserved name
and left out of the recovery scan's candidates), `BackupKeysFolderMode` (0700),
`BackupKeyFileMode` (0400), `BackupKeyFileSuffix` (`.age-key`), `BackupKeyIDLength` (12) and
`BackupKeyLossWarning` (the one text of the warning, verbatim everywhere: on, `backup list`,
the dashboard, the first archive password, the docs).

**Record and key.** `instances.<name>.backup_encryption` in chem_orc.yml (schema.json) holds
`enabled`, `algorithm`, `recipient` (the public key) and `key_id`: the first
`BackupKeyIDLength` hex digits of SHA-256 of the recipient (`KeyIDFor`). The secret key is an
age identity file, written as `age-keygen` writes it, at
`<work folder>/backup-keys/<internal>.<key id>.age-key`, never inside `backup/`; the folder
also gets `README.txt` (`KeysReadme`). Key files are **0400 on purpose**: removing one by
hand needs `rm -f`. chemOrc writes a new key 0600 and then chmods it (`storeKey`); anything of
chemOrc's that removes or rewrites one chmods it writable first (`removeKeyFile`, used only to
drop a new key whose record could not be written). Re-keying (`on --new-key`) leaves old key
files where they are, and uninstall keeps the folder (a decision line says so).

**Switching** (`EncryptionOn(givenName, newKey)`, `EncryptionOff`, `GetEncryptionStatus`,
`ExportKey`). `on` reuses the instance's key when its file is here, else (or with `newKey`)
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
**keyring**: the stored key files, the key files given for this run (`AddKeyFile`, the CLI's
`--key-file`, the API's `keyFile`; never stored) and extra folders (`AddKeyFolder`, the
`backup-keys/` of a scanned work folder). `RequireKeys(files...)` runs before a restore,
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
restorable with the key they were made with. Update `docs/security.md`, the user guide and the
tests in `encryption_test.go` with it.

---

## 6. The GUI server: idle-shutdown, session state, and the single-operation gate

The GUI's HTTP layer (`api/api.go`, built on Marten) is **not a standing service**.
It starts only when `chemOrc gui` or `chemOrc gui headless` runs, binds to
`127.0.0.1` by default, and shuts itself down automatically:

- **Idle-shutdown** (`api/api-lifecycle.go`'s `startIdleMonitor`) — a 10-second ticker checks
  time since `lastActivity` (bumped by a request-tracking middleware on every
  `/api/*` request except the `/api/instances` reconnect-ping poll, and by
  `trackActiveOp`/`recordActivity` around long-running operations) plus whether any
  operation is currently tracked as active (`activeOps` — a request that started
  before the idle window closed keeps the server alive even if it's still running).
  After 5 minutes idle with nothing active, `Shutdown()` is called (`idleShutdownDue`); `gui headless` starts the
  server with `api.StartHeadless`, which runs no idle monitor at all. Disabled
  entirely when the global log level is debug or lower (`--debug` sets trace), so a developer actively
  working against the server doesn't get kicked.
- **`Shutdown()`** (`api/api-lifecycle.go`; a call before the server listens, e.g. a
  signal during startup, is remembered and `Start` then returns at once) calls
  `srv.Shutdown(ctx)` with a 5s drain timeout rather than
  `os.Exit` — this makes `ListenAndServe` return `http.ErrServerClosed` (mapped to
  `nil`), so `api.Start`'s caller (`cli/gui.go`'s `RunE`) returns normally and every
  deferred cleanup (the GUI lock file, `gui_state` removal — see below) still runs.
  It's the single shutdown path used by the idle monitor, `/api/shutdown`, and the
  CLI's own `SIGINT`/`SIGTERM` handler.
- **GUI process lock** (`core.AcquireGUILock`, `core/file-lock.go`) — a
  non-blocking OS file lock on `.chem_orc.lock`, preventing two GUI server
  instances from being started against the same working directory concurrently.
  **CLI commands that may change `chem_orc.yml` take the same lock** for their whole
  run (`core.AcquireConfigLock`, from `cli/config-lock.go`'s `lockConfigFor` in the root
  pre-run, before the `menuDepth` guard so menu-dispatched commands are checked too;
  released when the top-level `Execute` returns). Reason: the dashboard loads
  `chem_orc.yml` once and writes its whole in-memory copy back on every change, so a
  concurrent CLI change would be silently undone. Commands are writers unless listed in
  `readOnlyCommands` (kept honest by `TestReadOnlyCommandsExist`); `gui`/`gui headless`
  take the lock themselves (through `AcquireConfigLock`, so `HoldsConfigLock` is true in
  the dashboard process); dry runs don't lock. `WriteConfig` itself refuses
  (`ErrConfigLocked`) while another process holds the lock, so no path can undo the
  dashboard's copy; bookkeeping that runs in every command (`AutoCheckUpdate`,
  `WriteConfigIfUnlocked`) just skips its write then.
- **A configuration that changed meanwhile** — a menu may stay open for hours, and a
  scheduled backup may wait for a restore to finish. Once the locks are held,
  `RefreshConfig` compares the file with what this process last read or wrote
  (`SafeViper.ChangedOnDisk`) and reads it again when it is another one; a command picked
  from a menu whose instance is gone ends there. `WriteConfig` without the lock refuses
  to write an old copy over a newer file. The file itself is replaced whole
  (`WriteFileAtomic`), as are the state file and the compose files chemOrc writes.
- **Operation lock** (`core.AcquireOpsLock`, `core/ops-lock.go`, file
  `.chem_orc.ops.lock`) — held while chemOrc changes Docker state or instance files: by
  every config-changing CLI command for its whole run (taken in `lockConfigFor` after
  the config lock, waiting up to `core.OpsLockWait`), and by the dashboard per
  operation (`beginOperation`, no wait: the frontend shows "busy"). The backup commands
  cron runs (`backupCommands`: `instance backup snapshot`, `instance backup archive`, `instance backup list`)
  are allowed to run without the config lock while the dashboard holds it, and rely on
  the operation lock alone; that's why it's separate from `.chem_orc.lock`. It's one lock
  per folder, not per instance: simpler, and a backup at worst waits for an action on
  another instance. The workspace API refuses to save `chem_orc.yml` (403 — not 409, which the frontend reserves for "another operation is running") for
  the same reason.
- **Secrets in files and logs** — `chem_orc.yml` can hold the GUI session token
  (`gui_state`) and restic passwords, so every writer leaves it, its
  `chem_orc.debug.yml` copy and `gui connect`'s `mirror.*` files at mode `0600`
  (`core.PrivateFileMode`/`core.RestrictToOwner`; `os.WriteFile` and Viper only apply a
  mode when they *create* a file, hence the explicit chmod). Messages that must show the
  user a token (dashboard URL, headless connect command) go through
  `core.InfoWithSecret`: full text on the console, `<redacted>` in `chem_orc.log` — which
  the dashboard's system maintain files view serves and `gui connect` mirrors.
- **`core/gui-state.go`** — `gui headless` writes its port and current session
  token into a `gui_state` section of the shared `~/.chemorc_state` file (mode
  `0600` on the whole file, since it can hold a token — see `core/chemorc-state.go`;
  it is a section, so that another service can have its own in the same file). This exists specifically so `gui connect`
  (the SSH-tunnel client, `cli/gui-connect.go`) can resolve an active session with a fixed
  `cat "$HOME/.chemorc_state"` over SSH — the previous approach used
  `pgrep`/`pwdx` process discovery, which was fragile, Linux-only, and could match
  any unrelated process whose command line happened to contain "headless". The
  same `gui_state` block is also mirrored into `chem_orc.yml` for older/alternate
  discovery, and both are cleaned up via `core.ClearGUIState()`/
  `core.RemoveGUIStateFile()` on normal shutdown *and* at the start of the next
  `gui headless` run (in case the previous run was `SIGKILL`ed and never got to
  clean up). `ClearGUIState` takes the same write-lock `WriteConfig` uses, since a raw
  read/modify/write of the config file would race concurrent config writes from
  other requests.

### The single-operation gate (`api/operations.go`)

The GUI is deliberately single-operation: **every mutating `/api` request** must
acquire a process-wide gate (a buffered `chan struct{}` of size 1) before its
handler runs; a second mutating request arriving while one is in flight gets an
immediate `409 Conflict` with `{"status":"busy","operation":"<method> <path>"}`
rather than queueing. The frontend responds by showing a blocking overlay instead of
allowing concurrent docker operations to race each other. `GET`s, `OPTIONS`, and the
auth-exchange/shutdown endpoints are exempt so status reads and login stay live
while a long operation (start/stop/upgrade/restore, ...) streams its output to
another tab. `GET /api/operations/current` lets a client (e.g. after a page reload)
discover an in-flight operation instead of assuming none is running.

The same answer says what the operation is doing, for the page that waits: `title` (from
`operationTitles`, by route; `TestEveryOperationHasATitle` wants one for every changing route),
`step`, `done` of `total`, `seconds` since it started, and `lines`, the end of what its Docker
commands printed (without secrets). Core feeds it through `core/progress.go`: a
`TimeStep` is a step, a loop over equal things calls `ProgressCount` (which is a message in the
CLI as well), and `CallVirtualizerDir` passes on the output. The dashboard asks once a second
(`operation-progress.svelte.js`) and shows it in `OperationProgress.svelte`.

**Downloads of images** (`core/pull-watch.go`) have no time limit, but every `docker pull`
and `compose pull` that goes through `CallVirtualizerDir` is watched:

- After `PullStallAfter` without progress one warning says so (console and log) and the download
  goes on. Progress is a line it has not printed before; spinners and running times don't count,
  unpacking always does. `docker pull` says how far a layer is only on a terminal, so it gets one of
  its own, and what it draws becomes plain lines.
- Ctrl-C, `SIGTERM`, or `POST /operations/current/cancel-pull` (outside the gate, since it ends what
  holds it) interrupts the Docker command, and kills it after `PullCancelGrace`. The result is
  `ErrPullCancelled`. Whoever pulls must stop there: the CLI then ends with "Cancelled.", the API's
  error has `"cancelled": true`.
- Pull before you change anything, so that a cancel leaves everything as it was. `compose up` would
  download missing images itself, half-way through its work: call `PullMissing` before it.

`GET /operations/current` has `pulling` (the button **Cancel pull** shows) and `notice` (the
standstill).

This gate is a *separate concern* from `SafeViper` (§2) — it exists to keep two
docker-affecting operations from overlapping each other, not to protect `Conf`
itself. Wrapping every `/api` request (including GETs) in the gate for its entire
duration would cause the "connection lost" problem described in §2, so the gate
covers mutations only and `SafeViper` protects `Conf` directly.

The same middleware records each operation in the history of chemOrc's files (see
"History of chemOrc's files" in §7): `history.HistoryBeforeAction` once the gate is
held, `history.HistoryRecord` just before it is released.

### Auth: four-word tokens, session cookies, and the `/api/shutdown` fallback

`api/token.go` generates the pairing token: **four dash-linked words** drawn from the
embedded EFF Short Wordlist (`api/wordlist.txt`, CC-BY 3.0 — stripped of its
original dice-roll indices and of "yo-yo", whose dash broke the four-word shape; 1295
words, guarded by `TestWordlistHasNoSeparatorsOrDuplicates`) via `crypto/rand`
rejection sampling (no modulo bias), e.g. `acid-zoom-crane-jolt` (~41 bits of entropy). `GenerateToken` **fails
outright** if the system RNG is unavailable rather than falling back to anything
weaker/guessable. The token can instead be pre-set by an operator via
`--server-token`/`SetToken` (minimum 16 characters) — required if the server is
bound to a non-loopback host at all (`api.Start` refuses to bind non-loopback unless the
token was given explicitly — tracked in `tokenExplicit`, since a generated four-word
token is itself always 16+ characters and a length check alone never fired). Tokens expire after `TokenTTL` (24h) — `tokenExpired()`
rejects them regardless of validity once that TTL has passed, so a long-forgotten
headless server session token isn't valid forever.

Every `/api/*` request (except `/api/auth/exchange` itself and the CORS preflight)
must present the token (or the session id) as `Authorization: Bearer <token>` or `?token=` —
**or** a valid session cookie. `POST /api/auth/exchange` (`handleExchangeToken`) is how a
browser gets the cookie: given the raw token in the request body, it validates it,
then issues a **separate, independently-random session id** (`sessionCookieToken`,
16 random bytes) as an `httpOnly`, `SameSite=Strict` cookie named `chemorc_session`.
The answer carries the same id (`session`): the page keeps it in memory and sends it as a
bearer, as some browsers store no `Secure` cookie of a local http address.
This is deliberately decoupled from the pairing token itself — a leaked cookie must
not disclose the reusable token, and vice versa. From the browser side
(`frontend/src/App.svelte`): the dashboard opens with `?token=<four-word-token>` in
the URL, exchanges it for the cookie on mount, then immediately strips the token
from the URL bar (`history.replaceState`) so it's never persisted in browser
history/bookmarks — every request after that authenticates via the cookie alone.

**Login code** (`api/login-code.go`): `gui` and `gui connect` start the browser with a
one-time code in place of the token, as a command line can be read by every user of the
machine. `NewLoginCode` makes it (128 random bits, `LoginCodeTTL`, one at a time),
`POST /api/auth/login-code` hands one to a client that has the token (`gui connect`), and
`/api/auth/exchange` takes it once. It is no credential anywhere else. For the same reason the
server's token can come from `CHEMORC_SERVER_TOKEN` (`ServerTokenEnv`), which chemOrc removes
from its environment once read.

**Per-IP lockout** (`api/token.go`): each IP has a budget of 10 auth failures per
minute; using it up locks the IP out for 30 s, doubling with each further lockout up
to 15 min, and the escalation is forgotten after an hour without a lockout. Lockout
and token expiry are checked before any token comparison on every `/api` path,
`/api/shutdown` included (comparing first would let a correct guess shut the
server down even during a lockout — an unlimited-rate oracle). This is a hard
cooldown rather than a per-request sleep because a sleep-based throttle is trivially
bypassed by concurrent requests. It is a per-minute budget, not a "reset after 5 s
without a failure" decay, because an attacker could pace around such a decay (9
guesses, a 5 s pause, repeat) without ever being locked out. The budget also covers
a stale browser tab retrying its ~10 s status poll with an old token: it makes 6
failures a minute and never locks the user out of their own dashboard (if
failures never expired, such a tab would re-arm a near-maximum lockout forever).

**`/api/shutdown`** accepts `Authorization: Bearer`/`?token=` against `APIToken`, as
every other endpoint does, and **also** the session cookie as a fallback authorization
path. The fallback exists to support the GUI's "Logout" button
(`frontend/src/lib/state/session.js`'s `logout`): logout is implemented as killing the
whole chemOrc server process (the same graceful `Shutdown()` path a `Ctrl-C` on the server uses; `gui connect`'s Ctrl-C does not call it), and a client that only ever exchanged its one-time token (the
common case — the raw token is stripped from the URL immediately after exchange and
never otherwise persisted) has no Bearer/query token left to send after a page
reload, only the httpOnly cookie the browser still holds. Without this fallback,
Logout would be unusable after any reload.

### Origin/CORS and CSWSH

`requestGuard` (`api/csrf.go`, modelled on ChemDesktop's `WithCSRFGuard`) runs before
authentication on every request, so a refused request never counts as a failed login:

- **Exact own origin.** An `Origin` header must name the origin the request was sent
  to (`http(s)://` + the `Host` header); anything else gets `403`, and no CORS header
  is ever granted. Every port of `localhost` is a different origin: a page on another
  local port (an ELN, Dozzle, a dev server) must not drive the dashboard, and the
  `SameSite=Strict` cookie doesn't stop it (sites ignore ports). The WebSocket
  console upgrader (`api/instance-console-pty.go`) uses the same check (CSWSH). Requests
  without `Origin` (curl, `gui connect`) pass. "Own origin" is the `Host` rather than
  the bound address because the browser may reach the server through an SSH tunnel
  or the vite dev proxy on another port (the dev proxy therefore keeps the browser's
  `Host`, `changeOrigin: false`).
- **Host.** While bound to loopback, the `Host` must be a loopback name
  (`localhost`, `127.0.0.1`, `[::1]`, any port) — against DNS rebinding.
- **CSRF header.** With a token set, a state-changing `/api` request (not GET/HEAD)
  needs `X-Requested-With: chemOrc` (`core.GUIRequestHeader`; the dashboard adds it to
  every API call, `frontend/src/lib/util/api-headers.js`) or a Bearer token: a form post or
  `no-cors` fetch can't add either, and the session cookie alone isn't enough.
- **Headers.** `X-Frame-Options: DENY`, `frame-ancestors 'none'`,
  `Referrer-Policy: no-referrer` (the first page load carries `?token=`), and
  `Cache-Control: no-store` on `/api`.

### Proxied tools: the web plugins and Traefik's dashboard

`api/tool-proxy.go` serves the local web tools under the dashboard's own origin with
`net/http/httputil.ReverseProxy`, so a browser that reaches the dashboard (locally, on a
headless server's address, or through `gui connect`'s one tunnel) reaches them too:

- **`/dozzle/`** → `127.0.0.1:<Dozzle's port>` (read from its compose file, as
  `webtool.Tool.Port` does). Dozzle's compose file sets `DOZZLE_BASE=/dozzle`
  (`core.DozzleBasePath`; Dozzle mounts its whole router, pages, assets, API and
  streams under it), so the path goes upstream unchanged. Dozzle publishes on `127.0.0.1`
  only.
- **`/goaccess/`** is the report page GoAccess writes (`goaccess/report/index.html`), served as a
  file by `serveNetworkDashboard` with one change: the address of its WebSocket becomes a
  JavaScript expression of the browser's own address, so it works behind `gui connect` and HTTPS.
  Only `/goaccess/ws` goes to `127.0.0.1:<port>`, with the Origin `core.GoAccessOrigin`, the only
  one GoAccess accepts (`--origin`). Until there is something to show, the page says what is
  missing (a proxy, a visit) and loads itself again.
- **`/glances/`** → `127.0.0.1:<port>`; Glances serves under that prefix itself (`url_prefix`). It answers
  the host `core.ToolHost` only (`webui_allowed_hosts`), which the proxy sends in place of the
  browser's. Only `GET` and `HEAD` go through, and the `POST`s of its page that change nothing on the
  machine (`glancesWrites`).
- **`/traefik/`** → `127.0.0.1:proxy.TraefikDashboardPort`, only while Traefik is the
  configured proxy (`DetectProxyType`, a file read). Traefik's `api.basePath` cannot be
  combined with `api.insecure`, so the prefix is stripped instead and sent as
  `X-Forwarded-Prefix` (Traefik's `/` redirect honours it); the proxy also puts it in front
  of any other root-relative `Location`, sends `/traefik/` itself to `/traefik/dashboard/`,
  and rewrites the dashboard page's `window.APIUrl` (Traefik's own `"/api/"`) to
  `/traefik/api/` (the page's assets are relative and its router uses the URL hash, so
  nothing else names a path).
- The upstreams are fixed (`dozzleUpstream`/`traefikUpstream`, also the tests' seams): host
  `127.0.0.1`, a port chemOrc configured; nothing in a request chooses the target. The
  transport ignores HTTP proxy variables.
- **Authentication**: the auth middleware covers both prefixes like `/api` (pairing token
  as Bearer or `?token=`, or the `chemorc_session` cookie, which has `Path=/` and so
  comes along in a new tab opened from the dashboard). A tool request without it gets
  `401` with a page that links to the dashboard's sign-in. Only a presented token counts
  as a failed login there: a Dozzle tab keeps reconnecting with a stale cookie after the
  dashboard restarted, and must not lock its own user out (the cookie's session id is
  128 random bits, nothing to guess). The guard's own-origin and Host checks apply
  unchanged; the CSRF header is required only under `/api` (Dozzle's own scripts don't
  send it; a cross-site form can't carry the `SameSite=Strict` cookie).
- **Credentials stay here**: `Authorization`, the chemOrc request header, the session
  cookie and `?token=` are removed before a request goes upstream, and a `Set-Cookie` of
  `chemorc_session` from a tool is dropped. The browser's `Host` is kept (Dozzle's
  WebSocket checks `Origin` against it).
- **Streams**: `FlushInterval: -1` writes every chunk through at once (Dozzle's logs and
  events are server-sent events); WebSocket upgrades (Dozzle's shell, when enabled) go
  through `ReverseProxy`'s upgrade handling, which reaches the connection through
  `refWriter`'s `Unwrap`/`Hijack`. An open stream counts as an active operation, so the
  local dashboard's idle shutdown waits for it. `refWriter` adds its `ref` only to `/api`
  bodies; a tool's error bodies stay its own.
- **Answers of its own**: a tool that isn't configured (Dozzle) or isn't the proxy
  (Traefik) gets a plain `404` saying so; one that doesn't answer a plain `502`. Logged:
  each page or stream opened at debug, an unreachable tool at warn (no query, no
  credentials).

---

## 7. Execution and error-handling conventions

### Mockable execution seams

All process execution and container invocation goes through a small set of
package-level function variables in `engine`, never direct `exec.Command` calls at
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
real. The dry run belongs to the goroutine (`core/dry-run-scope.go`) rather
than to a parameter, so no engine function needs one. A goroutine an operation starts
must be started with `core.Go` to stay dry; the guard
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

### The panic/recover error model (no `os.Exit` in `engine`)

`engine` never calls `os.Exit`. An unrecoverable failure deep in business logic calls
`core.LogFatal` (`core/constants.go`), which logs the error and then **panics** with an
unexported `*fatalError` type — it does not unwind the process. The `*fatalError`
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
survive a `core.LogFatal` from deep inside, e.g. a failed instance start, without the
whole dashboard going dark for every other open tab/instance.

### Logging conventions

chemOrc's own log is shown in Dozzle by a busybox container of Dozzle's compose project
(`dozzleLogService`): it mounts the work folder read-only, not the single file (a file mount stays on the
old inode after a rotation, a folder mount lets `tail -F` follow the name), runs with
`network_mode: none`, a read-only root, `cap_drop: [ALL]` and, on Unix, the user and group that own
`chem_orc.log` (created 0600 by the log writer, so only its owner can read it); the folder also holds
`chem_orc.yml` with the installation key, but anyone who can run Docker is root-equivalent on the host
already, so the mount adds no exposure.

chemOrc writes one JSON log, `chem_orc.log`, through zerolog. Importance is the level,
not a separate file:

| Level | What goes there |
| --- | --- |
| info | the run header (`LogRunHeader`, once per run: version, commit, OS/arch, Docker Engine and Compose versions, work folder, installation id, config version, air-gap/quiet/dry-run/accessible/debug, the command line with `SecretFlags` redacted); start and end of every state-changing action (`ActionStart`); decisions (`LogDecision`/`LogInstance`); slow steps (`TimeStep`); every Docker command that changes something; configuration writes; a scheduled job's summary; failed dashboard requests (status ≥ 400 but 401, 409, 429); GUI server start/stop, idle shutdown, non-loopback binds, shutdown requests |
| warn | as before, plus security events — failed GUI logins and lockouts — through `core.LogSecurity` |
| error | failures, including `Execute`'s final line, "`` `<command>` failed (reference <run>/<op>); details in chem_orc.log ``", with `ref` and its cause |
| debug | only with `--debug`: prompts and non-secret answers, menu hops, queries (`ps`, `inspect`, `--version`) and their failures |
| trace | only with `--debug`, **dropped when the log rotates**: GUI requests (method, path, status, duration — never the query string), WebSocket/console chatter, spinner/progress, command output of queries, status polling |

`--debug` sets the global level to trace. The console shows engine's `NotifyUI` messages
and the CLI's own lines (debug only with `--debug`, trace never); quiet runs show nothing.

**Where it goes.** `core/log-writer.go` rotates the file at `LogMaxBytes` into
`chem_orc.log.1.gz` … `.LogKeepRotated.gz` (gzip; constants in `core/constants.go`), 0600.
Several processes share the file, so every write holds `.chem_orc.log.lock` and stats the path
to follow a rotation done by another process. Rotation happens under that lock: the file is
renamed to `.1`, then rewritten to `.1.gz` without its trace lines (`compressRotated`; the
plain file is removed only once the `.gz` is in place, and a plain `.n` left by a failed
compression is shifted like the others and still read). A failed write never fails the
command. `plainLogWriter` strips colour codes before the writers.

**Warn file.** `splitLogWriter` (`core/log-files.go`) sends every line to
`chem_orc.log` and warn, error, fatal and panic lines also to `chem_orc.warn.log`, a second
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
command (`startupFreeCommands`): the root pre-run returns before the Docker check, the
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

**Recovery** (`engine/recover-site.go`, `instance new from-backup --scan`): `ScanForRecovery`
reads a folder (sets by the `name` in their settings files, `backup.SnapshotsIn`; archives
by their folder's name, opened with `backup.ResticRepo` and the password file found;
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
`recover-site.svelte.js`; its location fields are `ArchiveLocationFields.svelte`, shared with the
place of an instance's archives.

**The support bundle** (`engine.SupportBundle`, `system maintain support-bundle`): the log
and rotated files, `chem_orc.yml`, each instance's compose files and `docker compose
config` (`backup.ComposeConfig`), container log tails (`ContainerLogTail`, as in every backup), docker
version/info, `ps -a`/networks/volumes filtered by `InstallationLabel`, free space, each
companion's files (`core.Companions`, minus `HistoryNeverTrack`) and container log tails. `--with-pii` (`SupportBundle(dest, true)`) adds the last `SupportBundleELNLogTail` lines of each
ELN log file (`shared/log`, `tailFile` reads from the end), as `instances/<name>/eln-logs/`, secrets still
redacted; README.txt and the file name (`SupportBundlePIIInfix`) say so. YAML goes through
`core.RedactYAML` (every value under a secret-named key, `IsSecretName`), everything
else through `RedactText`. `TestSupportBundleHoldsEverythingAndNoSecret` plants fake
secrets in every source and fails if one reaches any member: extend it with any new member.

**Rules** (the guard test `internal/guards/log-guard_test.go` enforces the first three):

- **Typed fields only**: `.Str`, `.Int`, `.Err`, `.Dur`, … Never `.Interface(`, `.Any(`
  or `.Fields(` with a map — reflection can dump whole structs, secrets included.
- **Never zerolog's `.Fatal()` or `.Panic()`**: `.Fatal()` calls `os.Exit` (skipping every
  deferred cleanup and the config lock release), `.Panic()` panics outside the recover
  model. Use `LogFatal` (in `core`) in core and `core.Fatal` in the interfaces; they log at error and
  raise a `*fatalError` that keeps its cause.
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
  every line of `chem_orc.log`: add a flow there when you add a path that logs what a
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
  script via stdin (§8), never interpolated into a shell command or SQL string —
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
  made outside chemOrc") for every command not in `readOnlyCommands`
  (`cli/config-lock.go`), under the locks `lockConfigFor` took; `historyAfterCommand`
  runs when the command ends — in `dispatch` for a command picked from a menu, and
  in `Execute` otherwise, so failed commands are recorded (marked "(failed)").
  API: the single-operation gate middleware (§6). Nothing is recorded under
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

Before the first instance exists, the CLI and the dashboard offer the same short list
(`engine.OnboardingSteps`, in that order): the history of chemOrc's files, the System Dashboard,
the reverse proxy, Dozzle, the Network Dashboard, and what to share with the developers. Core owns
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
  (air-gapped without the companion's images, checked with `core.MissingImages`); `blocked` with a `Reason` while it waits for another step
  (the Network Dashboard for a reverse proxy); else `pending`.
- **Left out.** A step that is of no use here is not in the list at all, so it is never counted,
  shown or reported; a debug line says why. That is the history while git is missing or too old
  (`engine.OnboardingGitCheck`, a seam for tests), and the telemetry step where nothing can be sent
  (air-gapped, no receiver address). Everywhere else the history reports a git problem with
  one message (`history.GitError`, texts `core.HistoryGitMissingMsg`/`HistoryGitOldMsg`);
  `GET /api/system/history` carries it as `gitProblem` (empty when git is fine).
- **Show and Offer.** `Show` is true while no instance exists: the dashboard then has its page.
  `Offer` is true when a step is pending too: the CLI then asks. Unavailable and blocked steps
  don't keep it open.
- **Actions.** `engine.OnboardingEnableHistory(iface)` is `HistoryEnable` (writing
  `chem_orc.yml` first if there is none) and `done`. `engine.OnboardingStartTool(step)`
  configures the step's web tool (`engine.OnboardingTool`) with its usual settings on the first free
  port from its default, starts it, logs the start's duration
  (`TimeStep`, it may pull the image) and stores `done`. A failed action stores nothing, so
  the step is offered again; the configuration of a tool that didn't start is taken back, as it
  would count as done. The proxy has no engine action of its own: the CLI runs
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
  the configuration. Each step's state is read again when its turn comes: a proxy set up in its
  step makes the Network Dashboard a question. Each question carries its explanation as the huh
  description (`confirmDescribed`, `selectDescribed`; in accessible mode, whose plain prompts show no
  description, the explanation is printed first). Then the root menu offers install.
- **API** (`api/onboarding.go`). `GET /api/system/onboarding` answers
  `{onboarding}`; `POST /api/system/onboarding/:step` takes `{"choice": "do"|"skip"}`
  and answers the same plus `message`. `telemetry` with `do` also takes `telemetry` (bool) and
  `email`; `proxy` takes `skip` only. The POSTs
  go through the single-operation gate and the history hook like every other.
- **Dashboard** (`frontend/src/lib/state/onboarding.svelte.js`, `GettingStartedView.svelte`). The
  "Getting started" page is first in the navigation while `Show` is true, and the page opened on
  load then; once an instance exists, it is gone and the dashboard opens on Instance. The first
  instance's button is always usable. `PluginBadge.svelte` marks the plugins here and on the
  Plugins page.

---

## 8. Talking to Rails: `RunRailsCommand` and the user-management commands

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

---

## 9. Testing conventions

- **No Docker required.** Every test seam (`ExecCommandDir`, `CallVirtualizerDir`,
  crontab read/write via `SetCrontabMocksForTest`, `stubPrompter` at the CLI layer)
  is a package-level function variable that tests swap out for a stub — never a
  live process or container.
- **`coreTestFixture`** — a shared test helper (introduced during the item-9 test
  suite expansion) that sets up a temp `WorkDir`/`Conf` pair, deduping ~140 tests'
  worth of independently-reinvented save/restore boilerplate. Not every test uses
  it — some rely on `os.Chdir` alongside `WorkDir`, which the plain fixture doesn't
  do, so converting those would desync `WorkDir` from the process's actual cwd.
- **Golden command tree** — `cli/testdata/command_tree.txt` is a snapshot of every
  registered command and its flags (`command`, `[comma,separated,flags]`), verified
  by `TestCommandTreeSnapshot` and regenerated with `UPDATE_GOLDEN=1 go test ./cli -run
  CommandTree`. This is the single most authoritative list of "what commands
  actually exist today" — more reliable than any prose description, including this
  document's.
- **Injection corpus** — `engine/argv-injection_test.go` runs a corpus of
  shell-metacharacter-laden inputs through every user-facing validator and the
  argv-construction call sites, asserting the resulting argv never gives a shell
  anything to interpret.
- **Opt-in Docker integration test** — `engine/integration-docker_test.go` (`//go:build
  integration`) exercises a real instance create/start/ping cycle against the
  project's actual `payload/compose.yml`. Not part of the default `go test ./...`
  run (needs Docker + network + several minutes); run explicitly with `go test
  -tags=integration ./engine/... -run TestDockerIntegration_InstanceLifecycle -v
  -timeout 15m`.
- Run the full suite with `go vet ./... && go test ./...` (add `-race` for the
  stricter check used before merging; CI runs `go test ./... -race`); the frontend
  (§11) has its own `npx vite build && npm test -- --run`.

---

## 10. CLI command-reference generation

The exhaustive, per-command flag/usage reference (`docs/cli/*.md`) is **generated**,
not hand-written, using Cobra's own documentation generator
([`github.com/spf13/cobra/doc`](https://pkg.go.dev/github.com/spf13/cobra/doc)). This
developer guide and `docs/user-guide.md` deliberately don't restate every flag; they
describe *why* the subsystems behind those commands are built the way they are.

- **`cli/gendocs.go`** exports `GenerateMarkdownDocs(dir string) error`, which calls
  `doc.GenMarkdownTree(rootCmd, dir)`. It lives inside the `cli` package (not a
  standalone `package main`, and not a `//go:build ignore` file) specifically
  because `rootCmd` and the rest of the command tree are unexported — a generator
  outside `cli` cannot reach them. Before generating, it forces `rootCmd.Use =
  core.NameCLI` (normally derived from `os.Args[0]`, which would be the generator
  binary's own name, not `chemOrc`, if left alone) and sets
  `rootCmd.DisableAutoGenTag = true` (suppresses Cobra's "Auto generated by
  spf13/cobra on `<date>`" footer, so regenerating when nothing else changed
  doesn't produce a diff of nothing but timestamps).
- **`tools/gendocs/main.go`** is a thin, normally-buildable `package main` (covered
  by `go build ./...`/`go vet ./...` like anything else in the module — no build tag
  to remember) that just calls `cli.GenerateMarkdownDocs("docs/cli")`.
- **To regenerate** after changing any command's `Use`/`Short`/`Long` text or its
  flags:

  ```bash
  go run ./tools/gendocs
  ```

  This overwrites the Markdown file for every currently-registered command in place;
  it does not delete stale files left over from a removed command, and it does not
  touch `docs/cli/README.md` (hand-written, not generated — see below). If a command was renamed or removed, delete its old
  `docs/cli/chemOrc_*.md` file by hand after regenerating.
- **`docs/cli/README.md`** is a short, hand-written index (GenMarkdownTree doesn't
  produce one itself) linking to the top-level `chemOrc.md` page, from which every
  other generated page is reachable via its "SEE ALSO" links.

### Completion with Tab

A shell runs `chemOrc __complete <words>` on every press of Tab. `core.CompletionRun` recognises
such a run by its first word, and nothing of a normal start happens in it: no log file, no
Docker check, no identity key, no question, no write; `chem_orc.yml` is read if it can be.
`Execute` hands over to `answerCompletion` at once. The suggestions are in `cli/complete.go`:
`argSuggestions` (positional values by command) and `flagSuggestion` (values by flag). They may read
files, never Docker or the network. A new flag that takes a file goes into `fileFlags`
(`TestCompletionKnowsEveryFileFlag`); a flag without an entry suggests nothing.

`system completion enable` writes cobra's script (`completionScript`) and, except for fish, a block
between `CompletionBlockBegin` and `CompletionBlockEnd` in the shell's start-up file
(`engine/shell-completion.go`). The bash script works without the bash-completion package
(`bashWords`). `TestCompletionInRealShells` presses Tab in real bash and zsh.

---

## CLI, dashboard and API parity

Every feature is reachable from the command line, the dashboard and the HTTP API, or an
entry below says why one side doesn't have it. The CLI is the reference: its commands are
what the user guide and `docs/cli` describe; the API routes (`api/api.go`) are what the
dashboard calls (`frontend/src`). The Dashboard column names the rail tab (Instance, Users,
Logs, Consoles, Workspace File Explorer, Plugins, Advanced) and the block on it; "Backups" is
the Backups block of the Instance tab. A dash means "not there, on purpose" (the reason follows
the table row) and **gap** means "missing, to be built". When you add a command, a route or
a dashboard control, add or change its row here; `TestParityMatrixNamesEveryCommand` fails
when a command of the CLI tree is neither in a row nor in the list of exceptions.

Routes are `/api/...`; `:i` is `instances/:name`.

### Instance lifecycle

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| List the instances | `system instances`, `instance check status --all` | `GET /instances` | instance picker |
| Switch the selected instance | `switch` | `POST /instances/:name/switch` | instance picker |
| Create an instance | `instance new fresh` (`--use`) | `POST /instances` (`use`) | New instance |
| Compose sources for create and upgrade | the menu of `instance new fresh`, `instance upgrade` | `GET /system/compose-sources` (`for`, `instance`) | New instance and Upgrade, *Compose file* |
| Start, stop, restart | `on`, `off`, `restart` (`--force-retired`) | `POST :i/start`, `stop`, `restart` | Instance, Operations, *Power* |
| Status, ping, statistics | `instance check status` | `GET :i`, `:i/ping` | Instance, header; Operations, *Ping* |
| Services, background jobs, disk space | `instance check status` | `GET :i/health` | Instance, header, *Health* |
| Remove an instance | `instance maintain remove` (`--force`, `--with-backups`; refuses the selected instance) | `DELETE :i` (`force`, `withBackups`; the selected one may go: the first instance that is not retired, by name, is selected afterwards; the only instance is refused) | Instance, Operations, *Remove instance* |
| Reset ELN's code (reset app volume) | `instance maintain reset` | `POST :i/reset` | Instance, Operations, *Reset ELN's code (reset app volume)* |
| Upgrade | `instance upgrade` (`--use`, `--pull-only`, `--prepare`, `--upgrade-only`, `--start`, `--no-backup`) | `POST :i/upgrade` (`use`, `action`, `startAfter`; `noBackup` = `--no-backup`, leaves out the snapshot of `all`) | Instance, Operations, *Upgrade* (the box *Take a snapshot first*) |
| Duplicate on this host | `instance new duplicate local` | `POST :i/duplicate` | Instance, Operations, *Duplicate* |
| Duplicate to another host | `instance new duplicate remote` | - | - (the ssh/scp steps and their prompts live in the CLI; a route needs them in engine first) |
| Copy files in and out | `instance maintain files ...` (`in`, `out`) | `POST :i/copy/in`, `GET :i/copy/out` | Workspace File Explorer |
| Console (psql, rails, shell) | `instance maintain console ...` (`psql`, `rails`, `shell`) | `GET :i/console/ws` | Consoles |

### Backups

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| Snapshot | `instance backup snapshot` (`--db-only`, `--verify`) | `POST :i/backup` | Instance, Backups |
| Archive (restic) | `instance backup archive` | `POST :i/backup` (type) | Backups |
| List snapshots, archives | `instance backup list` (`--type`) | `GET :i/backups` (`type`: snapshot, archive, restorable) | Backups |
| Prune | `instance backup prune` | `POST :i/backups/prune` | Backups |
| Schedule and retention | `instance backup schedule` (`--snapshot`, `--verify`, `--archive`, `--prune`, `--keep-*`, `--default-retention`) | `:i/backups/schedule` (`snapshotVerify`), `:i/backups/retention` | Backups (*Verify each scheduled snapshot*) |
| All instances: schedule, run | `--all-instances` of `backup snapshot`, `archive`, `prune`, `schedule` (with `--verify`) | `/system/backups/schedule` (`snapshotVerify`), `/system/backups/run` (`job`: `snapshot`, `archive`, `prune-snapshot`, `prune-archive`) | Backups, *All Instances* (the prunes are confirmed) |
| Restore by replacement | `instance backup restore` | `POST :i/replace` | Instance, Operations, *Restore from Backup*; Backups, Restore |
| Restore into a new instance from files | `instance new from-backup` | `POST :i/restore` | Backups, Restore Backup |
| Verify (read through) | `instance check backups`, `snapshot --verify` | `GET`, `POST :i/backups/verify` | Backups |
| Encryption on, off, status | `instance backup encryption ...` (`on`, `off`, `status`) | `GET`, `POST :i/backups/encryption` | Backups |
| Export the encryption key | `instance backup encryption key export` | - | - |
| Archive location | `instance settings archives ...` (`show`, `set`, `test`, `local`) | `GET`, `POST :i/backups/location`, `POST :i/backups/location/test`, `DELETE :i/backups/location` | Instance, Backups, *Where the archives are* |
| Recover from an archive location | `instance new from-backup --archive-location` | `POST /system/recovery/scan`, `POST /system/recovery/run` (`location`, `variables`, `keyFile`, `password`), `GET /system/recovery/storages` | Getting started, Backups, *Recover Instances* |

The key export is CLI-only: the key never travels over HTTP.

### Instance settings

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| Address and port | `instance settings address` | `GET`/`POST :i/address` | Instance, Operations, *Address* |
| Services: list, enable, disable | `instance settings services ...` (`list`, `enable`, `disable`) | `GET :i/services`, `POST :i/services/:service/toggle` | Instance, *Services and Configurations* |
| Service image: change, roll back | `instance settings services ...` (`version`, `rollback`) | `POST :i/services/:service/version`, `rollback` | Instance, Operations, *Service versions* |
| Privileges | `instance settings privileges ...` (`minimal`, `standard`) | `GET`, `POST :i/privileges` | Instance, Operations, *Minimal privileges* |
| Networks | `instance settings networks ...` (`shared`, `per-link`) | `GET`, `POST :i/networks` | Instance, Operations, *Per-link networks* |
| ELN config files | `instance settings config ...` (`list`, `view`, `set`, `test-mail`, `delete`) | `:i/configs`, `:i/configs/file`, `:i/config/:kind` (POST takes an optional `section`, DELETE an optional `?section=`), `:i/config/:kind/sections` (`{"shared", "production"}`), `:i/config/:kind/image-keys` (the keys the image's file has, in all and per section: Reset or Clear) | Instance, *Services and Configurations*, Edit |
| Settings of the ELN's `.env` (accounts, e-mail, appearance, jobs) | `instance settings config set .env` (questions by group; with `--key` a warning when the ELN would not understand the value) | `GET`, `POST :i/env-settings` (`values`; the answer has the settings, `changed` and `wasRunning`) | Instance, *Services and Configurations*, `.env` Edit, the form above *Other variables* |
| Test e-mail | `instance settings config test-mail --to`; the questions' *Send a test e-mail* (with the unsaved answers) | `POST :i/env-settings/test-mail` (`to`, `values`) | the E-mail group of that form, *Send a test e-mail* |
| Patches | `instance settings patch ...` (`list`, `add`, `available`, `revert`, `reset`; `--restart`) | `:i/patches`, `patches/add`, `available`, `feed`, `revert`, `reset`, `restart` | Instance, Operations, *Patches* |
| Parcel request | `system maintain parcel request` | `GET :i/parcel-request`, `parcel-request/targets` | Instance, Operations, *Service versions* |
| Users: list, create, update, unlock, reset two-factor sign-in, delete | `instance users ...` (`create --admin`; `describe`, `update`, `unlock`, `reset-2fa` and `delete` take `--user` or `--email`: an address or an abbreviation) | `:i/users`, `:i/users/:user`, `:i/users/:user/reset-2fa` (`:user` is an address or an abbreviation; 404 when none matches, 409 with the matches when several do) | Users, *Statistics* (with the abbreviation) and *Management* (search by name, address or abbreviation) |
| Service logs, log dump | `instance check logs`, `instance check log-dump` | `GET :i/logs`, `:i/logs/dump` | Logs, service logs |

### System

| Feature | CLI | API | Dashboard |
|---|---|---|---|
| Onboarding before the first instance | the bare interactive `chemOrc` (every step; the proxy via `system plugins proxy configure`) | `GET /system/onboarding`, `POST /system/onboarding/:step` {choice: do, skip} | Getting started (while there is no instance; the proxy opens Plugins) |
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
| Network Dashboard: status, start, stop, configure | `system plugins goaccess ...` | `/system/goaccess/...` | Plugins |
| Network Dashboard's page | `system plugins goaccess status` names `/goaccess/` | `/goaccess/` (not under `/api`); `GET /system/goaccess/status` names it as `path` | Plugins, *Open Network Dashboard* |
| System Dashboard: status, start, stop, configure | `system plugins glances ...` | `/system/glances/...` | Plugins |
| System Dashboard's page | `system plugins glances status` names `/glances/` | `/glances/` (not under `/api`); `GET /system/glances/status` names it as `path` | Plugins, *Open System Dashboard* |
| Dozzle's pages | `system plugins dozzle status` prints its loopback URL and `/dozzle/` | `/dozzle/` (Dozzle itself, proxied; not under `/api`); `GET /system/dozzle/status` names it as `path` | Plugins, *Open Dozzle* |
| Telemetry: status, preview, enable, disable, register | `system telemetry ...` | `/system/telemetry...` | Instance, *Installation* |
| Clean up stale resources, images, retired instances | `system maintain cleanup` | `/system/cleanup/...` | Advanced, *Cleanup* |
| Files of the working directory | `system maintain files ...` (`list`, `view`, `edit`) | `/workspace/files` (`instance` on the entries of an instance's folder: the name the `copy` routes take), `/workspace/file` | Workspace File Explorer |
| History of chemOrc's files | `system history ...` | `GET /system/history`, `history/show`, `history/diff`, `POST history/{enable,disable,prune,restore}` | Advanced, *History of chemOrc's Files* |
| Update chemOrc | `system maintain update` | - | - |
| Uninstall | `system maintain uninstall` | - | - |
| Support bundle | `system maintain support-bundle` | `GET /system/support-bundle[?with-pii=true]` | Instance, *Installation* |
| Parcels (export, image, import, load, upgrade) | `system maintain parcel ...` | `POST /system/parcel/{load,import,export,image}` (`format` as `--format`; the dashboard goes by the file name), `POST :i/parcel/upgrade` {path, startAfter} (paths on the chemOrc host; a running instance is turned off after the parcel is loaded; CLI `--start` = `startAfter`); `GET /system/parcel/suggest?request=<path>` or `?instance=<name>` is the file name offered (`parcel.ParcelFileName`) | Plugins, *Air-gap Parcels* |
| Scan a folder for backups | `instance new from-backup --scan` | `POST /system/recovery/scan`, `POST /system/recovery/run` (`folder`; `instances`, `stamps`, `recreateSchedules`, `copyBackups`, `keyPaths`, `adoptInstallation`) | Getting started, Backups, *Recover Instances* |

### Intentionally one-sided

- `gui`, `gui headless`, `gui connect`: they start or reach the dashboard itself; the API has
  no use for them.
- `system completion ...` (`enable`, `disable`): it changes the shell of the person typing.
- `system telemetry send` (hidden) and `system maintain check-installation` (hidden):
  run by the scheduler and the installer, not by people.
- `system maintain update` and `uninstall`: they replace or remove the program that serves
  the API.
- Images are removed by `system maintain cleanup` only interactively (quiet mode lists
  none and removes none); the API removes the images named by ID, the dashboard asks.
- `POST /operations/current/cancel-pull`: Ctrl-C in the CLI.
- `GET /operations/current`, `/auth/exchange`, `/shutdown`, `/system/client-log`,
  `/system/cron-failures/clear`, `/system/known-bad-images/clear`: the dashboard's own
  session and housekeeping. The CLI says the failed scheduled jobs and the known-bad
  images once, itself.
- Takeover of a chemCLI installation (`initialize`): the first run of the CLI, before an
  API exists.

---

## 11. Frontend architecture (Svelte 5 dashboard)

`frontend/` is a Svelte 5 + Vite single-page app, built to a static bundle and
embedded into the Go binary via `main.go`'s `//go:embed all:frontend/dist`
(`api.FrontendDistFS`, served by the `api` package — the frontend never talks to
anything but this same process's REST API and its WebSocket console endpoint).

### Domain state modules: the `create*State`/`create*Controller` pattern

`App.svelte` does not hold every piece of dashboard state and every fetch call: state
is split by domain (Settings, Workspace files, Session/auth, Users, Services/Configs,
Instance lifecycle, Backups). Logs/Console/Navigation stay in `App.svelte` since they
don't carry enough independent state to be worth the extraction. App itself uses full
Svelte 5 runes (`$state`/`$derived`), without mixing in the legacy reactive-declaration
style.

Every extracted domain follows the same shape — a plain (non-Svelte-file) `.js`/
`.svelte.js` module exporting one factory function:

```js
// frontend/src/lib/state/system-settings.svelte.js
export function createSettingsState({ backendUrl, notify }) { ... }
// frontend/src/lib/state/instance-actions.js
export function createInstanceActionsController({ backendUrl, notify, bindings, callbacks }) { ... }
```

`App.svelte` calls each factory once at the top level and destructures what it
returns (state getters, action functions) into local bindings used by the template.
The `.svelte.js` extension (vs. plain `.js`) is Svelte 5's convention for a module
that itself uses runes (`$state` at module scope) rather than just returning plain
values — `system-settings.svelte.js`/`workspace.svelte.js`/`users.svelte.js`/
`backups.svelte.js` hold their own reactive state this way; `services-configs.js`/
`instance-actions.js`/`session.js` are plain controllers (functions + callbacks, no
module-level runes of their own) that instead read/write `bindings` — small getter/
setter objects `App.svelte` passes in — to reach the state that still lives in
`App.svelte` itself. Which pattern a given module uses reflects where its state
actually needed to live when it was extracted, not a strict rule.

### Components (`frontend/src/lib/views/*.svelte`, `frontend/src/lib/components/*.svelte`)

View components, one per tab of the rail (`currentPage` in `App.svelte`): `InstanceView`
(the Instance tab: header, services and configurations, the Operations list of `OpEntry`
rows, each with an `InfoTip` — an (i) button whose tooltip shows on hover and keyboard focus
and is tied to it by `aria-describedby` — then `BackupsView` and the installation-wide
`TelemetryPanel` and `SupportBundlePanel`), `UsersView`, `LogsView` (`ServiceLogs` and
`ChemOrcLog`), `TerminalView`/`TerminalConsole` (the xterm-based PTY console over the
WebSocket endpoint, kept mounted so consoles survive tab switches), `WorkspaceExplorer`/
`WorkspaceFileModal`, `PluginsView` (proxy, Dozzle, `ParcelPanel`) and `AdvancedView`
(`HistoryPanel`, `CleanupPanel`); `NoInstance` is the empty state of the tabs that need an
instance. Besides them: `ConfigEditorModal`/`YamlEditor`, `NewInstanceModal`/
`NewUserModal`, and `LoginGate` (the token-entry screen shown
whenever the session is invalid, unreachable for 5 minutes, or after logout — see the
`api`-side session design in section 6). Each is a fairly conventional Svelte
component taking props/callbacks from `App.svelte`; the domain-module split above is
where the actual state/fetch logic lives, not in these files.

Every modal's `.modal-card` carries `use:modal` (`lib/util/modal.js`): it makes the card a dialog
named by its first heading, moves the focus in, keeps Tab inside and gives the focus back to
what opened it; every close button has an `aria-label`. A new modal does the same.

### Form controls and questions

Nothing the user sees is drawn by the browser in a look or a language of its own:

- **Questions** go through `ask()` and `askText()` (`lib/state/ask.svelte.js`), which show the one card
  in `AskDialog.svelte`. Both return a promise; give the button its verb (`action`) and its role
  (`role`, see below). `confirm()`, `prompt()` and `alert()` are not used.
- **Files** are chosen with `FileField.svelte`. The browser's field lies invisibly over the drawn
  one, so the keyboard, dropping a file and screen readers keep working.
- **What is wrong with a field** (`required`, `min`, `type="email"` and so on) is said below it
  by `lib/util/field-messages.js`, one listener for every form. A form only sets the attributes.
- **Dropdowns, radio buttons, checkboxes, number fields, progress bars, `details` and scrollbars**
  are styled in `app.css` for the bare elements, so a component adds no styles for them. The
  opened list of a dropdown is drawn by chemOrc where the browser allows it; elsewhere it is the
  browser's own in the colours of the theme.

`own-controls.test.js` checks this, and a browser dialog fails every test in `e2e/`.

### Button colours

Every button carries `btn` plus one role class, chosen by what the button does, never by
where it sits: `btn-save` (blue: store a setting or a file), `btn-start` (green: start,
create, restore, run; `▶` on the ones that turn something on), `btn-stop` (red: stop,
`■`), `btn-apply` (amber with dark text: change something that is live, turn a feature on
or off), `btn-delete` (red outline: data goes away) and `btn-neutral` (grey: look, cancel,
navigate; `aria-pressed="true"` marks the selected one of a group). The roles and their
per-theme colours are defined once in `frontend/src/lib/design-tokens.css`
(`--btn-<role>-bg|ink|border|hover-bg|hover-ink`), and so is `.instance-name`, the brown
italic every instance name is shown in. Teal is left for links, the focus ring and the
selected item. `button-roles.test.js` checks that each role's text and every instance name
reach WCAG AA contrast (4.5:1) in both themes, and that no component uses the older
`btn-primary`/`btn-secondary`/`btn-danger`/… classes.

### Testing

`frontend/src/App.test.js` (Vitest + `@testing-library/svelte`) drives the real
rendered app against a mocked `window.fetch`, asserting on rendered text/roles and on
what gets POSTed — this is the primary regression suite for both `App.svelte` and the
domain modules together, since most behavior is only meaningful as their
interaction. `frontend/e2e/app.spec.js` (Playwright) covers a real-browser smoke
path. One known gap: the `TerminalConsole`'s xterm renderer can't run under jsdom (no
real `<canvas>`), so its rendering has never been exercised by an automated test —
only by manual use.
