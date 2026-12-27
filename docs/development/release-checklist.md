# Release checklist

For maintainers. Everything that has to happen (a) for every new Chemotion ELN release chemOrc is
to support, (b) for every chemOrc release, and (c) regularly between releases. The reasons and
the details are in the [developer guide](developer-guide.md); the section named in each step
says where. A step that a test enforces names the test; the others are on you.

Commands run from the repository root. Steps that need Docker run on a test host, never on a
production one.

## (a) A new ELN release

Do these first; the ELN release then ships with the next chemOrc release (b).

1. **Compose file and versions.** Put the ELN release's compose file in `payload/compose.yml`
   (its first line names the release) and set `core.LatestForThisCLIRelease`, `core.OrderVersions`
   and `core.ElnComposeURLs` in `core/constants.go`. Why: chemOrc installs only the ELN versions
   it ships. Fails if forgotten: `engine/payload-compose_test.go` (the services must run
   `LatestForThisCLIRelease`).
2. **Environment variables of the services.** Compare the variables each service needs (the ELN,
   chem-spectra-app, the converter, ketchersvc, indigo-service, the bakery) with what chemOrc
   writes; if they differ, stop and show the developer. `go run ./tools/matrix -tag <ELN tag>`
   does the comparison first and exits 3 until it is run again with `-env-reviewed`. Why: a
   renamed or new variable fails silently. [The service matrix](eln-releases.md#the-service-matrix-payloadmatrixyml-enginecomposematrixgo).
3. **Service matrix.** Draft the row with `go run ./tools/matrix -tag <ELN tag>`, review images,
   digests and products, add alternatives and `known_bad` entries by hand, into
   `payload/matrix.yml`. Fails if forgotten: `engine/compose/matrix_test.go` ("update the
   matrix").
4. **Privileges.** For every image pin that changed, determine the capabilities again
   (`tools/privileges/determine.sh digests`, `up`, `ablate <service>`, `run`; procedure in
   "Determining privileges", in [Data that follows the ELN releases](eln-releases.md)) and update `core.PrivilegeSets`. Fails if forgotten:
   `TestPrivilegeSetsMatchThePayload`.
5. **Call graph.** Check whether the ELN now calls a service it did not (or a new service): read
   its code, watch the traffic on a live per-link instance, then update `ServiceLinks`, the
   graph test and the table in [Services](../instance/services.md), and regenerate the golden files with
   `go test ./engine/compose -update-golden` (review them). Fails if forgotten:
   `TestServiceLinksCoverThePayload`, `TestServiceLinksMatchTheCallGraph`. "When the call graph
   changes", in [Compose files and services](compose-and-services.md).
6. **Settings of the ELN's `.env`.** `go run ./tools/envsettings -eln <chemotion_ELN checkout at
   the release>`; it exits 1 while a variable is new or gone. Add new settings to
   `config.EnvCatalogue`, classify the others, drop the gone ones. "Settings of the ELN's `.env`"
   in the same page.
7. **Image history list.** Regenerate `payload/image-history.yml` with
   `go run ./tools/imagehistory -chemcli <clone of chemCLI 0.2>` and commit it if it changed
   (a compose file, the matrix or an `Image*` constant changed). "Image cleanup" there.
8. **Patch feed.** For each ELN patch the release now contains, add a new version with
   `Fixed-In: <release>` on the `patches` branch, then
   `go run ./tools/patchfeed -dir <checkout of patches>` (writes `index.yml`) and
   `go run ./tools/patchfeed -dir <checkout> -check -eln <ELN checkout>`. "The ELN patch feed" there.
9. **Compatibility tables.** Update the ELN version rows in `README.md` ("Compatibility with
   Chemotion ELN") and `docs/start/overview.md`, and the minimum (`core.MinimumELNVersion`) if it
   moves. Why: they name the recommended version.

## (b) A chemOrc release

In this order.

1. **Code freeze.** Nothing else merges. Finish (a) if an ELN release is part of it.
2. **Tests.** `test -z "$(gofmt -l core engine cli api internal tools)" && go vet ./... && staticcheck ./... && go test -count=1 ./...`, and
   in `frontend`: `npm ci && npx vite build && npm test -- --run`. CI runs the same without the gofmt check (with `-race`,
   staticcheck and govulncheck) on every push (`.github/workflows/test.yml`), and the release
   workflow runs it again before building.
3. **Vulnerability checks** (part (c) below), with nothing open that matters.
4. **Image pins.** Review each bundled image's newest patch release and its advisories, and update
   what is behind: `core.ImageBusybox`, `ImageRestic`, `ImageHttpd`, `ImageNginx`, `ImageTraefik`,
   `ImageCertbot`, `ImageGoAccess`, `ImageGlances`, `ImageDozzle` (and the tag in
   `payload/compose/dozzle.yml`, which must be the same), and `ImageShibbolethBase`
   (`payload/proxy/apache-shib/Dockerfile`; a suite tag, rebuilt with `--pull`). A changed pin of
   a hardened service needs (a) step 4 again; if a compose file or an `Image*` constant changed,
   regenerate the image history list ((a) step 7).
5. **Toolchain.** Go version in `go.mod`, Node in `.tool-versions` (both read by the workflows);
   `go mod verify` (the release workflow runs it). Update when a newer patch release fixes
   something.
6. **Docs and texts.** Update `CHANGELOG.md`. Retake the screenshots in `docs/images/` when the
   dashboard looks different. Regenerate the command reference when a command's `Use`/`Short`/
   `Long` or a flag changed: `go run ./tools/gendocs` (the release workflow also regenerates it
   on `main` after the tag of a full release; delete the file of a removed command by hand).
7. **Telemetry receiver.** `core.TelemetryURL` must name the receiver in a release build. While the
   receiver does not answer its health check (`/healthz`), the onboarding leaves out the telemetry and
   mailing-list step and nothing is sent, so check that it answers: `curl -s <TelemetryURL>/healthz`.
   Check also that the privacy notice ([privacy-telemetry.md](../reference/privacy-telemetry.md)) names the right
   contact.
8. **On a test host.** Try the release build where Docker runs for real: a fresh installation through
   the dashboard, an upgrade of an instance made by the previous release, a snapshot and a restore,
   and the proxy chemOrc sets up. The unit tests never start a container.
9. **Citation.** In `CITATION.cff` set `version` (without the `-rc.1` of a pre-release) and, for a
   full release, `date-released` to the day of the release. The workflow publishes nothing if the
   version doesn't fit the tag, or if a full release has no date or one more than 7 days from the
   tagged commit. Try it first: `.github/scripts/check-citation.sh <tag>`.
10. **Version.** `core.VersionCLI` in `core/constants.go` is only the source of truth for
   development builds; the tag becomes the binary's version.
11. **Tag.** Every release, a pre-release too, goes into `main` through a pull request, and the merge
   commit on `main` is tagged. The merge also publishes the docs, so they must describe this release. A
   tag with a hyphen (`3.0.0-rc.1`) is a pre-release, which no installation is offered. Push the tag. `.github/workflows/release-cli.yml` tests, builds the four binaries
   (`core.ReleaseAssets`; `TestReleaseAssetsMatchReleaseWorkflow` keeps workflow and table
   together), checks that the binary reports the tag, and publishes them with `compose.yml`,
   `matrix.yml` and `image-history.yml`. Only for a full release does it regenerate the command
   reference on `main`.
12. **After the tag.** Check the release page (the assets, pre-release or not). Copy `README.md`
    to the chemotion.net page (its links are absolute already; a test keeps them so). The DOI in `CITATION.cff` is the archive of all releases; check it lists the new one.

## (c) Regularly, between releases

- **Go.** `govulncheck ./...` (install it with `go install golang.org/x/vuln/cmd/govulncheck@latest`;
  CI runs it too through `golang/govulncheck-action`). Update the dependency or
  the Go toolchain it names.
- **npm.** `npm audit` in `frontend`. Fix what ships in the dashboard; development-only
  dependencies matter less.
- **Pinned images.** For every pin in the list in (b) step 4 and the services in
  `payload/compose.yml`, look up whether a newer patch release exists and read its advisories
  (a scanner of your choice, for example Trivy or Grype, can list known issues of an image; the
  repository uses none). A fix is a new pin, then (b) step 4.
- **GitHub Actions.** The release workflow pins actions by commit; look for newer releases of
  `actions/checkout`, `actions/setup-go`, `actions/setup-node` and `softprops/action-gh-release`.
- **Patch feed.** Publish patches for ELN problems as they are found ((a) step 8 for the
  `Fixed-In` side).
