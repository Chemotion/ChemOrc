package engine

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	parcelpkg "github.com/Chemotion/chemOrc/engine/parcel"
	"github.com/Chemotion/chemOrc/engine/patch"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/rs/zerolog"
)

// TestDryRunInstanceRemove proves that --dry-run leaves an instance fully
// intact: no folder deletion, no config-entry removal, no config persist.
func TestDryRunInstanceRemove(t *testing.T) {
	coretest.CoreTestFixture(t)
	origCallVirtualizerDir := core.CallVirtualizerDir
	origZBoth := core.ZBoth
	defer func() {
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ZBoth = origZBoth
	}()

	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))

	var virtualizerCalls [][]string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		virtualizerCalls = append(virtualizerCalls, args)
		return nil
	}

	given := "victim"
	internal := "victim-123"
	core.Conf.Set(core.JoinKey(core.InstancesWord, given, "name"), internal)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, internal)
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create instance dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(instDir, "compose.yml"), []byte("services: {}\n")); err != nil {
		t.Fatalf("failed to write compose file: %v", err)
	}

	if err := InstanceRemove(given, true); err != nil {
		t.Fatalf("dry-run InstanceRemove returned error: %v", err)
	}

	if exists, _ := core.PathExists(instDir); !exists {
		t.Errorf("dry-run removed the instance folder %s", instDir)
	}
	if core.Conf.GetString(core.JoinKey(core.InstancesWord, given, "name")) != internal {
		t.Errorf("dry-run removed the config entry for %s", given)
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)); exists {
		t.Errorf("dry-run persisted the configuration file")
	}
}

// TestDryRunExecCommand proves the ExecCommand seam does not execute anything in dry-run.
func TestDryRunExecCommand(t *testing.T) {
	origConf := core.Conf
	origZBoth := core.ZBoth
	defer func() {
		core.Conf = origConf
		core.ZBoth = origZBoth
	}()

	core.Conf = core.NewSafeViper()
	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)

	marker := filepath.Join(t.TempDir(), "marker")
	if _, err := core.ExecCommand(nil, "touch", marker); err != nil {
		t.Fatalf("dry-run ExecCommand returned error: %v", err)
	}
	if exists, _ := core.PathExists(marker); exists {
		t.Errorf("dry-run ExecCommand actually executed the command")
	}
}

// TestDryRunInstanceConfig proves --dry-run leaves an instance's optional
// config files untouched: WriteInstanceConfig/DeleteInstanceConfig back
// raw-file and structured per-key config editing, so this is the single
// choke point for both.
func TestDryRunInstanceConfig(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)

	given := "victim"
	internal := "victim-123"
	core.Conf.Set(core.JoinKey(core.InstancesWord, given, "name"), internal)

	existing := core.JoinPath(core.WorkDir, core.InstancesWord, internal, "shared", "pullin", "config", "spectra.yml")

	if err := config.WriteInstanceConfig(given, "config/spectra.yml", "production:\n  key: value\n"); err != nil {
		t.Fatalf("dry-run WriteInstanceConfig returned error: %v", err)
	}
	if exists, _ := core.PathExists(existing); exists {
		t.Errorf("dry-run WriteInstanceConfig actually wrote a file")
	}

	// Write a real file outside dry-run, then confirm dry-run delete leaves it alone.
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)
	if err := config.WriteInstanceConfig(given, "config/spectra.yml", "production:\n  key: value\n"); err != nil {
		t.Fatalf("real WriteInstanceConfig returned error: %v", err)
	}
	if exists, _ := core.PathExists(existing); !exists {
		t.Fatalf("setup: expected the real (non-dry-run) write to have created the file")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := config.DeleteInstanceConfig(given, "config/spectra.yml"); err != nil {
		t.Fatalf("dry-run DeleteInstanceConfig returned error: %v", err)
	}
	if exists, _ := core.PathExists(existing); !exists {
		t.Errorf("dry-run DeleteInstanceConfig actually deleted the file")
	}
}

// TestDryRunConfigureProxy proves --dry-run never writes any proxy
// configuration file or starts anything - ConfigureProxy's real body has
// ~15 file-write/remove call sites; a single top-level check is used
// instead of gating each one individually.
func TestDryRunConfigureProxy(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)

	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatalf("dry-run ConfigureProxy returned error: %v", err)
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, "proxy")); exists {
		t.Errorf("dry-run ConfigureProxy actually created the proxy directory")
	}
}

// TestDryRunConfigureDozzle proves --dry-run never writes Dozzle's compose
// file or starts it.
func TestDryRunConfigureDozzle(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	origDefaultConfigsFS := config.DefaultConfigsFS
	config.DefaultConfigsFS = os.DirFS(".")
	defer func() { config.DefaultConfigsFS = origDefaultConfigsFS }()

	if err := dozzle.ConfigureDozzle(8090, true); err != nil {
		t.Fatalf("dry-run ConfigureDozzle returned error: %v", err)
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, "dozzle")); exists {
		t.Errorf("dry-run ConfigureDozzle actually created the dozzle directory")
	}
}

// Dry runs of the file writers that had no dry-run check of their own must
// change nothing on disk. HOME points inside WorkDir so the harness also sees
// writes to the home folder.

// dryRunGapsFixture loads the baseline config and points HOME into WorkDir.
func dryRunGapsFixture(t *testing.T) {
	t.Helper()
	coretest.ConfigBaselineFixture(t)
	home := core.JoinPath(core.WorkDir, "home")
	if err := core.MkdirAllDefault(home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
}

func TestDryRunCopyFileChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	src := core.WorkPath("source.yml")
	if err := os.WriteFile(src, []byte("services: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	assertDryRunNoChanges(t, func() error { return core.CopyFile(src, core.WorkPath("copy.yml")) })
}

func TestDryRunParcelImportAndUpgradeChangeNothing(t *testing.T) {
	dryRunGapsFixture(t)
	loadCalled := parcelTestStubDocker(t)
	// a real, valid parcel (and its checksum file) to import from
	compose := core.WorkPath("compose-in.yml")
	if err := os.WriteFile(compose, []byte(parcelTestComposeBody), 0600); err != nil {
		t.Fatal(err)
	}
	parcel := core.WorkPath("p.tar")
	if err := parcelpkg.ExportParcel(compose, parcel, "", ""); err != nil {
		t.Fatalf("failed to build the test parcel: %v", err)
	}
	*loadCalled = false

	details := &NewInstance{GivenName: "gamma", Name: "gamma-0a0b0c", AccessAddress: "http://localhost"}
	assertDryRunNoChanges(t, func() error { return ImportParcel(parcel, details) })
	assertDryRunNoChanges(t, func() error { return UpgradeFromParcel(parcel, "alpha") })
	if *loadCalled {
		t.Error("a dry-run parcel import/upgrade ran docker load")
	}
}

func TestDryRunExportParcelChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	parcelTestStubDocker(t)
	assertDryRunNoChanges(t, func() error {
		return parcelpkg.ExportParcel("embedded", core.WorkPath("p.tar"), "", "")
	})
}

// TestDryRunProxyCertificatesNotWritten: GenerateSelfSignedCert is only
// reached through what configures, refreshes or starts the proxy, which must
// not write it under dry-run - not even when the certificate is missing.
func TestDryRunProxyCertificatesNotWritten(t *testing.T) {
	dryRunGapsFixture(t)
	// the real configure below would make the routed instances' networks
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) { return nil, nil }
	assertDryRunNoChanges(t, func() error {
		return proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil)
	})

	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
		t.Fatalf("failed to configure the proxy: %v", err)
	}
	cert := core.WorkPath("proxy", "ssl", "cert.pem")
	if !core.ExistingFile(cert) {
		t.Fatalf("the proxy configuration did not write %s", cert)
	}
	if err := os.Remove(cert); err != nil {
		t.Fatal(err)
	}
	assertDryRunNoChanges(t, func() error { proxy.RefreshProxy(); return nil })
	assertDryRunNoChanges(t, proxy.StartProxy)
	assertDryRunNoChanges(t, proxy.RestartProxy)
}

// TestDryRunResticCommandChangesNothing: runResticCommand creates neither
// the repository folder nor the password file under dry-run.
func TestDryRunResticCommandChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) { return nil, nil }
	assertDryRunNoChanges(t, func() error {
		_, err := backup.RunResticCommand("beta", []string{"snapshots", "--json"}, nil)
		return err
	})
}

// stubDockerSeams records every docker call and answers `ps` as exited.
func stubDockerSeams(t *testing.T) *[]string {
	t.Helper()
	origCV, origCVD, origEC, origECD := core.CallVirtualizer, core.CallVirtualizerDir, core.ExecCommand, core.ExecCommandDir
	t.Cleanup(func() {
		core.CallVirtualizer, core.CallVirtualizerDir, core.ExecCommand, core.ExecCommandDir = origCV, origCVD, origEC, origECD
	})
	var calls []string
	core.CallVirtualizer = func(args []string) error { calls = append(calls, strings.Join(args, " ")); return nil }
	core.CallVirtualizerDir = func(dir string, args []string) error { calls = append(calls, strings.Join(args, " ")); return nil }
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "ps" {
			return []byte("Exited alpha-a1b2c3-eln-1"), nil
		}
		calls = append(calls, strings.Join(args, " "))
		return nil, nil
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		return nil, nil
	}
	return &calls
}

// writeAlphaCompose gives instance alpha a folder with a compose file.
func writeAlphaCompose(t *testing.T) {
	t.Helper()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n    ports:\n      - \"4000:4000\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

// InstanceUpgrade writes and renames compose files and runs docker; under
// dry-run it must do none of it.
func TestDryRunInstanceUpgradeChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	calls := stubDockerSeams(t)
	writeAlphaCompose(t)
	target := core.WorkPath("target-compose.yml")
	if err := os.WriteFile(target, []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.1.0\n    ports:\n      - \"4000:4000\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	assertDryRunNoChanges(t, func() error { return InstanceUpgrade("alpha", target, true) })
	if len(*calls) > 0 {
		t.Errorf("a dry-run upgrade ran docker: %q", *calls)
	}
}

// InstanceSnapshot goes through TakeSnapshot, which returns early under
// dry-run: nothing is written and docker is not asked.
func TestDryRunInstanceSnapshotChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	calls := stubDockerSeams(t)
	writeAlphaCompose(t)
	assertDryRunNoChanges(t, func() error { return backup.InstanceSnapshot("alpha", core.PortionFull) })
	if len(*calls) > 0 {
		t.Errorf("a dry-run snapshot ran docker: %q", *calls)
	}
}

// RestoreDB verifies the dump (read-only), then RestoreDBFromFile stops at
// its dry-run line before any docker call or write.
func TestDryRunRestoreDBChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	calls := stubDockerSeams(t)
	writeAlphaCompose(t)
	dumpDir := core.JoinPath(core.WorkDir, core.InstancesWord, "alpha-a1b2c3", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(dumpDir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(dumpDir, "db.sql.gz"), coretest.RestoreActiveTestMockGzBytes(coretest.RestoreActiveTestDump), 0600); err != nil {
		t.Fatal(err)
	}
	assertDryRunNoChanges(t, func() error {
		return backup.RestoreDBFromFile("alpha", core.WorkPath(core.InstancesWord, "alpha-a1b2c3", core.InstanceBackupFolder, "db.sql.gz"))
	})
	if len(*calls) > 0 {
		t.Errorf("a dry-run database restore ran docker: %q", *calls)
	}
}

// parseComposeWithPull may write a temp compose file into the working
// directory (embedded/URL sources) but removes it again before it returns;
// its pull runs through the virtualizer seam, which only logs under dry-run.
func TestDryRunParseComposeWithPullChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	stubDockerSeams(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("services:\n  eln:\n    image: complat/chemotion:eln-4.1.0\n"))
	}))
	t.Cleanup(srv.Close)
	t.Chdir(core.WorkDir)
	assertDryRunNoChanges(t, func() error {
		_, err := compose.ParseAndPullCompose(srv.URL + "/compose.yml")
		return err
	})
}

// InstanceStart creates host folders, rewrites compose.orc.yml and the
// Traefik routing and runs `compose up -d`: under dry-run none of it.
func TestDryRunInstanceStartChangesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	calls := stubDockerSeams(t)
	writeAlphaCompose(t)
	assertDryRunNoChanges(t, func() error { return InstanceStart("alpha") })
	if len(*calls) > 0 {
		t.Errorf("a dry-run start ran docker: %q", *calls)
	}
}

// DumpInstanceLogs would create the archive file; under dry-run it must not.
func TestDryRunDumpInstanceLogsWritesNothing(t *testing.T) {
	dryRunGapsFixture(t)
	stubDockerSeams(t)
	writeAlphaCompose(t)
	dest := core.WorkPath("dump.tar.gz")
	assertDryRunNoChanges(t, func() error { return DumpInstanceLogs("alpha", dest) })
}

// This dry-run test of the patch operations lives in engine, next to the other
// dry-run tests, because it needs assertDryRunNoChanges (the dry-run harness
// stays in engine). patchDryFake and patchDryRunSetup are copies of the
// fixtures in engine/patch/patch_test.go, which engine cannot import.

// patchDryFake stands in for docker: `compose ps --services` answers with the
// running services, `chemotion patch ...` with the given output/error per
// subcommand. It records every chemotion argv and, for `add`, what was
// staged on the host at that moment.
type patchDryFake struct {
	running  string            // compose ps --status running --services
	outputs  map[string]string // by patch subcommand (list, add, revert, reset)
	errs     map[string]error
	calls    [][]string
	staged   []string // files in the staging folder during `add`
	snapshot int
}

func patchDryRunSetup(t *testing.T, f *patchDryFake) (instanceDir string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "image"), "complat/chemotion:eln-4.0.2")
	instanceDir = core.WorkPath(core.InstancesWord, "inst1-123")
	if err := os.MkdirAll(instanceDir, 0755); err != nil {
		t.Fatal(err)
	}
	origExec, origCall, origSnap := core.ExecCommandDir, core.CallVirtualizerDir, patch.PatchSnapshot
	t.Cleanup(func() {
		core.ExecCommandDir, core.CallVirtualizerDir, patch.PatchSnapshot = origExec, origCall, origSnap
	})
	patch.PatchSnapshot = func(string, string) error { f.snapshot++; return nil }
	core.CallVirtualizerDir = func(dir string, args []string) error {
		f.calls = append(f.calls, args)
		return nil
	}
	core.ExecCommandDir = func(dir string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if strings.Contains(joined, "ps --status running --services") {
			return []byte(f.running), nil
		}
		_, after, ok := strings.Cut(joined, "chemotion patch ")
		if !ok {
			t.Fatalf("unexpected command: %s", joined)
		}
		f.calls = append(f.calls, args)
		sub := strings.Fields(after)[0]
		if sub == "add" {
			_ = filepath.WalkDir(filepath.Join(dir, core.PatchStagingFolder), func(p string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					rel, _ := filepath.Rel(filepath.Join(dir, core.PatchStagingFolder), p)
					f.staged = append(f.staged, filepath.ToSlash(rel))
				}
				return nil
			})
		}
		return []byte("bash: cannot set terminal process group (-1): Inappropriate ioctl for device\nbash: no job control in this shell\n" + f.outputs[sub]), f.errs[sub]
	}
	return instanceDir
}

// Under --dry-run an add stages nothing on the host.
func TestDryRunNoChanges_AddPatch(t *testing.T) {
	patchDryRunSetup(t, &patchDryFake{})
	// The real exec seam honours dry-run; no docker runs.
	core.ExecCommandDir = func(string, io.Reader, string, ...string) ([]byte, error) {
		t.Fatal("dry-run reached a command") // replaced below
		return nil, nil
	}
	core.ExecCommandDir = dryRunExecForPatch
	src := t.TempDir()
	_ = os.WriteFile(filepath.Join(src, "0001-a.patch"), []byte("From x\n\ndiff --git a/x b/x\n"), 0644)
	assertDryRunNoChanges(t, func() error { _, err := patch.AddPatchFromPath("inst1", src, false); return err })
	assertDryRunNoChanges(t, func() error { _, err := patch.ResetPatches("inst1"); return err })
}

// dryRunExecForPatch answers like ExecCommandDir does under dry-run.
func dryRunExecForPatch(string, io.Reader, string, ...string) ([]byte, error) {
	if !core.DryRun() {
		return nil, errors.New("not a dry run")
	}
	return []byte("accepting connections"), nil
}

// Dry runs of the config and state writers must change
// nothing on disk. HOME points inside WorkDir so the harness also sees
// writes to ~/.chemorc_state (and the real one is never touched).

func TestDryRunClearGUIStateChangesNothing(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	cfgPath := core.Conf.ConfigFileUsed()
	content := coretest.BaselineConfigYAML + "gui_state:\n  port: 24366\n  token: alpha-beta-gamma-delta\n"
	if err := os.WriteFile(cfgPath, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	assertDryRunNoChanges(t, core.ClearGUIState)
}

func TestDryRunStateFileWritersChangeNothing(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	home := core.JoinPath(core.WorkDir, "home")
	if err := core.MkdirAllDefault(home); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	if err := os.WriteFile(core.ChemOrcStateFilePath(), []byte("dozzle_state:\n  port: 8080\n"), 0600); err != nil {
		t.Fatal(err)
	}

	assertDryRunNoChanges(t, func() error { return core.WriteStateSection("gui_state", map[string]any{"port": 1}) })
	assertDryRunNoChanges(t, func() error { core.RemoveStateSection("dozzle_state"); return nil })
}

func TestDryRunInstanceCreateChangesNothing(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	compose := core.WorkPath("my-compose.yml")
	if err := os.WriteFile(compose, []byte("services:\n  eln:\n    image: eln:1\n    ports:\n      - \"4000:4000\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	details := &NewInstance{
		GivenName:     "gamma",
		Name:          "gamma-0a0b0c",
		AccessAddress: "http://localhost",
		Use:           compose,
	}
	assertDryRunNoChanges(t, func() error { return InstanceCreate(details) })
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "gamma")) {
		t.Error("a dry-run instance new left the instance in the in-memory config")
	}
}

// assertDryRunNoChanges is the harness for "this operation honours
// --dry-run". The caller prepares WorkDir/Conf (e.g. via
// coretest.ConfigBaselineFixture plus whatever instance files the op touches); the
// harness then enables cli_state.dry-run, snapshots the whole WorkDir tree,
// runs op, snapshots again and fails listing every created/modified/deleted
// path. allow lists path.Match patterns (relative to WorkDir, slash
// separated) that may change — only for documented-safe temp files. Dry-run
// is switched back off afterwards.
//
// Use it for every operation that claims dry-run support, and add a test
// whenever an operation is fixed to honour dry-run.
//
//	coretest.ConfigBaselineFixture(t)
//	assertDryRunNoChanges(t, func() error { return PersistAirgap(true) })
func assertDryRunNoChanges(t *testing.T, op func() error, allow ...string) {
	t.Helper()
	dryKey := core.JoinKey(core.StateWord, "dry-run")
	core.Conf.Set(dryKey, true)
	defer core.Conf.Set(dryKey, false)

	root := core.WorkDir
	before := coretest.SnapshotTree(t, root)
	if err := op(); err != nil {
		t.Errorf("operation under dry-run returned error: %v", err)
	}
	if changes := coretest.DiffTrees(before, coretest.SnapshotTree(t, root), allow); len(changes) > 0 {
		t.Errorf("dry-run changed %d path(s) under %s:", len(changes), root)
		for _, c := range changes {
			t.Errorf("  %s", c)
		}
	}
}

func TestDiffTrees(t *testing.T) {
	before := map[string]coretest.TreeEntry{
		"keep":      {Mode: 0644, Size: 1, Hash: "a"},
		"edit":      {Mode: 0644, Size: 1, Hash: "a"},
		"chmod":     {Mode: 0644, Size: 1, Hash: "a"},
		"gone":      {Mode: 0644, Size: 1, Hash: "a"},
		"tmp/x.tmp": {Mode: 0644, Size: 1, Hash: "a"},
	}
	after := map[string]coretest.TreeEntry{
		"keep":  {Mode: 0644, Size: 1, Hash: "a"},
		"edit":  {Mode: 0644, Size: 1, Hash: "b"},
		"chmod": {Mode: 0600, Size: 1, Hash: "a"},
		"new":   {Mode: 0644, Size: 1, Hash: "a"},
	}
	got := coretest.DiffTrees(before, after, []string{"tmp/*.tmp"})
	want := []string{"created:  new", "deleted:  gone", "modified: chmod", "modified: edit"}
	if len(got) != len(want) {
		t.Fatalf("DiffTrees = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("DiffTrees[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestDryRunNoChanges_ConfigWrites: WriteConfig returns before touching
// disk (not even its .lock file) under dry-run, so the pure config writers
// built on it must leave the tree untouched.
func TestDryRunNoChanges_ConfigWrites(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	assertDryRunNoChanges(t, func() error { return core.WriteConfig(false) })
	assertDryRunNoChanges(t, func() error { return core.PersistAirgap(true) })
	assertDryRunNoChanges(t, func() error { return InstanceSwitch("beta") })
}

// TestDryRunNoChanges_StructuredConfig: SetStructuredConfigValue/
// DeleteStructuredConfigKey persist only via WriteConfig and the pulled-in
// file write, both dry-run guarded, and read the eln image only outside a
// dry run, so setting or deleting a key on an instance with an existing
// spectra.yml must change nothing on disk.
//
// Uses SpectraConfigTestFixture (instance registered via Conf.Set) rather
// than coretest.ConfigBaselineFixture (instance loaded from file): with a file-loaded
// instance, the Conf.Set of instances.<name>.config.<kind> shadows the
// instance's other file keys in Viper, so GetInternalName fails with "No
// such instance" — a separate, known bug unrelated to dry-run.
func TestDryRunNoChanges_StructuredConfig(t *testing.T) {
	givenName := "configdry"
	coretest.SpectraConfigTestFixture(t, givenName, "configdry-123", "complat/chemotion:eln-4.0.2")
	// Seed a real spectra.yml so the import path is exercised too.
	if err := config.WriteInstanceConfig(givenName, "config/spectra.yml", "production:\n  :chemspectra:\n    :url: http://0.0.0.0:3007\n"); err != nil {
		t.Fatalf("failed to seed spectra.yml: %v", err)
	}

	assertDryRunNoChanges(t, func() error {
		_, err := config.SetStructuredConfigValue(givenName, "spectra", "chemspectra.url", "http://spectra:4000/", "")
		return err
	})
	assertDryRunNoChanges(t, func() error {
		_, err := config.DeleteStructuredConfigKey(givenName, "spectra", "chemspectra", "")
		return err
	})
	assertDryRunNoChanges(t, func() error {
		_, err := config.SetStructuredConfigValue(givenName, "indigo_service", "indigo_service_url", "http://custom-indigo/", "")
		return err
	})
}
