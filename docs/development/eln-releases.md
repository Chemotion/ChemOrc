# Data that follows the ELN releases

The service matrix, the patch feed, the image history and the privilege sets: what each holds and how a maintainer updates it. The [release checklist](release-checklist.md) says when.

## Determining privileges (repeat on every image pin change)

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

## The service matrix (`payload/matrix.yml`, `engine/compose/matrix.go`)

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
pulled images (digests), and prints the row for review. Without `-compose` it takes payload/compose.yml itself for the release's. It first compares each service's
environment variable names in the release's compose.yml with payload/compose.yml and with
what the generator sets, and stops (exit 3) on a difference until it is run again with
`-env-reviewed`.

> **AI agents and developers building or updating the matrix:** before adding a row (a new
> ELN release) or an image (a new service version), check the environment variables each
> service needs (required, renamed, removed, new) in its repositories at that version: the ELN
> repo at the tag, chem-spectra-app, chemotion-converter-app, chemotion-ketchersvc,
> indigo-service and the bakery. Compare them with what chemOrc writes: the compose.orc.yml
> generator (`engine/compose/orc-*.go`), payload/compose.yml's environment, and the
> config and `.env` handling (`engine/config`). If they differ, STOP and show the developer the
> differences; never draft the row silently.

## The ELN patch feed (`engine/patchfeed`, `tools/patchfeed`)

The maintainers publish fixes to the ELN's own code between releases on the `patches` branch
of chemOrc's repository; chemOrc tells each installation which of them apply to its
instances and applies them through `chemotion patch` (user guide, "Patches from the feed").
Changes that need a new image (dependencies, the services, chemOrc itself) are not patches:
they are a release and a matrix entry. Every URL and file name is a named constant in
`core/constants.go` (`PatchFeed*`). The trust model is in `docs/reference/security.md`.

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
| `Supersedes` | `CP-…, …`: patches this one replaces as a whole. A patch gives way only on the ELN versions this one applies to (or is fixed in), and a global patch only to a global one. |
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

## Image cleanup: the record and the image history list (`engine/system-cleanup-images.go`)

`system maintain cleanup` (and the dashboard's `GET /api/system/cleanup/images`) sorts the
host's images by ID into **tracked** (this installation's, no longer referenced; selected) and
**untracked** Chemotion images (not selected, a warning before the final yes). Nothing else is
listed.

- **The record** (`core/image-record.go`, `core.ImageRecordFilename` =
  `.chemorc-images.json`, 0600, JSON, under a file lock like the cron-failure file, written
  only when `chem_orc.yml` exists and never in a dry run): not a log of pulls, but every image
  this installation *referenced*. `engine.CurrentImageRefs` reads every instance's three compose
  files, every companion's compose file (`core.Companions`) and `core.HelperImages`;
  `engine.RecordImageReferences` adds them, and the CLI calls it in the root pre-run and when
  `Execute` returns, the dashboard when the operation gate is taken and released. So whatever a
  command stops referencing is already in the record; it stays there ("ours, now stale").
  Format: `{"schema": 1, "one_off": "declined"|"done"|"nothing to offer", "one_off_time": …,
  "images": [{"ref", "ids", "first", "last", "by"}]}`; `ref` normalised like `docker image ls`
  (`core.NormaliseImageRef`), `first`/`last` are days, `by` is `instance:<name>`, a
  companion's name (`proxy`, `dozzle`, …) or `helper`, `ids` the image IDs a listing saw for the ref (an old ID of a moved tag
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
- **One step with the stale resources** (`cleanupStale`, and the dashboard's Cleanup step):
  one scan reads `ListCleanupResources` and the images, and either half's failure leaves the
  other usable. The two removals stay apart, each after its own confirmation. The CLI lists
  the images again after a prune (a removed container may have been all that used one) and
  after retired instances are removed, then offering only those not offered before.
