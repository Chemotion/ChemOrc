package engine

import (
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/rs/zerolog"
)

// TestAdvancedUninstall_RemovesConfigFile is a regression test for a real bug:
// AdvancedUninstall deleted the config file via WorkDir.Join(Conf.ConfigFileUsed()),
// but ConfigFileUsed() already returns an absolute path — Join just string-concats,
// so the computed path (e.g. "<tempdir>/home/user/.../chem_orc.yml") never existed,
// Remove() failed into a swallowed warning log, and the real config file survived
// uninstall. A later `chemOrc` run would then still find it and assume the
// (supposedly uninstalled) instances were present. Fixed by removing the file at
// Conf.ConfigFileUsed() directly rather than re-joining it under WorkDir.
func TestAdvancedUninstall_RemovesConfigFile(t *testing.T) {
	coretest.CoreTestFixture(t)
	// never the developer's own crontab: a non-empty one is rewritten
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()
	origZBoth := core.ZBoth
	defer func() {
		core.ZBoth = origZBoth
	}()

	core.ZBoth = zerolog.New(os.Stderr).With().Timestamp().Logger()

	configPath := core.WorkDir.Join(core.DefaultConfigFilepath)
	if err := configPath.WriteFile([]byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}
	core.Conf.SetConfigFile(configPath.String())

	AdvancedUninstall(false)

	if exists, _ := configPath.Exists(); exists {
		t.Errorf("AdvancedUninstall did not remove the configuration file at %s", configPath.String())
	}
}

// A clean uninstall is a promise: chemOrc's own services
// go down with their volumes and their folders are deleted, the networks it
// made for this installation are removed, and no lock file is left. Backups
// stay: they are the site's data.
func TestAdvancedUninstall_LeavesNothingOfChemOrcBehind(t *testing.T) {
	coretest.CoreTestFixture(t)
	configPath := core.WorkDir.Join(core.DefaultConfigFilepath)
	if err := configPath.WriteFile([]byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath.String())
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	id := core.InstallationID()
	for _, f := range []string{"proxy/" + core.ComposeFilename, "dozzle/" + core.ComposeFilename, core.InstancesWord + "/x" + core.RemovedFolderInfix + "2026-12-07/" + core.InstanceBackupFolder + "/a.sql.gz", core.InstancesWord + "/leftover/compose.yml",
		core.SidecarLockPath(core.DefaultConfigFilepath), core.ConfigLockFilename, core.OpsLockFilename, core.DefaultConfigFilepath + ".lock", "chem_orc.lock", "chem_orc.ops.lock", core.CronFailuresFilename, core.ImageRecordFilename,
		core.BackupKeysFolder + "/main-1.abc" + core.BackupKeyFileSuffix} {
		p := core.WorkDir.Join(f)
		_ = p.Parent().MkdirAll()
		if err := p.WriteFile([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	var downs, removed []string
	origDir, origCall, origExec := core.CallVirtualizerDir, core.CallVirtualizer, core.ExecCommand
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.CallVirtualizer, core.ExecCommand = origDir, origCall, origExec
	})
	core.CallVirtualizerDir = func(dir string, args []string) error {
		downs = append(downs, filepath.Base(dir)+": "+strings.Join(args, " "))
		return nil
	}
	core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "network ls -q --filter label="+core.InstallationLabel+"="+id {
			return []byte("net1\nnet2\n"), nil
		}
		return nil, nil
	}
	core.CallVirtualizer = func(args []string) error {
		removed = append(removed, strings.Join(args, " "))
		return nil
	}
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()

	AdvancedUninstall(true)

	if got := strings.Join(downs, "; "); got != "proxy: compose down --volumes --remove-orphans --timeout "+core.StopTimeoutSeconds+"; dozzle: compose down --volumes --remove-orphans --timeout "+core.StopTimeoutSeconds {
		t.Errorf("services taken down: %s", got)
	}
	if got := strings.Join(removed, "; "); got != "network rm net1; network rm net2" {
		t.Errorf("networks removed: %s", got)
	}
	for _, f := range []string{"proxy", "dozzle", core.SidecarLockPath(core.DefaultConfigFilepath), core.ConfigLockFilename, core.OpsLockFilename, core.DefaultConfigFilepath + ".lock", "chem_orc.lock", "chem_orc.ops.lock", core.DefaultConfigFilepath, core.CronFailuresFilename, core.ImageRecordFilename} {
		if exists, _ := core.WorkDir.Join(f).Exists(); exists {
			t.Errorf("%s is left after the uninstall", f)
		}
	}
	if exists, _ := core.WorkDir.Join(core.InstancesWord, "x"+core.RemovedFolderInfix+"2026-12-07", core.InstanceBackupFolder, "a.sql.gz").Exists(); !exists {
		t.Error("the uninstall deleted a backup")
	}
	if exists, _ := core.WorkDir.Join(core.BackupKeysFolder, "main-1.abc"+core.BackupKeyFileSuffix).Exists(); !exists {
		t.Error("the uninstall deleted a backup key: the kept backups can't be opened without it")
	}
	if exists, _ := core.WorkDir.Join(core.InstancesWord, "leftover").Exists(); exists {
		t.Error("the uninstall left more than the backups in instances/")
	}
}

// The uninstall promise covers every companion of the registry: a third
// entry is taken down and its folder deleted like the proxy and Dozzle, and
// its containers, volumes and networks this installation labelled are
// removed by label, another installation's never.
func TestAdvancedUninstall_CoversEveryCompanion(t *testing.T) {
	coretest.CoreTestFixture(t)
	fake := coretest.FakeCompanion(t)
	configPath := core.WorkDir.Join(core.DefaultConfigFilepath)
	if err := configPath.WriteFile([]byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath.String())
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	id := core.InstallationID()
	for _, f := range []string{fake.Folder + "/" + core.ComposeFilename, fake.Folder + "/settings.toml"} {
		p := core.WorkDir.Join(f)
		_ = p.Parent().MkdirAll()
		if err := p.WriteFile([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	var downs, removed []string
	origDir, origCall, origExec := core.CallVirtualizerDir, core.CallVirtualizer, core.ExecCommand
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.CallVirtualizer, core.ExecCommand = origDir, origCall, origExec
	})
	core.CallVirtualizerDir = func(dir string, args []string) error {
		downs = append(downs, filepath.Base(dir))
		return nil
	}
	ours := " --filter label=" + core.ComponentLabel + "=" + fake.Component + " --filter label=" + core.InstallationLabel + "=" + id
	core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		switch strings.Join(args, " ") {
		case "ps -a -q" + ours:
			return []byte("c1\n"), nil
		case "volume ls -q" + ours:
			return []byte("v1\n"), nil
		case "network ls -q" + ours:
			return []byte("n1\n"), nil
		}
		return nil, nil
	}
	core.CallVirtualizer = func(args []string) error {
		removed = append(removed, strings.Join(args, " "))
		return nil
	}
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()

	AdvancedUninstall(false)

	if !slices.Contains(downs, fake.Folder) {
		t.Errorf("the third companion was not taken down: %v", downs)
	}
	if exists, _ := fake.Dir().Exists(); exists {
		t.Error("the third companion's folder is left")
	}
	if got := strings.Join(removed, "; "); got != "rm -f c1; volume rm v1; network rm n1" {
		t.Errorf("leftovers removed: %s", got)
	}
}

// didFatal reports whether f triggered a engine logFatal (which now panics a
// *fatalError instead of calling os.Exit). Non-fatal panics are re-raised.
func didFatal(f func()) (fatal bool) {
	defer func() {
		if r := recover(); r != nil {
			if core.FatalToError(r) != nil {
				fatal = true
			} else {
				panic(r)
			}
		}
	}()
	f()
	return
}

func TestAdvancedUninstall_Safety(t *testing.T) {
	coretest.CoreTestFixture(t)
	origCurrentInstance := core.CurrentInstance

	defer func() {
		core.CurrentInstance = origCurrentInstance
	}()

	core.Conf.SetConfigFile(core.WorkDir.Join(core.DefaultConfigFilepath).String())

	// Write mock configuration with instances but no CurrentInstance selected
	core.Conf.Set("version", "3.0")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	if err := core.WriteConfig(true); err != nil {
		t.Fatalf("failed to write config: %v", err)
	}

	core.CurrentInstance = "" // no active instance selected

	// The point of this test is that AdvancedUninstall must not panic with an
	// index-out-of-range when no instance is selected. A controlled engine fatal
	// (e.g. docker unavailable under test) is acceptable and recovered here.
	defer func() {
		if r := recover(); r != nil && core.FatalToError(r) == nil {
			t.Errorf("AdvancedUninstall panicked unexpectedly: %v", r)
		}
	}()
	AdvancedUninstall(false)
}

// stubResult turns a stub's pass/fail decision into the seam's result.
func stubResult(ok bool) error {
	if ok {
		return nil
	}
	return coretest.ErrStubFailed
}
