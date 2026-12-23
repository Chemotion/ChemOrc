package engine

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
)

// The compose files of the instance that is upgraded here: a service with a
// pinned image that no upgrade keeps.
const (
	stepsOldCompose = `services:
  eln:
    image: org/chemotion:eln-4.0.0
    ports:
      - "127.0.0.1:4100:4000"
  ketchersvc:
    image: org/ketcher:1
`
	stepsNewCompose = `services:
  eln:
    image: org/chemotion:eln-4.1.0
    ports:
      - "4000:4000"
  ketchersvc:
    image: org/ketcher:2
`
)

// upgradeSteps is an instance as chemOrc leaves it, with a pinned service, a
// local patch and a credentials file, ready to be upgraded.
func upgradeSteps(t *testing.T) (*upgradeTestFixture, *stepTrace) {
	t.Helper()
	fx := upgradeTestSetup(t)
	s := traceSteps(t)
	for path, body := range map[string]string{fx.oldComposePath: stepsOldCompose, fx.newComposeSource: stepsNewCompose} {
		if err := core.WriteFileDefault(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	core.SetServiceModel(fx.givenName, "eln", core.ServiceModel{Enabled: true})
	core.SetServiceModel(fx.givenName, "ketchersvc", core.ServiceModel{Enabled: true, Image: "org/ketcher:mine", Unsupported: true})
	core.Conf.Set(core.JoinKey(core.InstancesWord, fx.givenName, core.LocalPatchesKey),
		[]any{map[string]any{"sha": "abc", "subject": "s", "source": "x", "added": "now"}})
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}
	coretest.SetArchivePassword(t, fx.internalName, "archive-secret")
	if err := compose.WriteOverrideCompose(fx.givenName, map[string]string{"name": fx.internalName, "accessAddress": "http://localhost:4000"}); err != nil {
		t.Fatal(err)
	}
	return fx, s
}

// The Docker commands of an upgrade, in their order.
const (
	upgradePull    = "compose -f <work>/<id>.compose.yml pull"
	upgradeInspect = "image inspect org/chemotion:eln-4.1.0"
	upgradeDown    = "compose down --timeout " + core.StopTimeoutSeconds + " --remove-orphans [instances/upginst-123]"
	upgradeVolume  = "volume rm -f upginst-123_chemotion_app [instances/upginst-123]"
	upgradeUp      = "compose up --no-start [instances/upginst-123]"
)

// stepsUpgraded is the instance in memory after its upgrade.
const stepsUpgraded = `{"upginst":{"accessaddress":"http://localhost:4000","image":"org/chemotion:eln-4.1.0","name":"upginst-123","services":{"eln":{"enabled":true},"ketchersvc":{"enabled":true,"previous_image":"org/ketcher:mine"}}}}`

// notRecorded are the texts of the error of an upgrade that worked and could
// not be written down because of reason.
func notRecorded(reason string) []string {
	return []string{
		"upginst is upgraded to ELN 4.1.0", "still names ELN 4.0.0", "<work>/chem_orc.yml", reason,
		"`" + core.CommandForCLI + " instance upgrade -i upginst --upgrade-only --use '<work>/candidate.compose.yml'`",
	}
}

// upgradeSuccess is what a successful upgrade changes in the work folder.
var upgradeSuccess = []string{
	"created: instances/upginst-123/old.<stamp>.compose.yml",
	"modified: chem_orc.yml",
	"modified: instances/upginst-123/compose.orc.yml",
	"modified: instances/upginst-123/compose.yml",
}

// upgradeCommands are the Docker commands of an upgrade up to last.
func upgradeCommands(last string) []string {
	all := []string{upgradePull, upgradeInspect, upgradeDown, upgradeVolume, upgradeUp}
	return all[:slices.Index(all, last)+1]
}

// upgradeFailure is a step of the upgrade that fails, with what it leaves.
type upgradeFailure struct {
	name     string
	use      string // default: the compose file of the fixture
	setup    func(t *testing.T, fx *upgradeTestFixture, s *stepTrace)
	fatal    bool     // it ends by LogFatal
	err      []string // texts of the error
	changes  []string // the files that differ from before
	commands []string // the Docker commands that ran
	events   []string // lines the log has, among others
	quiet    string   // a text no line of the log has
	// memory is the instance in memory, from what it was before; default: as
	// before.
	memory func(before string) string
	// repair puts right by hand what stops a second try; default: nothing
	// needs it.
	repair func(t *testing.T, fx *upgradeTestFixture)
	noPull bool
}

// failing makes the Docker command with text in it fail.
func failing(text string) func(*testing.T, *upgradeTestFixture, *stepTrace) {
	return func(_ *testing.T, _ *upgradeTestFixture, s *stepTrace) { s.fail[text] = coretest.ErrStubFailed }
}

// newComposeIs is the content of the compose file to upgrade to.
func newComposeIs(body string) func(*testing.T, *upgradeTestFixture, *stepTrace) {
	return func(t *testing.T, fx *upgradeTestFixture, _ *stepTrace) {
		if err := core.WriteFileDefault(fx.newComposeSource, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
}

// withoutPatches is the instance in memory once the record of its local
// patches is cleared.
func withoutPatches(before string) string {
	return strings.Replace(before, `"local_patches":[{"added":"now","sha":"abc","source":"x","subject":"s"}],`, "", 1)
}

func (tc upgradeFailure) run(t *testing.T) {
	origFS, origDownload := config.DefaultConfigsFS, core.DownloadFile
	t.Cleanup(func() { config.DefaultConfigsFS, core.DownloadFile = origFS, origDownload })
	fx, s := upgradeSteps(t)
	if tc.setup != nil {
		tc.setup(t, fx, s)
	}
	use := tc.use
	if use == "" {
		use = fx.newComposeSource
	}
	want := instancesInMemory(t)
	r := runTraced(t, s, func() error { return InstanceUpgrade(fx.givenName, use, !tc.noPull) })
	r.wantError(t, tc.fatal, tc.err...)
	wantLines(t, "changed files", r.changes, tc.changes)
	wantLines(t, "Docker commands", r.commands, tc.commands)
	for _, want := range tc.events {
		if !slices.Contains(r.events, want) {
			t.Errorf("the log lacks %q:\n  %s", want, strings.Join(r.events, "\n  "))
		}
	}
	for _, line := range r.events {
		if tc.quiet != "" && strings.Contains(line, tc.quiet) {
			t.Errorf("the log has %q", line)
		}
	}
	if tc.memory != nil {
		want = tc.memory(want)
	}
	if r.config != want {
		t.Errorf("in memory:\n%s\nwant\n%s", r.config, want)
	}

	// a second try, with nothing in the way any more
	s.heal()
	core.ForgetInterrupt()
	newComposeIs(stepsNewCompose)(t, fx, s)
	if tc.repair != nil {
		tc.repair(t, fx)
	}
	r = runTraced(t, s, func() error { return InstanceUpgrade(fx.givenName, fx.newComposeSource, true) })
	if r.err != nil {
		t.Fatalf("the second try: %v", r.err)
	}
	wantLines(t, "Docker commands of the second try", r.commands, upgradeCommands(upgradeUp))
	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.1.0" {
		t.Errorf("image after the second try: %s", image)
	}
	if onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed()); err != nil || onDisk.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")) != "org/chemotion:eln-4.1.0" {
		t.Errorf("chem_orc.yml is not in line after the second try (%v)", err)
	}
	if prefix, port, _, err := core.PublishedExposure(fx.oldComposePath); err != nil || prefix+port != "127.0.0.1:4100" {
		t.Errorf("published at %s%s after the second try (%v)", prefix, port, err)
	}
}

// Every step of an upgrade that can fail, with what it leaves: the files of
// the work folder that differ from before (chem_orc.yml and the credentials
// among them), the Docker commands that ran and the instance in memory. A
// second try works.
func TestInstanceUpgradeFailuresAtEveryStep(t *testing.T) {
	oldFileKept := []string{
		"The old compose file could not be put back: it is <work>/instances/upginst-123/old.<stamp>.compose.yml",
		"Rename it to <work>/instances/upginst-123/compose.yml",
	}
	oldGone := func(t *testing.T, fx *upgradeTestFixture, s *stepTrace) {
		s.during["compose down"] = func() {
			name, _ := upgradeTestFindBackupCompose(t, fx.instanceDir)
			_ = os.Remove(core.JoinPath(fx.instanceDir, name))
		}
		s.fail["compose down"] = coretest.ErrStubFailed
	}
	for _, tc := range []upgradeFailure{
		{
			name:  "the instance runs",
			setup: func(_ *testing.T, _ *upgradeTestFixture, s *stepTrace) { s.status = "eln\tUp 2 minutes" },
			err:   []string{"Cannot upgrade an instance that is not properly shut down"},
		},
		{
			name:  "no built-in compose file",
			use:   core.ComposeEmbedded,
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) { config.DefaultConfigsFS = nil },
			err:   []string{"Failed to load embedded compose template: embedded filesystem is not initialized"},
		},
		{
			name: "the built-in compose file can't be written",
			use:  core.ComposeEmbedded,
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) {
				config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte(stepsNewCompose)}}
				core.WorkDir = core.WorkPath("nowhere")
			},
			err: []string{"Failed to write embedded compose template to disk: open <work>/nowhere/<id>.compose.yml"},
		},
		{
			name:  "the file given can't be copied",
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) { core.WorkDir = core.WorkPath("nowhere") },
			err:   []string{"Failed to copy the suggested compose file <work>/candidate.compose.yml: open <work>/nowhere/"},
		},
		{
			name: "the download fails",
			use:  "https://example.org/compose.yml",
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) {
				core.DownloadFile = func(string, string) (string, error) { return "", coretest.ErrStubFailed }
			},
			err: []string{"Download failed: " + coretest.ErrStubFailed.Error()},
		},
		{
			name:  "the new file is not YAML",
			setup: newComposeIs("services: [eln: {ports: - unterminated\n"),
			fatal: true,
			err:   []string{"Failed to read the file: <work>/<id>.compose.yml"},
		},
		{
			name:  "the new file has no eln image",
			setup: newComposeIs("services:\n  other:\n    image: a:1\n"),
			err:   []string{"Failed to identify eln image in the compose file."},
		},
		{
			name:  "the new file has an ELN below the minimum",
			setup: newComposeIs("services:\n  eln:\n    image: org/chemotion:eln-3.1.0\n"),
			err:   []string{"cannot upgrade to ELN 3.1.0"},
		},
		{
			name: "no space for the images",
			setup: func(t *testing.T, _ *upgradeTestFixture, s *stepTrace) {
				s.missing = []string{"eln-4.1.0"}
				inner, storage, free := core.ExecCommand, t.TempDir(), core.FreeSpace
				t.Cleanup(func() { core.FreeSpace = free })
				core.FreeSpace = func(string) (uint64, error) { return 1, nil }
				core.ExecCommand = func(in io.Reader, name string, args ...string) ([]byte, error) {
					if args[0] == "info" {
						return []byte(storage), nil
					}
					return inner(in, name, args...)
				}
			},
			err: []string{"not enough free space"},
		},
		{
			name: "the pull fails and an image is not here",
			setup: func(t *testing.T, fx *upgradeTestFixture, s *stepTrace) {
				newComposeIs("services:\n  eln:\n    image: org/chemotion:eln-4.1.0\n")(t, fx, s)
				s.fail["pull"], s.fail["image inspect"] = coretest.ErrStubFailed, coretest.ErrStubFailed
			},
			fatal:    true,
			err:      []string{"Cannot use the compose file <id>.compose.yml: the image org/chemotion:eln-4.1.0 is not on this host"},
			commands: []string{upgradePull, upgradeInspect},
		},
		{
			name:     "the pull is cancelled",
			setup:    func(_ *testing.T, _ *upgradeTestFixture, s *stepTrace) { s.fail["pull"] = core.ErrPullCancelled },
			fatal:    true,
			err:      []string{core.ErrPullCancelled.Error()},
			commands: []string{upgradePull},
		},
		{
			name: "the published port can't be read",
			setup: func(t *testing.T, fx *upgradeTestFixture, _ *stepTrace) {
				if err := core.WriteFileDefault(fx.oldComposePath, []byte("services:\n  eln:\n    image: org/chemotion:eln-4.0.0\n    ports:\n      - \"4000\"\n")); err != nil {
					t.Fatal(err)
				}
			},
			err:      []string{"cannot carry the published port of upginst over to the new compose file; nothing was changed. Write services.eln.ports in <work>/instances/upginst-123/compose.yml as e.g."},
			commands: upgradeCommands(upgradePull),
			repair: func(t *testing.T, fx *upgradeTestFixture) {
				if err := core.WriteFileDefault(fx.oldComposePath, []byte(stepsOldCompose)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:     "the new file publishes no port",
			setup:    newComposeIs("services:\n  eln:\n    image: org/chemotion:eln-4.1.0\n"),
			err:      []string{"nothing was changed", "services.eln.ports[0] not found in <work>/<id>.compose.yml"},
			commands: upgradeCommands(upgradePull),
		},
		{
			name:     "the old compose file can't be renamed",
			setup:    func(*testing.T, *upgradeTestFixture, *stepTrace) { failRenames(nil, 1) },
			err:      []string{"Failed to create backup of the old compose file: " + coretest.ErrStubFailed.Error()},
			commands: upgradeCommands(upgradePull),
		},
		{
			name: "the old compose file can't be renamed, nor the new one removed",
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) {
				// it is gone already
				failRenames(func() {
					files, _ := filepath.Glob(core.WorkPath("????????." + core.ComposeFilename))
					for _, f := range files {
						_ = os.Remove(f)
					}
				}, 1)
			},
			err:      []string{"Failed to remove the new compose file: remove <work>/<id>.compose.yml"},
			commands: upgradeCommands(upgradePull),
		},
		{
			name:     "the new compose file can't be put in place",
			setup:    func(*testing.T, *upgradeTestFixture, *stepTrace) { failRenames(nil, 2) },
			err:      []string{"Failed to rename the new compose file: " + coretest.ErrStubFailed.Error()},
			commands: upgradeCommands(upgradePull),
		},
		{
			name:  "the new compose file can't be put in place, nor the old one back",
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) { failRenames(nil, 2, 3) },
			err:   append([]string{"Failed to rename the new compose file: " + coretest.ErrStubFailed.Error()}, oldFileKept...),
			changes: []string{
				"created: <id>.compose.yml",
				"created: instances/upginst-123/old.<stamp>.compose.yml",
				"deleted: instances/upginst-123/compose.yml",
			},
			commands: upgradeCommands(upgradePull),
			repair:   putOldComposeBack,
		},
		{
			name: "compose.orc.yml can't be written",
			setup: func(t *testing.T, fx *upgradeTestFixture, _ *stepTrace) {
				replaceByFolder(t, core.JoinPath(fx.instanceDir, core.OrcComposeFilename))
			},
			err:      []string{"Failed to write compose.orc.yml for the new release. ABORT! Nothing was changed: "},
			quiet:    "Failed to put the old compose.orc.yml back",
			commands: upgradeCommands(upgradePull),
			repair: func(t *testing.T, fx *upgradeTestFixture) {
				if err := os.RemoveAll(core.JoinPath(fx.instanceDir, core.OrcComposeFilename)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "compose.orc.yml is damaged",
			setup: func(t *testing.T, fx *upgradeTestFixture, _ *stepTrace) {
				if err := os.WriteFile(core.JoinPath(fx.instanceDir, core.OrcComposeFilename), []byte("services: [damaged\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			},
			err: []string{
				"Failed to write compose.orc.yml for the new release. ABORT! Nothing was changed: ",
				"it is not valid YAML", "Put the file back from a snapshot of upginst",
			},
			quiet:    "Failed to put the old compose.orc.yml back",
			commands: upgradeCommands(upgradePull),
			repair: func(t *testing.T, fx *upgradeTestFixture) {
				if err := os.Remove(core.JoinPath(fx.instanceDir, core.OrcComposeFilename)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "the new file can't be read once it is in place",
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) {
				inner := core.RenamePath
				core.RenamePath = func(from, to string) error {
					err := inner(from, to)
					if err == nil && !strings.Contains(filepath.Base(from), "old.") && filepath.Base(to) == core.ComposeFilename {
						return os.WriteFile(to, []byte("services: [damaged\n"), 0o600)
					}
					return err
				}
			},
			err:      []string{"Failed to write compose.orc.yml for the new release. ABORT! Nothing was changed: "},
			events:   []string{"warn: Could not check the pinned images of upginst against ELN 4.1.0"},
			commands: upgradeCommands(upgradePull),
		},
		{
			name:     "the new image is not here",
			setup:    failing(upgradeInspect),
			err:      []string{"New image org/chemotion:eln-4.1.0 is not available locally. Pull the image or check your connection. ABORT!: new image org/chemotion:eln-4.1.0 not found locally: " + coretest.ErrStubFailed.Error()},
			commands: upgradeCommands(upgradeInspect),
		},
		{
			name:     "the containers can't be removed",
			setup:    failing("compose down"),
			err:      []string{"Failed to stop upginst. Check log. ABORT!: " + coretest.ErrStubFailed.Error()},
			commands: upgradeCommands(upgradeDown),
		},
		{
			name:     "the app volume can't be removed",
			setup:    failing("volume rm"),
			err:      []string{"Failed to remove old app volume. Check log. ABORT! The containers are removed and the instance is off; repeat the upgrade, or turn it on to use it as before: " + coretest.ErrStubFailed.Error()},
			commands: upgradeCommands(upgradeVolume),
		},
		{
			// the app volume is gone, and the patches in it with it
			name:     "the containers can't be made",
			setup:    failing("compose up"),
			err:      []string{"Failed to initialize upgraded upginst. Check log. ABORT! The containers and the app volume were removed and the old compose file is back: repeat the upgrade, or turn it on to use the version it has (it makes them again): " + coretest.ErrStubFailed.Error()},
			changes:  []string{"modified: chem_orc.yml"},
			commands: upgradeCommands(upgradeUp),
			memory:   withoutPatches,
		},
		{
			name: "the containers can't be made, nor chem_orc.yml written",
			setup: func(t *testing.T, _ *upgradeTestFixture, s *stepTrace) {
				s.fail["compose up"] = coretest.ErrStubFailed
				s.during["compose up"] = func() { s.anotherProcessWrites(t) }
			},
			err:      []string{"Failed to initialize upgraded upginst."},
			commands: upgradeCommands(upgradeUp),
			memory:   withoutPatches,
		},
		{
			// everything is put back before the unreadable file is met
			name: "the containers can't be made, and chem_orc.yml is unreadable",
			setup: func(t *testing.T, _ *upgradeTestFixture, s *stepTrace) {
				s.fail["compose up"] = coretest.ErrStubFailed
				s.during["compose up"] = func() { unreadableConfig(t) }
			},
			err: []string{"Failed to initialize upgraded upginst. Check log. ABORT!", coretest.ErrStubFailed.Error()},
			events: []string{
				"error: Unable to read the existing configuration file. To avoid data loss, the configuration was not overwritten.",
				"warn: Could not save that upginst has no local patches any more",
			},
			changes:  []string{"modified: chem_orc.yml"}, // damaged by the test
			commands: upgradeCommands(upgradeUp),
			memory:   withoutPatches,
			repair: func(t *testing.T, fx *upgradeTestFixture) {
				if err := core.WriteConfig(true); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			// the working upgrade stays, and the error says what to do
			name: "the containers are made, and chem_orc.yml is unreadable",
			setup: func(t *testing.T, _ *upgradeTestFixture, s *stepTrace) {
				s.during["compose up"] = func() { unreadableConfig(t) }
			},
			err:      notRecorded("Unable to read the existing configuration file."),
			changes:  upgradeSuccess,
			commands: upgradeCommands(upgradeUp),
			memory:   func(string) string { return stepsUpgraded },
			repair: func(t *testing.T, fx *upgradeTestFixture) {
				if err := core.WriteConfig(true); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "the containers are made, and chem_orc.yml can't be written",
			setup: func(t *testing.T, _ *upgradeTestFixture, s *stepTrace) {
				s.during["compose up"] = func() { s.anotherProcessWrites(t) }
			},
			err:      notRecorded(core.ErrConfigLocked.Error()),
			changes:  []string{upgradeSuccess[0], upgradeSuccess[2], upgradeSuccess[3]},
			commands: upgradeCommands(upgradeUp),
			memory:   func(string) string { return stepsUpgraded },
		},
		{
			// the error doesn't say that the old file is back
			name: "the containers can't be made, nor the old compose file put back",
			setup: func(_ *testing.T, _ *upgradeTestFixture, s *stepTrace) {
				s.fail["compose up"] = coretest.ErrStubFailed
				failRenames(nil, 3)
			},
			err: append([]string{"ABORT! The containers and the app volume were removed: " + coretest.ErrStubFailed.Error()}, oldFileKept...),
			changes: []string{
				"created: instances/upginst-123/old.<stamp>.compose.yml",
				"modified: chem_orc.yml",
				"modified: instances/upginst-123/compose.orc.yml",
				"modified: instances/upginst-123/compose.yml",
			},
			commands: upgradeCommands(upgradeUp),
			memory:   withoutPatches,
			repair:   putOldComposeBack,
		},
		{
			name:  "the old compose file is gone when it should come back",
			setup: oldGone,
			err:   append([]string{"Failed to stop upginst. Check log. ABORT!: " + coretest.ErrStubFailed.Error()}, oldFileKept...),
			changes: []string{
				"modified: instances/upginst-123/compose.orc.yml",
				"modified: instances/upginst-123/compose.yml",
			},
			commands: upgradeCommands(upgradeDown),
		},
		{
			name: "compose.orc.yml can't be put back",
			setup: func(t *testing.T, fx *upgradeTestFixture, s *stepTrace) {
				s.fail["compose down"] = coretest.ErrStubFailed
				s.during["compose down"] = func() { replaceByFolder(t, core.JoinPath(fx.instanceDir, core.OrcComposeFilename)) }
			},
			err: []string{"Failed to stop upginst."},
			changes: []string{
				"created: instances/upginst-123/compose.orc.yml/in-the-way",
				"modified: instances/upginst-123/compose.orc.yml",
			},
			commands: upgradeCommands(upgradeDown),
			repair: func(t *testing.T, fx *upgradeTestFixture) {
				if err := os.RemoveAll(core.JoinPath(fx.instanceDir, core.OrcComposeFilename)); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name:     "not pulled before, and the new image is not here",
			noPull:   true,
			setup:    failing(upgradeInspect),
			err:      []string{"New image org/chemotion:eln-4.1.0 is not available locally."},
			commands: []string{upgradeInspect},
		},
	} {
		t.Run(tc.name, tc.run)
	}
}

// putOldComposeBack renames the kept old compose file back, as its error
// tells the user.
func putOldComposeBack(t *testing.T, fx *upgradeTestFixture) {
	t.Helper()
	name, _ := upgradeTestFindBackupCompose(t, fx.instanceDir)
	if err := os.Rename(core.JoinPath(fx.instanceDir, name), fx.oldComposePath); err != nil {
		t.Fatal(err)
	}
}

// upgradeEvents is what a successful upgrade logs and runs, in its order.
var upgradeEvents = []string{
	"info: Started: upgrade",
	"decision upgrade source (own)",
	"warn: The upgrade drops the 1 local patch(es) of upginst; add them again afterwards if the new version still needs them.",
	"decision upgrade image (<nil>)",
	"info: Pulling images for the services in the compose file <id>.compose.yml",
	"docker " + upgradePull,
	"info: Step took: pull",
	"info: The old compose file is now called: <work>/instances/upginst-123/old.<stamp>.compose.yml.",
	"decision service image (pin dropped)",
	"decision port binding (compose.yml)",
	"decision service image (default)",
	"decision networks (shared)",
	"docker " + upgradeInspect,
	"docker " + upgradeDown,
	"docker " + upgradeVolume,
	"info: Starting docker with command: compose up --no-start",
	"docker " + upgradeUp,
	"info: Step took: compose up",
	"decision local patches (clear)",
	"info: Wrote the configuration file",
	"info: Instance upgraded successfully!",
	"info: Done: upgrade",
}

// A successful upgrade, in each of its variants: what it logs and runs, in
// its order, the files it changes and the instance afterwards.
func TestInstanceUpgradeVariants(t *testing.T) {
	upgraded := stepsUpgraded
	// events with some of them replaced, or left out
	with := func(replace map[string][]string) (out []string) {
		for _, e := range upgradeEvents {
			if by, ok := replace[e]; ok {
				out = append(out, by...)
				continue
			}
			out = append(out, e)
		}
		return out
	}
	pullEvents := func(by ...string) map[string][]string {
		return map[string][]string{upgradeEvents[4]: by, upgradeEvents[5]: nil, upgradeEvents[6]: nil}
	}
	const written = "info: Wrote the configuration file"
	for _, tc := range []struct {
		name    string
		use     string
		noPull  bool
		setup   func(t *testing.T, fx *upgradeTestFixture, s *stepTrace)
		events  []string
		changes []string // default: upgradeSuccess
		config  string   // default: upgraded
	}{
		{name: "pulling", events: upgradeEvents},
		{name: "pulled before", noPull: true, events: with(pullEvents("decision upgrade pull (skip)"))},
		{
			name:  "air-gapped",
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) { core.Conf.Set("cli_state.airgap", true) },
			events: with(pullEvents("warn: This installation is marked air-gapped (cli_state.airgap); refusing to pull images for <id>.compose.yml - " +
				"use `system maintain parcel import`/`upgrade` instead.")),
		},
		{
			name:   "quiet",
			setup:  func(*testing.T, *upgradeTestFixture, *stepTrace) { core.Conf.Set("cli_state.quiet", true) },
			events: upgradeEvents,
		},
		{
			name:    "dry run",
			setup:   func(*testing.T, *upgradeTestFixture, *stepTrace) { core.Conf.Set("cli_state.dry-run", true) },
			changes: []string{},
			config:  "as before",
			events: append(slices.Clone(upgradeEvents[:3]),
				"info: [DRY-RUN] would upgrade upginst to the compose file <work>/candidate.compose.yml (pull: true): replace its compose file, rewrite compose.orc.yml, take its containers down, remove the app volume and recreate the containers",
				"info: Done: upgrade"),
		},
		{
			name: "to the built-in compose file",
			use:  core.ComposeEmbedded,
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) {
				config.DefaultConfigsFS = fstest.MapFS{"payload/compose.yml": &fstest.MapFile{Data: []byte(stepsNewCompose)}}
			},
			events: with(map[string][]string{upgradeEvents[1]: {"decision upgrade source (built-in)"}}),
		},
		{
			name: "to a downloaded compose file",
			use:  "https://example.org/compose.yml",
			setup: func(*testing.T, *upgradeTestFixture, *stepTrace) {
				core.DownloadFile = func(_, to string) (string, error) { return to, core.WriteFileDefault(to, []byte(stepsNewCompose)) }
			},
			events: upgradeEvents,
		},
		{
			name: "of an instance that publishes no port",
			setup: func(t *testing.T, fx *upgradeTestFixture, _ *stepTrace) {
				if err := core.WriteFileDefault(fx.oldComposePath, []byte("services:\n  eln:\n    image: org/chemotion:eln-4.0.0\n")); err != nil {
					t.Fatal(err)
				}
			},
			events: with(map[string][]string{upgradeEvents[7]: {
				"warn: The entry services.eln.ports was not found in the existing compose.yml, remember to configure the new file as per your settings.",
				upgradeEvents[7],
			}}),
		},
		{
			name: "with feed patches",
			setup: func(t *testing.T, fx *upgradeTestFixture, _ *stepTrace) {
				state := `{"instances":{"upginst":{"applied":{"CP-1":2}}}}`
				if err := core.WriteFileDefault(core.WorkPath(core.PatchFeedStateFilename), []byte(state)); err != nil {
					t.Fatal(err)
				}
			},
			events: with(map[string][]string{upgradeEvents[2]: {
				"warn: The upgrade drops the feed patches CP-1 v2 of upginst (patches live in the app volume, which starts fresh); afterwards `" + core.CommandForCLI + " instance settings patch available` offers again those that still apply to the new version.",
				upgradeEvents[2],
			}}),
		},

		{
			name: "although a config file can't be made again",
			setup: func(t *testing.T, fx *upgradeTestFixture, _ *stepTrace) {
				pulled := core.JoinPath(fx.instanceDir, core.PullinFolder, "config", "spectra.yml")
				if err := core.MkdirAllDefault(filepath.Dir(pulled)); err != nil {
					t.Fatal(err)
				}
				if err := core.WriteFileDefault(pulled, []byte("production: {}\n")); err != nil {
					t.Fatal(err)
				}
				core.Conf.Set(core.JoinKey(core.InstancesWord, fx.givenName, "config", "spectra"), []string{"chemspectra.url=http://mine/"})
				read := config.ImageFileReader
				t.Cleanup(func() { config.ImageFileReader = read })
				config.ImageFileReader = func(string, string) (string, bool, error) { return "", false, coretest.ErrStubFailed }
			},
			config: strings.Replace(upgraded, `"image"`, `"config":{"spectra":["chemspectra.url=http://mine/"]},"image"`, 1),
			events: with(map[string][]string{written: {
				written,
				"decision config rebuilt (kept)",
				"warn: Some config files of upginst could not be rendered from the new image and keep their old copy; check them with `instance settings config view`",
			}}),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			origFS, origDownload := config.DefaultConfigsFS, core.DownloadFile
			t.Cleanup(func() { config.DefaultConfigsFS, core.DownloadFile = origFS, origDownload })
			fx, s := upgradeSteps(t)
			if tc.setup != nil {
				tc.setup(t, fx, s)
			}
			use, changes, want := tc.use, tc.changes, tc.config
			if use == "" {
				use = fx.newComposeSource
			}
			if changes == nil {
				changes = upgradeSuccess
			}
			switch want {
			case "":
				want = upgraded
			case "as before":
				want = instancesInMemory(t)
			}
			r := runTraced(t, s, func() error { return InstanceUpgrade(fx.givenName, use, !tc.noPull) })
			if r.err != nil {
				t.Fatal(r.err)
			}
			wantLines(t, "log and Docker commands", r.events, tc.events)
			wantLines(t, "changed files", r.changes, changes)
			if r.config != want {
				t.Errorf("in memory:\n%s\nwant\n%s", r.config, want)
			}
		})
	}
}

// Upgrades within one second each keep the compose file they replace, under a
// name of its own that the history keeps too.
func TestInstanceUpgradesInOneSecondKeepEveryOldFile(t *testing.T) {
	now := upgradeNow
	t.Cleanup(func() { upgradeNow = now })
	upgradeNow = func() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.Local) }
	fx, s := upgradeSteps(t)
	for _, version := range []string{"4.1.0", "4.1.1", "4.1.2"} {
		newComposeIs(strings.Replace(stepsNewCompose, "4.1.0", version, 1))(t, fx, s)
		if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, false); err != nil {
			t.Fatal(err)
		}
	}
	for name, version := range map[string]string{"old.20260102-030405": "4.0.0", "old.20260102-030405-2": "4.1.0", "old.20260102-030405-3": "4.1.1"} {
		name += "." + core.ComposeFilename
		body, err := os.ReadFile(core.JoinPath(fx.instanceDir, name))
		if err != nil || !strings.Contains(string(body), "eln-"+version) {
			t.Errorf("%s (%v) is not the file of ELN %s:\n%s", name, err, version, body)
		}
		path := core.JoinPath(core.InstancesWord, fx.internalName, name)
		if !slices.ContainsFunc(core.HistoryAllowlist, func(pattern string) bool { ok, _ := filepath.Match(pattern, path); return ok }) {
			t.Errorf("the history does not keep %s", path)
		}
	}
}
