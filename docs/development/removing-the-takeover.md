# Removing the chemCLI takeover

The takeover of chemCLI 0.2 folders is deprecated: it is
for the move from chemCLI to chemOrc, and goes once the maintainers decide chemOrc is the
standard (no date is set). It is kept removable in one piece:

- Delete: the package `engine/takeover/` (the classifier, its tests and test data included),
  `cli/takeover-chemcli*.go`, `core/coretest/takeover-chemcli.go`, the
  `.gitignore` line that lets the test data in and
  `payload/chemcli/` (ELN 3.1.5's compose file).
- Cut the call sites: `main.go`'s embed of `payload/chemcli/*.yml`;
  `handlePendingMigration` in `cli/interactive.go` and its call in `cli/root.go`, and
  `takeoverHint()` in `cli/root.go`'s menu; `core.PendingMigration` and the
  checks of it (`git grep PendingMigration`, in `core` and `cli`);
  `takeover.ChemCLIBackupRegexp` in `engine/recover-site.go`, which finds chemCLI 0.2's loose backup
  files; the row of `engine/takeover` in `internal/guards/layering_test.go`; `payload/chemcli` in
  `tools/imagehistory/main.go`;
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
