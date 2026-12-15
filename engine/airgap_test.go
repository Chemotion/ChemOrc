package engine

import (
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/chigopher/pathlib"
)

// TestAirgappedDefaultsFalse proves a fresh config is not air-gapped.
func TestAirgappedDefaultsFalse(t *testing.T) {
	coretest.CoreTestFixture(t)
	if core.Airgapped() {
		t.Errorf("expected a fresh configuration to not be air-gapped")
	}
}

// TestPersistAirgapWritesConfig proves PersistAirgap both flips the in-memory
// flag and durably writes cli_state.airgap: true to disk.
func TestPersistAirgapWritesConfig(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())

	if err := core.PersistAirgap(true); err != nil {
		t.Fatalf("PersistAirgap returned error: %v", err)
	}
	if !core.Airgapped() {
		t.Errorf("expected Airgapped() to be true immediately after PersistAirgap")
	}

	onDisk, err := core.ReadYAML(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	if err != nil {
		t.Fatalf("failed to read persisted config: %v", err)
	}
	if !onDisk.GetBool(core.JoinKey(core.StateWord, "airgap")) {
		t.Errorf("expected cli_state.airgap: true to be persisted to %s", core.DefaultConfigFilepath)
	}
}

// TestAirgapIsStickyAcrossWriteConfig proves that, unlike quiet/debug, a
// later unrelated WriteConfig(false) call (as happens on every ordinary
// command that touches the config) does NOT reset airgap back to false -
// this is the entire point of not binding it via Conf.BindPFlag, see
// PersistAirgap's doc comment.
func TestAirgapIsStickyAcrossWriteConfig(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())

	if err := core.PersistAirgap(true); err != nil {
		t.Fatalf("PersistAirgap returned error: %v", err)
	}

	// Simulate a later, unrelated invocation that never passes --airgap:
	// Conf.Set for "airgap" is never called again, only an ordinary
	// non-firstRun WriteConfig, exactly like any other command would do.
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("WriteConfig returned error: %v", err)
	}

	if !core.Airgapped() {
		t.Errorf("expected airgap to remain true after an unrelated WriteConfig(false) call")
	}
	onDisk, err := core.ReadYAML(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	if err != nil {
		t.Fatalf("failed to read persisted config: %v", err)
	}
	if !onDisk.GetBool(core.JoinKey(core.StateWord, "airgap")) {
		t.Errorf("expected cli_state.airgap to remain true on disk after an unrelated WriteConfig(false) call")
	}
}

// TestAirgapPersistsFromFirstRun proves --airgap works even on the very
// first run, before chem_orc.yml exists (PersistAirgap must pick firstRun
// correctly from ExistingFile, and firstRun's quiet/debug reset in
// WriteConfig must not also reset airgap).
func TestAirgapPersistsFromFirstRun(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())

	if exists, _ := core.WorkDir.Join(core.DefaultConfigFilepath).Exists(); exists {
		t.Fatalf("setup: expected no pre-existing config file")
	}

	if err := core.PersistAirgap(true); err != nil {
		t.Fatalf("PersistAirgap returned error: %v", err)
	}
	if !core.Airgapped() {
		t.Errorf("expected Airgapped() to be true after the very first PersistAirgap call")
	}
	onDisk, err := core.ReadYAML(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	if err != nil {
		t.Fatalf("failed to read persisted config: %v", err)
	}
	if !onDisk.GetBool(core.JoinKey(core.StateWord, "airgap")) {
		t.Errorf("expected cli_state.airgap: true to be persisted on first run")
	}
}

// TestPersistAirgapHonorsFalse proves PersistAirgap records the value it is
// given rather than assuming true — this is the escape hatch for an
// installation marked air-gapped by mistake, and the reason `--airgap=false`
// does not invert into switching air-gap mode ON.
func TestPersistAirgapHonorsFalse(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())

	if err := core.PersistAirgap(true); err != nil {
		t.Fatalf("PersistAirgap(true) returned error: %v", err)
	}
	if !core.Airgapped() {
		t.Fatalf("setup: expected the installation to be air-gapped")
	}

	if err := core.PersistAirgap(false); err != nil {
		t.Fatalf("PersistAirgap(false) returned error: %v", err)
	}
	if core.Airgapped() {
		t.Errorf("expected PersistAirgap(false) to clear the air-gap mark")
	}
	onDisk, err := core.ReadYAML(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	if err != nil {
		t.Fatalf("failed to read persisted config: %v", err)
	}
	if onDisk.GetBool(core.JoinKey(core.StateWord, "airgap")) {
		t.Errorf("expected cli_state.airgap: false to be persisted to disk")
	}
}

// TestPersistAirgapFalseOnFreshInstallWritesNothing proves a no-op call
// doesn't create a chem_orc.yml just to record the default — `--airgap=false`
// on a machine that was never air-gapped should leave the filesystem alone.
func TestPersistAirgapFalseOnFreshInstallWritesNothing(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())

	if err := core.PersistAirgap(false); err != nil {
		t.Fatalf("PersistAirgap(false) returned error: %v", err)
	}
	if exists, _ := core.WorkDir.Join(core.DefaultConfigFilepath).Exists(); exists {
		t.Errorf("expected no configuration file to be created by a no-op PersistAirgap(false)")
	}
}

// TestAirgappedAutoCheckUpdateNeverDownloads locks in a guard whose failure
// mode is severe: AutoCheckUpdate runs on EVERY command, and its `latest_eln`
// branch reads LatestReleaseComposeURL (latestElnVersion) — a network download whose failure
// path is a logFatal, so an air-gapped installation reaching it would abort
// whatever unrelated command the user actually typed.
//
// GetLatestVersion is stubbed to report a NEWER version on purpose, forcing
// `required` true. Air-gapped, the real GetLatestVersion reports the current
// version instead, which already makes this branch unreachable — so without
// the stub this test would pass whether or not the guard exists, and would
// quietly stop testing anything the day that implicit coupling changed.
func TestAirgappedAutoCheckUpdateNeverDownloads(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)

	origDownloadFile := core.DownloadFile
	origGetLatestVersion := GetLatestVersion
	defer func() {
		core.DownloadFile = origDownloadFile
		GetLatestVersion = origGetLatestVersion
	}()
	core.DownloadFile = func(fileURL, downloadLocation string) (pathlib.Path, error) {
		t.Errorf("air-gapped AutoCheckUpdate must never attempt a download, but it requested %s", fileURL)
		return pathlib.Path{}, core.ToError("download attempted while air-gapped")
	}
	GetLatestVersion = func() string { return "999.0.0" }

	// Arrange for the `latest_eln` compose download to look due: a last-checked
	// timestamp well over 24h ago, on top of the newer version above.
	core.Conf.Set(core.JoinKey(core.StateWord, "version"), core.VersionCLI)
	core.Conf.Set(core.JoinKey(core.StateWord, "version_checked_on"), time.Now().Add(-72*time.Hour))
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write the test configuration: %v", err)
	}

	// The return value is intentionally not asserted: with GetLatestVersion
	// stubbed to a newer version, "an update is available" is the correct
	// answer. What must not happen is the network call to fetch it.
	_ = AutoCheckUpdate()
}

// TestAirgappedDownloadFileRefuses proves DownloadFile refuses outright when
// air-gapped, without ever attempting a real network call.
func TestAirgappedDownloadFileRefuses(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)

	dest := pathlib.NewPath(t.TempDir()).Join("downloaded")
	_, err := core.DownloadFile("https://example.invalid/does-not-matter", dest.String())
	if err == nil {
		t.Fatalf("expected DownloadFile to refuse when air-gapped")
	}
}

// TestAirgappedGetLatestVersionReturnsCurrent proves GetLatestVersion never
// attempts a network call when air-gapped, falling back to VersionCLI like
// its other error paths.
func TestAirgappedGetLatestVersionReturnsCurrent(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)

	if got := GetLatestVersion(); got != core.VersionCLI {
		t.Errorf("expected GetLatestVersion() to return VersionCLI (%s) when air-gapped, got %s", core.VersionCLI, got)
	}
}

// TestAirgappedParseAndPullComposeSkipsPull proves ParseAndPullCompose skips
// the `docker compose pull` step when air-gapped instead of attempting one.
func TestAirgappedParseAndPullComposeSkipsPull(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)

	origCallVirtualizer := core.CallVirtualizer
	defer func() { core.CallVirtualizer = origCallVirtualizer }()
	pullCalled := false
	core.CallVirtualizer = func(args []string) error {
		pullCalled = true
		return nil
	}

	composePath := pathlib.NewPath(t.TempDir()).Join("compose.yml")
	if err := composePath.WriteFile([]byte(parcelTestComposeBody)); err != nil {
		t.Fatalf("failed to write test compose file: %v", err)
	}

	compose := compose.ParseAndPullCompose(composePath.String())
	if pullCalled {
		t.Errorf("expected ParseAndPullCompose to skip pulling when air-gapped")
	}
	if len(core.GetSubHeadings(&compose, "services")) == 0 {
		t.Errorf("expected the embedded compose to still be parsed and returned")
	}
}

// TestAirgappedExportParcelRefuses proves ExportParcel refuses to build a
// parcel (which requires pulling images) when the local installation is
// itself air-gapped.
func TestAirgappedExportParcelRefuses(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	parcelTestStubDocker(t)

	composePath := pathlib.NewPath(t.TempDir()).Join("compose.yml")
	if err := composePath.WriteFile([]byte(parcelTestComposeBody)); err != nil {
		t.Fatalf("failed to write test compose file: %v", err)
	}

	outPath := pathlib.NewPath(t.TempDir()).Join("out.parcel.tar").String()
	err := parcel.ExportParcel(composePath.String(), outPath, core.PlatformLinuxAmd64, "")
	if err == nil {
		t.Fatalf("expected ExportParcel to refuse when the local installation is air-gapped")
	}
	if exists, _ := pathlib.NewPath(outPath).Exists(); exists {
		t.Errorf("expected no parcel file to be written when ExportParcel refuses")
	}
}
