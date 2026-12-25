package engine

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/rs/zerolog"
)

// --- UpgradeRequired: pure Conf/version-compare logic, no docker involved ---

func TestUpgradeRequiredMixedInstances(t *testing.T) {
	origConf := core.Conf
	defer func() { core.Conf = origConf }()
	core.Conf = core.NewSafeViper()

	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "4.0.5")

	core.Conf.Set(core.JoinKey(core.InstancesWord, "behind", "name"), "behind-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "behind", "image"), "org/chemotion:eln-4.0.0")

	core.Conf.Set(core.JoinKey(core.InstancesWord, "uptodate", "name"), "uptodate-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "uptodate", "image"), "org/chemotion:eln-4.0.5")

	core.Conf.Set(core.JoinKey(core.InstancesWord, "ahead", "name"), "ahead-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "ahead", "image"), "org/chemotion:eln-4.1.0")

	toUpgrade := UpgradeRequired()

	if core.ElementInSlice("behind", &toUpgrade) == -1 {
		t.Errorf("expected 'behind' instance (older than latest) to require upgrade, got %v", toUpgrade)
	}
	if core.ElementInSlice("uptodate", &toUpgrade) != -1 {
		t.Errorf("expected 'uptodate' instance (matches latest) to NOT require upgrade, got %v", toUpgrade)
	}
	if core.ElementInSlice("ahead", &toUpgrade) != -1 {
		t.Errorf("expected 'ahead' instance (newer than latest) to NOT require upgrade, got %v", toUpgrade)
	}
}

func TestUpgradeRequiredNoLatestVersionConfigured(t *testing.T) {
	origConf := core.Conf
	defer func() { core.Conf = origConf }()
	core.Conf = core.NewSafeViper()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "behind", "name"), "behind-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "behind", "image"), "org/chemotion:eln-4.0.0")

	toUpgrade := UpgradeRequired()
	if len(toUpgrade) != 0 {
		t.Errorf("expected no instances flagged when latest_eln is unset, got %v", toUpgrade)
	}
}

func TestUpgradeRequiredAllUpToDate(t *testing.T) {
	origConf := core.Conf
	defer func() { core.Conf = origConf }()
	core.Conf = core.NewSafeViper()

	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "2.0.0")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "one", "name"), "one-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "one", "image"), "org/chemotion:eln-4.1.0")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "two", "name"), "two-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "two", "image"), "org/chemotion:eln-4.1.0")

	toUpgrade := UpgradeRequired()
	if len(toUpgrade) != 0 {
		t.Errorf("expected no instances flagged when all are up to date, got %v", toUpgrade)
	}
}

// --- InstanceUpgrade: orchestration with rollback on various failure points ---

// upgradeTestFixture bundles the paths/names shared across InstanceUpgrade subtests.
type upgradeTestFixture struct {
	givenName        string
	internalName     string
	instanceDir      string
	oldComposePath   string
	oldComposeBody   string
	newComposeSource string
	newComposeBody   string
}

// upgradeTestSetup wires WorkDir/Conf to a fresh temp dir, writes the
// existing on-disk instance (compose.yml + compose.orc.yml), registers
// it in the config, and writes a candidate replacement compose file
// elsewhere on disk (to be passed as the `use` argument to InstanceUpgrade).
func upgradeTestSetup(t *testing.T) *upgradeTestFixture {
	t.Helper()

	coretest.CoreTestFixture(t)
	origZBoth := core.ZBoth
	t.Cleanup(func() { core.ZBoth = origZBoth })
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()

	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write initial config: %v", err)
	}

	givenName := "upginst"
	internalName := "upginst-123"

	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "name"), internalName)
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "accessAddress"), "http://localhost:4000")
	core.Conf.Set(core.JoinKey(core.InstancesWord, givenName, "image"), "org/chemotion:eln-4.0.0")
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("failed to persist instance config: %v", err)
	}

	instanceDir := core.JoinPath(core.WorkDir, core.InstancesWord, internalName)
	if err := core.MkdirAllDefault(instanceDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}

	oldComposeBody := "services:\n  eln:\n    image: org/chemotion:eln-4.0.0\n    ports:\n      - \"4000:4000\"\n"
	oldComposePath := core.JoinPath(instanceDir, core.ComposeFilename)
	if err := core.WriteFileDefault(oldComposePath, []byte(oldComposeBody)); err != nil {
		t.Fatalf("failed to write old compose file: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instanceDir, core.OrcComposeFilename), []byte("services:\n  eln:\n    environment:\n      - PUBLIC_URL=http://localhost:4000\n")); err != nil {
		t.Fatalf("failed to write old cli compose file: %v", err)
	}

	newComposeBody := "services:\n  eln:\n    image: org/chemotion:eln-4.1.0\n    ports:\n      - \"4000:4000\"\n"
	newComposeSource := core.JoinPath(core.WorkDir, "candidate.compose.yml")
	if err := core.WriteFileDefault(newComposeSource, []byte(newComposeBody)); err != nil {
		t.Fatalf("failed to write candidate compose file: %v", err)
	}

	return &upgradeTestFixture{
		givenName:        givenName,
		internalName:     internalName,
		instanceDir:      instanceDir,
		oldComposePath:   oldComposePath,
		oldComposeBody:   oldComposeBody,
		newComposeSource: newComposeSource,
		newComposeBody:   newComposeBody,
	}
}

// upgradeTestStubVirtualizer stubs CallVirtualizer/CallVirtualizerDir (keyed
// off the argv content, mirroring the idiom in instance-duplicate_test.go)
// and ExecCommand (so InstanceStatus's docker `ps` probe resolves to
// "unknown" without touching a real process). failStep names the single
// step that should report failure; every other recognized step succeeds.
// Recognized values: "image-inspect", "compose-down", "volume-rm", "compose-up", "" (all succeed).
func upgradeTestStubVirtualizer(t *testing.T, failStep string) {
	t.Helper()

	origCallVirtualizer := core.CallVirtualizer
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	origExecCommandDir := core.ExecCommandDir
	t.Cleanup(func() {
		core.CallVirtualizer = origCallVirtualizer
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
		core.ExecCommandDir = origExecCommandDir
	})

	decide := func(args []string) error {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "compose") && strings.Contains(joined, "pull"):
			// image pulling performed inside ParseAndPullCompose; always let it succeed
			// so the test stays focused on the specific InstanceUpgrade failure step.
			return nil
		case strings.Contains(joined, "image") && strings.Contains(joined, "inspect"):
			return stubResult(failStep != "image-inspect")
		case strings.Contains(joined, "compose down"):
			return stubResult(failStep != "compose-down")
		case strings.Contains(joined, "volume rm"):
			return stubResult(failStep != "volume-rm")
		case strings.Contains(joined, "compose up"):
			return stubResult(failStep != "compose-up")
		}
		return nil
	}
	core.CallVirtualizer = func(args []string) error { return decide(args) }
	core.CallVirtualizerDir = func(dir string, args []string) error { return decide(args) }
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ps" {
			// the instance is shut down: InstanceUpgrade refuses anything else
			return []byte("Exited (0) 2 minutes ago upginst-123-eln-1\n"), nil
		}
		return nil, core.ToError("docker not available in tests")
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return core.ExecCommand(stdin, name, args...)
	}
}

// An unreadable status (docker ps failed, InstanceStatus says "unknown") is
// not a shut-down instance: the upgrade must refuse it before it takes the
// containers down and removes the app volume.
func TestInstanceUpgradeRefusesUnknownStatus(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	var destructive []string
	core.CallVirtualizer = func(args []string) error {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "compose down") || strings.Contains(joined, "volume rm") {
			destructive = append(destructive, joined)
		}
		return nil
	}
	core.CallVirtualizerDir = func(dir string, args []string) error { return core.CallVirtualizer(args) }
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return nil, core.ToError("docker not available in tests")
	}

	if status := core.InstanceStatus(fx.givenName); status != "unknown" {
		t.Fatalf("setup: status = %q, want unknown", status)
	}
	if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, false); err == nil {
		t.Fatal("InstanceUpgrade accepted an instance whose status is unknown")
	}
	if len(destructive) > 0 {
		t.Errorf("ran %v on an instance whose status is unknown", destructive)
	}
	if body, _ := os.ReadFile(core.JoinPath(fx.instanceDir, core.ComposeFilename)); string(body) != fx.oldComposeBody {
		t.Errorf("compose file changed:\n%s", body)
	}
}

func TestIsShutDown(t *testing.T) {
	for status, want := range map[string]bool{
		core.StatusExited: true, core.StatusCreated: true, core.StatusUp: false, "unknown": false, "": false,
	} {
		if got := core.IsShutDown(status); got != want {
			t.Errorf("IsShutDown(%q) = %v, want %v", status, got, want)
		}
	}
}

// upgradeTestFindBackupCompose looks for the "old.<timestamp>.compose.yml"
// backup file InstanceUpgrade leaves behind in the instance dir on success.
func upgradeTestFindBackupCompose(t *testing.T, instanceDir string) (string, bool) {
	t.Helper()
	entries, err := os.ReadDir(instanceDir)
	if err != nil {
		t.Fatalf("failed to list instance dir: %v", err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "old.") && strings.HasSuffix(e.Name(), core.ComposeFilename) {
			return e.Name(), true
		}
	}
	return "", false
}

func TestInstanceUpgradeImageNotFoundAbortsAndRestoresOldCompose(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "image-inspect")

	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if err == nil {
		t.Fatal("expected InstanceUpgrade to fail when the new image is not found locally")
	}
	if !strings.Contains(err.Error(), "not available locally") {
		t.Errorf("expected error to mention image unavailability, got: %v", err)
	}

	body, readErr := os.ReadFile(core.JoinPath(fx.instanceDir, core.ComposeFilename))
	if readErr != nil {
		t.Fatalf("failed to read compose file after rollback: %v", readErr)
	}
	if string(body) != fx.oldComposeBody {
		t.Errorf("expected old compose file to be restored, got:\n%s", string(body))
	}
	if _, found := upgradeTestFindBackupCompose(t, fx.instanceDir); found {
		t.Error("expected no leftover 'old.*' backup file once rollback restored it")
	}
	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.0.0" {
		t.Errorf("expected instance image to remain unchanged after failed upgrade, got %q", image)
	}
}

func TestInstanceUpgradeComposeDownFailureRestoresOldCompose(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "compose-down")

	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if err == nil {
		t.Fatal("expected InstanceUpgrade to fail when compose down fails")
	}
	if !strings.Contains(err.Error(), "Failed to stop") {
		t.Errorf("expected error to mention the failed stop, got: %v", err)
	}
	if !errors.Is(err, coretest.ErrStubFailed) {
		t.Errorf("error does not carry the docker command's error: %v", err)
	}

	body, readErr := os.ReadFile(core.JoinPath(fx.instanceDir, core.ComposeFilename))
	if readErr != nil {
		t.Fatalf("failed to read compose file after rollback: %v", readErr)
	}
	if string(body) != fx.oldComposeBody {
		t.Errorf("expected old compose file to be restored, got:\n%s", string(body))
	}
	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.0.0" {
		t.Errorf("expected instance image to remain unchanged after failed upgrade, got %q", image)
	}
}

func TestInstanceUpgradeVolumeRemovalFailureRestoresOldCompose(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "volume-rm")

	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if err == nil {
		t.Fatal("expected InstanceUpgrade to fail when volume removal fails")
	}
	if !strings.Contains(err.Error(), "Failed to remove old app volume") {
		t.Errorf("expected error to mention the failed volume removal, got: %v", err)
	}

	body, readErr := os.ReadFile(core.JoinPath(fx.instanceDir, core.ComposeFilename))
	if readErr != nil {
		t.Fatalf("failed to read compose file after rollback: %v", readErr)
	}
	if string(body) != fx.oldComposeBody {
		t.Errorf("expected old compose file to be restored, got:\n%s", string(body))
	}
	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.0.0" {
		t.Errorf("expected instance image to remain unchanged after failed upgrade, got %q", image)
	}
}

func TestInstanceUpgradeComposeUpFailureRestoresOldCompose(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "compose-up")
	orcPath := core.JoinPath(fx.instanceDir, core.OrcComposeFilename)
	orcBefore, _ := os.ReadFile(orcPath)

	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if err == nil {
		t.Fatal("expected InstanceUpgrade to fail when compose up fails")
	}
	if orc, _ := os.ReadFile(orcPath); string(orc) != string(orcBefore) {
		t.Errorf("%s is not as before:\n%s", core.OrcComposeFilename, orc)
	}
	if !strings.Contains(err.Error(), "Failed to initialize upgraded") {
		t.Errorf("expected error to mention the failed initialization, got: %v", err)
	}
	for _, want := range []string{"app volume were removed", "repeat the upgrade", "turn it on"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the error does not say %q: %v", want, err)
		}
	}

	body, readErr := os.ReadFile(core.JoinPath(fx.instanceDir, core.ComposeFilename))
	if readErr != nil {
		t.Fatalf("failed to read compose file after rollback: %v", readErr)
	}
	if string(body) != fx.oldComposeBody {
		t.Errorf("expected old compose file to be restored, got:\n%s", string(body))
	}
	if _, found := upgradeTestFindBackupCompose(t, fx.instanceDir); found {
		t.Error("expected no leftover 'old.*' backup file once rollback restored it")
	}
	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.0.0" {
		t.Errorf("expected instance image to remain unchanged after failed compose up, got %q", image)
	}
}

// Once the app volume is removed its local patches are gone, even when
// re-creating the containers then fails.
func TestInstanceUpgradeComposeUpFailureClearsLocalPatches(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "compose-up")
	core.Conf.Set(core.JoinKey(core.InstancesWord, fx.givenName, core.LocalPatchesKey),
		[]any{map[string]any{"sha": "abc", "subject": "s", "source": "x", "added": "now"}})

	if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true); err == nil {
		t.Fatal("expected InstanceUpgrade to fail when compose up fails")
	}
	if left := patch.LocalPatches(fx.givenName); len(left) != 0 {
		t.Errorf("local patches %v survived the removal of the app volume", left)
	}
}

// The configuration saved after the app volume is gone must not keep the
// pins the failed upgrade dropped for the new release.
func TestInstanceUpgradeComposeUpFailureKeepsPinsOnDisk(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "compose-up")
	core.SetServiceModel(fx.givenName, "eln", core.ServiceModel{Enabled: true, Image: "org/chemotion:eln-4.0.0"})
	core.SetServiceModel(fx.givenName, "spectra", core.ServiceModel{Enabled: true, Image: "org/spectra:pinned", Unsupported: true})
	core.Conf.Set(core.JoinKey(core.InstancesWord, fx.givenName, core.LocalPatchesKey),
		[]any{map[string]any{"sha": "abc", "subject": "s", "source": "x", "added": "now"}})
	if err := core.WriteConfig(false); err != nil {
		t.Fatal(err)
	}

	if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true); err == nil {
		t.Fatal("expected InstanceUpgrade to fail when compose up fails")
	}
	onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk.GetString(core.ServiceModelKey(fx.givenName, "spectra") + ".image"); got != "org/spectra:pinned" {
		t.Errorf("the saved configuration lost the pin: image %q", got)
	}
}

func TestInstanceUpgradeSuccessSwapsComposeAndUpdatesImage(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")

	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if err != nil {
		t.Fatalf("expected InstanceUpgrade to succeed, got: %v", err)
	}

	body, readErr := os.ReadFile(core.JoinPath(fx.instanceDir, core.ComposeFilename))
	if readErr != nil {
		t.Fatalf("failed to read compose file after upgrade: %v", readErr)
	}
	if !strings.Contains(string(body), "org/chemotion:eln-4.1.0") {
		t.Errorf("expected active compose file to reference the new image, got:\n%s", string(body))
	}

	if _, found := upgradeTestFindBackupCompose(t, fx.instanceDir); !found {
		t.Error("expected the old compose file to be kept as a timestamped backup on success")
	}

	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.1.0" {
		t.Errorf("expected instance image to be updated to the new image, got %q", image)
	}
}

// A successful upgrade renders the pulled-in config copies again from the
// new image's file (read after compose.yml names it) plus the recorded keys.
func TestInstanceUpgradeRebuildsPulledInConfigs(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	pulled := core.JoinPath(fx.instanceDir, core.PullinFolder, "config", "spectra.yml")
	if err := core.MkdirAllDefault(filepath.Dir(pulled)); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(pulled, []byte("production:\n  :nmriumwrapper:\n    :url: /old/\n  :chemspectra:\n    :url: http://mine/\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, fx.givenName, "config", "spectra"), []string{"chemspectra.url=http://mine/"})
	var readFrom []string
	origRead := config.ImageFileReader
	t.Cleanup(func() { config.ImageFileReader = origRead })
	config.ImageFileReader = func(givenName, name string) (string, bool, error) {
		image, _ := instanceElnImage(givenName)
		readFrom = append(readFrom, image)
		if image == "org/chemotion:eln-4.0.0" {
			return "production:\n  :nmriumwrapper:\n    :url: /old/\n", true, nil
		}
		return "production:\n  :nmriumwrapper:\n    :url: /new/\n", true, nil
	}
	if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true); err != nil {
		t.Fatal(err)
	}
	body, _ := os.ReadFile(pulled)
	if !strings.Contains(string(body), "/new/") || !strings.Contains(string(body), "http://mine/") || strings.Contains(string(body), "/old/") {
		t.Errorf("pulled-in copy:\n%s", body)
	}
	// the old image's for the comparison, then the new one's
	if strings.Join(readFrom, " ") != "org/chemotion:eln-4.0.0 org/chemotion:eln-4.1.0" {
		t.Errorf("read the image's file from %q", readFrom)
	}
}

// TestInstanceUpgradeEmptyPortsListDoesNotPanic is the regression guard
// (ChemCLI GitHub issue #19, a panic from an unchecked `x[0]` index during
// upgrade): the old compose file's `ports` key can exist while still being an
// empty list, which must not panic with an index out of range. An empty
// list publishes nothing, so there is nothing to carry over: the upgrade takes the "not found, please
// configure manually" warning path. (An entry that can't be read aborts
// instead; see TestInstanceUpgradeUnreadablePortsAbortsUntouched.)
func TestInstanceUpgradeEmptyPortsListDoesNotPanic(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")

	// Overwrite the old compose file with one whose `ports` key is present
	// but empty - IsSet would have been true, GetStringSlice()[0] would have
	// panicked.
	emptyPortsBody := "services:\n  eln:\n    image: org/chemotion:eln-4.0.0\n    ports: []\n"
	if err := core.WriteFileDefault(fx.oldComposePath, []byte(emptyPortsBody)); err != nil {
		t.Fatalf("failed to overwrite old compose file: %v", err)
	}

	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if err != nil {
		t.Fatalf("expected InstanceUpgrade to succeed (port change is best-effort), got: %v", err)
	}
}

// TestUpgradeFromParcelUsesEmbeddedComposeNoPull is the regression guard for
// the parcel-upgrade path: ParseAndPullCompose (used by the
// normal `instance upgrade`) unconditionally runs `docker compose pull`, which
// would attempt a real network call in an air-gapped environment.
// UpgradeFromParcel must call InstanceUpgrade with pull=false instead
// (engine/parcel/parcel.go), using ParseCompose - confirmed here by never
// stubbing a successful "compose ... pull" response and asserting the
// upgrade still succeeds anyway.
func TestUpgradeFromParcelUsesEmbeddedComposeNoPull(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")

	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose.yml": &fstest.MapFile{Data: []byte(fx.newComposeBody)},
	}

	loadCalled := false
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxAmd64, nil); ok {
			return out, nil
		}
		if len(args) > 0 && args[0] == "save" {
			for i, a := range args {
				if a == "-o" && i+1 < len(args) {
					_ = os.WriteFile(args[i+1], []byte("fake docker save tar content"), 0644)
				}
			}
			return nil, nil
		}
		if len(args) > 0 && args[0] == "load" {
			loadCalled = true
			return nil, nil
		}
		if len(args) > 0 && args[0] == "ps" {
			return []byte("Exited (0) 2 minutes ago upginst-123-eln-1\n"), nil
		}
		return nil, core.ToError("docker not available in tests")
	}

	// Build the parcel first, while CallVirtualizer still permits a
	// "compose ... pull" call (the export side has network access).
	parcelPath := filepath.Join(t.TempDir(), "test.parcel.tar")
	if err := parcel.ExportParcel(fx.newComposeSource, parcelPath, "", ""); err != nil {
		t.Fatalf("ExportParcel failed: %v", err)
	}

	// Now simulate the air-gapped side: any "compose ... pull" call fails
	// outright (no network at all). UpgradeFromParcel must never attempt one.
	pullAttempted := false
	origCallVirtualizer := core.CallVirtualizer
	t.Cleanup(func() { core.CallVirtualizer = origCallVirtualizer })
	core.CallVirtualizer = func(args []string) error {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "compose") && strings.Contains(joined, "pull") {
			pullAttempted = true
			return coretest.ErrStubFailed
		}
		return origCallVirtualizer(args)
	}

	// without a snapshot nothing is upgraded
	stubSnapshotBefore(t, func() error { return coretest.ErrStubFailed })
	if err := UpgradeFromParcel(parcelPath, fx.givenName); err == nil || !strings.Contains(err.Error(), "was not upgraded") {
		t.Fatalf("err = %v, want a refusal for the failed snapshot", err)
	}
	if body, _ := os.ReadFile(fx.oldComposePath); string(body) != fx.oldComposeBody {
		t.Error("a failed snapshot still changed the compose file")
	}
	stubSnapshotBefore(t, func() error { return nil })
	if err := UpgradeFromParcel(parcelPath, fx.givenName); err != nil {
		t.Fatalf("UpgradeFromParcel failed: %v", err)
	}

	if !loadCalled {
		t.Error("expected docker load to have been called")
	}
	if pullAttempted {
		t.Error("UpgradeFromParcel must never attempt a network pull - the images are already loaded")
	}
	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.1.0" {
		t.Errorf("expected instance image to be updated to the new image, got %q", image)
	}
}

// The upgrade keeps the instance published exactly as before: slicing the
// first four characters off the mapping would turn "127.0.0.1:4100:4000"
// into the port "127." and lose the bind address.
func TestInstanceUpgradeCarriesBindAddressAndPort(t *testing.T) {
	for _, tc := range []struct{ old, want string }{
		{"127.0.0.1:4100:4000", "127.0.0.1:4100:4000"},
		{"4100:4000", "4100:4000"},
		{"[::1]:8080:4000", "[::1]:8080:4000"},
		{"14000:4000/tcp", "14000:4000"},
	} {
		t.Run(tc.old, func(t *testing.T) {
			fx := upgradeTestSetup(t)
			upgradeTestStubVirtualizer(t, "")
			body := "services:\n  eln:\n    image: org/chemotion:eln-4.0.0\n    ports:\n      - \"" + tc.old + "\"\n"
			if err := core.WriteFileDefault(fx.oldComposePath, []byte(body)); err != nil {
				t.Fatal(err)
			}
			if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true); err != nil {
				t.Fatalf("upgrade failed: %v", err)
			}
			prefix, port, set, err := core.PublishedExposure(core.JoinPath(fx.instanceDir, core.ComposeFilename))
			if err != nil || !set || prefix+port+":4000" != tc.want {
				t.Errorf("new compose publishes %q%q (set=%v, err=%v), want %q", prefix, port, set, err, tc.want)
			}
		})
	}
}

// A ports entry that can't be read (long syntax, no fixed host
// port) aborts before any file is touched, instead of upgrading into a
// compose file that publishes the wrong port.
func TestInstanceUpgradeUnreadablePortsAbortsUntouched(t *testing.T) {
	for name, ports := range map[string]string{
		"long syntax":   "      - target: 4000\n        published: 4100\n",
		"no host port":  "      - \"4000\"\n",
		"variable port": "      - \"${ELN_PORT}:4000\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			fx := upgradeTestSetup(t)
			upgradeTestStubVirtualizer(t, "")
			body := "services:\n  eln:\n    image: org/chemotion:eln-4.0.0\n    ports:\n" + ports
			if err := core.WriteFileDefault(fx.oldComposePath, []byte(body)); err != nil {
				t.Fatal(err)
			}
			err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
			if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
				t.Fatalf("want an abort that says nothing was changed, got %v", err)
			}
			if got, _ := os.ReadFile(fx.oldComposePath); string(got) != body {
				t.Errorf("old compose file was modified:\n%s", got)
			}
			if _, found := upgradeTestFindBackupCompose(t, fx.instanceDir); found {
				t.Error("the old compose file was renamed to a backup despite the abort")
			}
			if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.0.0" {
				t.Errorf("instance image changed to %q despite the abort", image)
			}
		})
	}
}

// "upgrade only (if already prepared)" and the upgrade step after a
// staged pull must not pull again; only a caller that pulled nothing yet
// (quiet mode) asks InstanceUpgrade to pull.
func TestInstanceUpgradePullsOnlyWhenAsked(t *testing.T) {
	for _, pull := range []bool{false, true} {
		t.Run(fmt.Sprintf("pull=%v", pull), func(t *testing.T) {
			fx := upgradeTestSetup(t)
			upgradeTestStubVirtualizer(t, "")
			pulls := 0
			stubbed := core.CallVirtualizerDir
			core.CallVirtualizerDir = func(dir string, args []string) error {
				if strings.Contains(strings.Join(args, " "), "pull") {
					pulls++
				}
				return stubbed(dir, args)
			}
			stubbedNoDir := core.CallVirtualizer
			core.CallVirtualizer = func(args []string) error {
				if strings.Contains(strings.Join(args, " "), "pull") {
					pulls++
				}
				return stubbedNoDir(args)
			}
			if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, pull); err != nil {
				t.Fatalf("upgrade failed: %v", err)
			}
			if pull && pulls == 0 {
				t.Error("pull=true: no pull was issued")
			}
			if !pull && pulls != 0 {
				t.Errorf("pull=false: %d pull(s) were issued", pulls)
			}
		})
	}
}

// Upgrading from ELN 3 (or older) to 4 warns about REST API
// clients; nothing else does.
func TestUpgradeNotice(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		warn     bool
	}{
		{"3.1.5", "4.0.2", true},
		{"3.1.2", "4.0.2", true},
		{"2.1.1", "4.0.2", true},
		{"4.0.1", "4.0.2", false},
		{"4.0.2", "4.0.2", false},
		{"unknown", "4.0.2", false},
		{"3.1.5", "", false},
	} {
		notice := UpgradeNotice(tc.from, tc.to)
		if (notice != "") != tc.warn {
			t.Errorf("UpgradeNotice(%s, %s) = %q, want warning=%v", tc.from, tc.to, notice, tc.warn)
		}
		if tc.warn && !strings.Contains(notice, core.ChemotionApiURL) {
			t.Errorf("UpgradeNotice(%s, %s) doesn't link to ChemotionApi: %q", tc.from, tc.to, notice)
		}
	}
}

func TestComposeTargetVersion(t *testing.T) {
	for use, want := range map[string]string{
		"embedded":                        core.LatestForThisCLIRelease,
		core.LatestReleaseComposeURL:      "",
		core.ElnComposeURLs["4.0.2"]:      "4.0.2",
		"/home/me/custom-compose.yml":     "",
		"https://example.org/compose.yml": "",
	} {
		if got := ComposeTargetVersion(use); got != want {
			t.Errorf("ComposeTargetVersion(%q) = %q, want %q", use, got, want)
		}
	}
}

// InstanceShutDownStatus: a failed `docker ps` is not shut down; an instance
// docker lists no containers for is (a failed upgrade or reset took them
// down, and the action must be retryable); under --dry-run an unknown status
// passes as before.
func TestInstanceShutDownStatus(t *testing.T) {
	origConf, origExec := core.Conf, core.ExecCommand
	defer func() { core.Conf, core.ExecCommand = origConf, origExec }()
	for name, tc := range map[string]struct {
		statusOut string
		psErr     bool
		dryRun    bool
		want      string
		wantOK    bool
	}{
		"docker ps fails":     {psErr: true, want: "unknown"},
		"no containers":       {want: StatusNoContainers, wantOK: true},
		"exited":              {statusOut: "eln\tExited (0) 1 minute ago x-eln-1", want: core.StatusExited, wantOK: true},
		"up":                  {statusOut: "eln\tUp 3 minutes x-eln-1", want: core.StatusUp},
		"dry-run, ps unknown": {psErr: true, dryRun: true, want: "unknown", wantOK: true},
	} {
		t.Run(name, func(t *testing.T) {
			core.Conf = core.NewSafeViper()
			core.Conf.Set(core.JoinKey(core.InstancesWord, "inst", "name"), "inst-12345678")
			core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), tc.dryRun)
			core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
				if tc.psErr {
					return nil, core.ToError("docker not reachable")
				}
				if args[len(args)-1] == "{{.Names}}" { // the container-list query, not the status one
					return []byte(""), nil
				}
				return []byte(tc.statusOut), nil
			}
			status, ok := InstanceShutDownStatus("inst")
			if status != tc.want || ok != tc.wantOK {
				t.Errorf("InstanceShutDownStatus = %q, %v; want %q, %v", status, ok, tc.want, tc.wantOK)
			}
		})
	}
}

// An upgrade that has to pull images is refused, before the old compose file
// is touched, when Docker's storage has no room for them.
func TestInstanceUpgradeRefusedWithoutSpaceForImages(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "image-inspect")
	storage := t.TempDir()
	stubbed := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "info" {
			return []byte(storage + "\n"), nil
		}
		return stubbed(stdin, name, args...)
	}
	orig := core.FreeSpace
	t.Cleanup(func() { core.FreeSpace = orig })
	core.FreeSpace = func(string) (uint64, error) { return 1, nil }

	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if err == nil || !strings.Contains(err.Error(), "not enough free space") || !strings.Contains(err.Error(), storage) {
		t.Fatalf("want a refusal naming %s, got %v", storage, err)
	}
	body, _ := os.ReadFile(core.JoinPath(fx.instanceDir, core.ComposeFilename))
	if string(body) != fx.oldComposeBody {
		t.Error("the old compose file was touched")
	}
}

// parcelUpgradeOfRunningInstance builds a parcel and runs UpgradeFromParcel on
// an instance that is up; the stubbed docker records the order of its calls,
// and `compose stop` turns the instance to Exited.
func parcelUpgradeOfRunningInstance(t *testing.T, parcelPath func(fx *upgradeTestFixture) string) (calls []string, err error) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose.yml": &fstest.MapFile{Data: []byte(fx.newComposeBody)},
	}
	running := true
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxAmd64, nil); ok {
			return out, nil
		}
		if len(args) > 0 && args[0] == "save" {
			for i, a := range args {
				if a == "-o" && i+1 < len(args) {
					_ = os.WriteFile(args[i+1], []byte("fake docker save tar content"), 0644)
				}
			}
			return nil, nil
		}
		if len(args) > 0 && args[0] == "load" {
			calls = append(calls, "load")
			return nil, nil
		}
		if len(args) > 0 && args[0] == "ps" {
			if running {
				return []byte("Up 2 minutes upginst-123-eln-1\n"), nil
			}
			return []byte("Exited (0) 2 minutes ago upginst-123-eln-1\n"), nil
		}
		return nil, core.ToError("docker not available in tests")
	}
	path := parcelPath(fx)
	inner := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(dir string, args []string) error {
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "compose stop"):
			calls = append(calls, "stop")
			running = false
		case strings.Contains(joined, "compose down"):
			calls = append(calls, "down")
		}
		return inner(dir, args)
	}
	stubSnapshotBefore(t, func() error { calls = append(calls, "snapshot"); return nil })
	err = UpgradeFromParcel(path, fx.givenName)
	return calls, err
}

// stubSnapshotBefore replaces the snapshot before an ELN change.
func stubSnapshotBefore(t *testing.T, take func() error) {
	t.Helper()
	orig := compose.SnapshotBeforeELN
	t.Cleanup(func() { compose.SnapshotBeforeELN = orig })
	compose.SnapshotBeforeELN = func(string) (string, error) { return "20261201-020000", take() }
}

// A running instance is turned off after the parcel is verified and loaded
// and before the snapshot, which comes before the upgrade takes its
// containers down.
func TestUpgradeFromParcelTurnsRunningInstanceOff(t *testing.T) {
	calls, err := parcelUpgradeOfRunningInstance(t, func(fx *upgradeTestFixture) string {
		p := filepath.Join(t.TempDir(), "test.parcel.tar")
		if err := parcel.ExportParcel(fx.newComposeSource, p, "", ""); err != nil {
			t.Fatalf("ExportParcel failed: %v", err)
		}
		return p
	})
	if err != nil {
		t.Fatalf("UpgradeFromParcel of a running instance failed: %v", err)
	}
	if got := strings.Join(calls, ","); got != "load,stop,snapshot,down" {
		t.Errorf("order of calls = %s, want load,stop,snapshot,down", got)
	}
}

// A parcel that fails verification leaves the running instance running.
func TestUpgradeFromParcelFailedVerifyLeavesRunningInstance(t *testing.T) {
	calls, err := parcelUpgradeOfRunningInstance(t, func(fx *upgradeTestFixture) string {
		p := filepath.Join(t.TempDir(), "bad.parcel.tar")
		if err := os.WriteFile(p, []byte("not a parcel"), 0644); err != nil {
			t.Fatal(err)
		}
		return p
	})
	if err == nil {
		t.Fatal("a file that is no parcel must fail")
	}
	if len(calls) != 0 {
		t.Errorf("a failed verification must not stop or change the instance, calls: %v", calls)
	}
}

// An app volume that is already gone (an earlier upgrade failed after
// removing it) doesn't stop a repeated upgrade: it is removed with -f, which
// reports no error for a missing volume and still refuses one in use.
func TestInstanceUpgradeRemovesTheAppVolumeWithForce(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	inner := core.CallVirtualizerDir
	var removal string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "volume rm") {
			removal = strings.Join(args, " ")
		}
		return inner(dir, args)
	}
	if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(removal, "volume rm -f ") {
		t.Errorf("the volume is removed with %q", removal)
	}
}

func TestUpgradeRequired(t *testing.T) {
	origConf := core.Conf
	defer func() { core.Conf = origConf }()

	core.Conf = core.NewSafeViper()

	if required := UpgradeRequired(); len(required) != 0 {
		t.Errorf("Expected 0 required upgrades, got %v", required)
	}

	core.Conf.Set(core.JoinKey(core.StateWord, "latest_eln"), "3.1.2")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "image"), "chemotion/chemotion:eln-3.0.0")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst2", "image"), "chemotion/chemotion:eln-3.1.2")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst3", "image"), "invalid-format")

	required := UpgradeRequired()
	if len(required) != 1 || required[0] != "inst1" {
		t.Errorf("Expected ['inst1'] to need upgrade, got %v", required)
	}
}

func TestInstanceUpgrade(t *testing.T) {
	coretest.CoreTestFixture(t)
	origDownloadFile := core.DownloadFile
	origCallVirtualizer := core.CallVirtualizer
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommand := core.ExecCommand
	origExecCommandDir := core.ExecCommandDir

	defer func() {
		core.DownloadFile = origDownloadFile
		core.CallVirtualizer = origCallVirtualizer
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommand = origExecCommand
		core.ExecCommandDir = origExecCommandDir
	}()

	// Set log to stderr to trace execution
	origZBoth := core.ZBoth
	defer func() { core.ZBoth = origZBoth }()
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-123")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("Failed to create instDir: %v", err)
	}

	oldComposeContent := []byte("services:\n  eln:\n    image: eln-old:3.0.0\n    ports:\n      - \"4000:4000\"\n")
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), oldComposeContent); err != nil {
		t.Fatalf("Failed to write old compose: %v", err)
	}

	cliComposeContent := []byte("services:\n  eln:\n    environment:\n      - PUBLIC_URL=http://localhost:4000\n")
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.OrcComposeFilename), cliComposeContent); err != nil {
		t.Fatalf("Failed to write cli compose: %v", err)
	}

	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "name"), "testinst-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "eln-old:3.0.0")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "port"), 4000)
	_ = core.Conf.WriteConfig()

	core.DownloadFile = func(fileURL, downloadLocation string) (string, error) {
		path := downloadLocation
		_ = core.WriteFileDefault(path, []byte("services:\n  eln:\n    image: eln-new:4.1.2\n    ports:\n      - \"4000:4000\"\n"))
		return path, nil
	}

	var virtualizerCalls []string
	core.CallVirtualizer = func(args []string) error {
		virtualizerCalls = append(virtualizerCalls, strings.Join(args, " "))
		return nil
	}
	core.CallVirtualizerDir = func(dir string, args []string) error {
		return core.CallVirtualizer(args)
	}

	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "pg_isready") {
			return []byte("accepting connections"), nil
		}
		if strings.Contains(argsStr, "psql") {
			return []byte("success"), nil
		}
		if strings.Contains(argsStr, "volumes") {
			return []byte("testinst-12345_chemotion_app"), nil
		}
		if len(args) > 0 && args[0] == "ps" {
			return []byte("Exited (0) 1 minute ago testinst-123-eln-1"), nil
		}
		return []byte("success"), nil
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return core.ExecCommand(stdin, name, args...)
	}

	InstanceUpgrade("testinst", "http://mock-url/docker-compose.yml", true)

	if img := core.Conf.GetString(core.JoinKey(core.InstancesWord, "testinst", "image")); img != "eln-new:4.1.2" {
		t.Errorf("Expected config image version to be upgraded to eln-new:4.1.2, got %q", img)
	}

	foundDown, foundUp := false, false
	for _, call := range virtualizerCalls {
		if strings.Contains(call, "down") {
			foundDown = true
		}
		if strings.Contains(call, "up --no-start") {
			foundUp = true
		}
	}
	if !foundDown {
		t.Errorf("Expected CallVirtualizer for down")
	}
	if !foundUp {
		t.Errorf("Expected CallVirtualizer for up --no-start")
	}
}

// The image that must be here is the one eln will run: a replacement in
// compose.orc.yml comes before the release's own.
func TestReplaceContainersLooksForTheImageInUse(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	if err := core.WriteFileDefault(core.JoinPath(fx.instanceDir, core.OrcComposeFilename), []byte("services:\n  eln:\n    image: org/chemotion:replaced\n")); err != nil {
		t.Fatal(err)
	}
	var inspected string
	core.CallVirtualizer = func(args []string) error {
		if len(args) == 3 && args[1] == "inspect" {
			inspected = args[2]
			return errors.New("no such image")
		}
		return nil
	}
	if stop := replaceContainers(fx.givenName, fx.internalName, "org/chemotion:eln-4.1.0"); stop == nil || inspected != "org/chemotion:replaced" {
		t.Errorf("looked for %q, stopped: %v", inspected, stop != nil)
	}
}
