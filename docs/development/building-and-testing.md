# Building, testing and releasing

How to build chemOrc from source, what the tests may touch, and how the command reference is made.

## Building from source

End users install a prebuilt release binary (see [Installing chemOrc](../start/install.md)) — building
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
  command's `Use`/`Short`/`Long` text or its flags — see [CLI command-reference generation](#cli-command-reference-generation).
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
path Go silently ignored, as happened in 0.2.x after a repository rename. It also fails, before
anything is published, if `CITATION.cff` doesn't fit the tag
(`.github/scripts/check-citation.sh`: the version, and for a full release its date). The workflow
builds one asset per entry in `core.ReleaseAssets` (OS/arch to file name), which
`system maintain update` downloads. A test (`TestReleaseAssetsMatchReleaseWorkflow`) fails if
the workflow and that table drift apart, so change both together.

`chemOrc.exe` carries the details Windows shows of a program (publisher, product, version).
`.github/scripts/windows-details.sh make <version>` writes them from `winres/winres.json` into a
`.syso` file, which `go build` includes for Windows only, and `check` reads them back from the
built file. It runs go-winres in a fixed version; chemOrc itself doesn't depend on it.

A tag with a hyphen (`3.0.0-rc.1`) is published as a pre-release: GitHub doesn't make it the
latest release, so no installation is offered it. Every release, a pre-release too, reaches `main` through
a pull request, and its merge commit is tagged; only for a full release does the workflow regenerate the command
reference on `main`. Whoever runs a pre-release is offered the final release,
and `system maintain update` never goes back to an older one (`OlderThanThis`).

**Who can merge into `main`.** Rulesets of the repository protect it. "main: pull request with one
approval and passing tests" asks for a pull request, one approval, and the checks `go` and
`frontend`; repository administrators can bypass it, so they look at the checks themselves before they do.
"main: no deletion, no force push" has no bypass. The two checks are the jobs of
`.github/workflows/test.yml`: if one is renamed, change the ruleset too, or every pull request waits for a
check that never comes. The rulesets also refuse a push by the release workflow, so commit the command
reference (`go run ./tools/gendocs`) before a full release; the workflow then finds nothing to change.
The branch `version-0.1` is closed: "version-0.1: locked, administrators push" and "version-0.1: no
deletion, no force push".

Everything to do for a new ELN release, for a chemOrc release and regularly between releases is
listed in the [release checklist](release-checklist.md).

## Testing conventions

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
  ([Frontend architecture (Svelte 5 dashboard)](dashboard-server.md#frontend-architecture-svelte-5-dashboard)) has its own `npx vite build && npm test -- --run`.

## CLI command-reference generation

The exhaustive, per-command flag/usage reference (`docs/cli/*.md`) is **generated**,
not hand-written, using Cobra's own documentation generator
([`github.com/spf13/cobra/doc`](https://pkg.go.dev/github.com/spf13/cobra/doc)). This
developer guide and the pages for users deliberately don't restate every flag; they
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
