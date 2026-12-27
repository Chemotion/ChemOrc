package engine

import (
	"errors"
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
// AdvancedUninstall deleted the config file via WorkPath(Conf.ConfigFileUsed()),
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

	configPath := core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)
	if err := core.WriteFileDefault(configPath, []byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatalf("failed to write config file: %v", err)
	}
	core.Conf.SetConfigFile(configPath)

	AdvancedUninstall(false)

	if exists, _ := core.PathExists(configPath); exists {
		t.Errorf("AdvancedUninstall did not remove the configuration file at %s", configPath)
	}
}

// A clean uninstall is a promise: chemOrc's own services
// go down with their volumes and their folders are deleted, the networks it
// made for this installation are removed, and no lock file is left. Backups
// stay: they are the site's data.
func TestAdvancedUninstall_LeavesNothingOfChemOrcBehind(t *testing.T) {
	coretest.CoreTestFixture(t)
	configPath := core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)
	if err := core.WriteFileDefault(configPath, []byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath)
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	id := core.InstallationID()
	for _, f := range []string{"proxy/" + core.ComposeFilename, "dozzle/" + core.ComposeFilename, core.InstancesWord + "/x" + core.RemovedFolderInfix + "2026-12-07/" + core.InstanceBackupFolder + "/a.sql.gz", core.InstancesWord + "/leftover/compose.yml",
		core.SidecarLockPath(core.DefaultConfigFilepath), core.ConfigLockFilename, core.OpsLockFilename, core.DefaultConfigFilepath + ".lock", "chem_orc.lock", "chem_orc.ops.lock", core.CronFailuresFilename, core.ImageRecordFilename,
		core.ParcelDownloadPrefix + "1" + core.ParcelDownloadSuffix,
		core.LogFolder + "/" + core.LogFilename, core.LogFolder + "/" + core.LogFilename + ".1.gz", core.LogFolder + "/" + core.LogWarnFilename, core.LogFolder + "/" + core.LogLockFilename} {
		p := core.JoinPath(core.WorkDir, f)
		_ = core.MkdirAllDefault(filepath.Dir(p))
		if err := core.WriteFileDefault(p, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	coretest.SetArchivePassword(t, "x"+core.RemovedFolderInfix+"2026-12-07", "kept-archive-pass")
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
	for _, f := range []string{"proxy", "dozzle", core.SidecarLockPath(core.DefaultConfigFilepath), core.ConfigLockFilename, core.OpsLockFilename, core.DefaultConfigFilepath + ".lock", "chem_orc.lock", "chem_orc.ops.lock", core.DefaultConfigFilepath, core.CronFailuresFilename, core.ImageRecordFilename, core.LogFolder, core.ParcelDownloadPrefix + "1" + core.ParcelDownloadSuffix} {
		if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, f)); exists {
			t.Errorf("%s is left after the uninstall", f)
		}
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.InstancesWord, "x"+core.RemovedFolderInfix+"2026-12-07", core.InstanceBackupFolder, "a.sql.gz")); !exists {
		t.Error("the uninstall deleted a backup")
	}
	if coretest.ArchivePasswordOf(t, "x"+core.RemovedFolderInfix+"2026-12-07") != "kept-archive-pass" {
		t.Error("the uninstall deleted the credentials file: the kept backups can't be opened without it")
	}
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, core.InstancesWord, "leftover")); exists {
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
	configPath := core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)
	if err := core.WriteFileDefault(configPath, []byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath)
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	id := core.InstallationID()
	for _, f := range []string{fake.Folder + "/" + core.ComposeFilename, fake.Folder + "/settings.toml"} {
		p := core.JoinPath(core.WorkDir, f)
		_ = core.MkdirAllDefault(filepath.Dir(p))
		if err := core.WriteFileDefault(p, []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	coretest.SetArchivePassword(t, "x"+core.RemovedFolderInfix+"2026-12-07", "kept-archive-pass")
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
	if exists, _ := core.PathExists(fake.Dir()); exists {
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

	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))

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

// uninstallFixture is an installation with a proxy folder holding the proxy's
// compose file (with its settings, ssl the given type) and ssl/cert.pem and
// ssl/key.pem; Docker and the crontab are stubbed. It returns the commands
// the stubbed Docker was given.
func uninstallFixture(t *testing.T, sslType string) *[]string {
	t.Helper()
	coretest.CoreTestFixture(t)
	configPath := core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)
	if err := core.WriteFileDefault(configPath, []byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath)
	if _, err := CheckInstallation(InstallationAtStart); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		core.ComposeFilename: "name: x\nx-chemorc-settings:\n  type: nginx\n  ssl: " + sslType + "\nservices: {}\n",
		"ssl/cert.pem":       "CERT",
		"ssl/key.pem":        "KEY",
		"ssl/other.txt":      "NOT A CERTIFICATE",
		"nginx.conf":         "worker_processes 1;",
	} {
		p := core.JoinPath(core.WorkDir, "proxy", name)
		_ = core.MkdirAllDefault(filepath.Dir(p))
		if err := core.WriteFileDefault(p, []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	var calls []string
	origDir, origCall, origExec := core.CallVirtualizerDir, core.CallVirtualizer, core.ExecCommand
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.CallVirtualizer, core.ExecCommand = origDir, origCall, origExec
	})
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	core.CallVirtualizer = func([]string) error { return nil }
	core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		return nil, nil
	}
	t.Cleanup(core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil }))
	return &calls
}

// The proxy's own certificate and key (SSL type custom) are copied to a new
// folder of the work folder, and nothing else of the proxy; the proxy's folder
// is deleted.
func TestAdvancedUninstall_KeepsACustomCertificate(t *testing.T) {
	uninstallFixture(t, core.SSLCustom)
	AdvancedUninstall(false)
	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, "proxy")); exists {
		t.Error("the proxy's folder is left")
	}
	kept, _ := filepath.Glob(core.WorkPath(core.ProxyCertificatesFolderPrefix + "*"))
	if len(kept) != 1 {
		t.Fatalf("certificate folders: %v", kept)
	}
	entries, _ := os.ReadDir(kept[0])
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
		info, _ := e.Info()
		if info.Mode().Perm() != core.PrivateFileMode {
			t.Errorf("%s has mode %v", e.Name(), info.Mode().Perm())
		}
	}
	if strings.Join(names, ",") != "cert.pem,key.pem" {
		t.Errorf("kept files: %v", names)
	}
	if got, _ := os.ReadFile(filepath.Join(kept[0], "key.pem")); string(got) != "KEY" {
		t.Errorf("key.pem holds %q", got)
	}
}

// Let's Encrypt (and self-signed) certificates are not kept.
func TestAdvancedUninstall_DoesNotKeepOtherCertificates(t *testing.T) {
	for _, sslType := range []string{core.SSLLetsEncrypt, core.SSLSelfSigned, core.SSLNone} {
		uninstallFixture(t, sslType)
		AdvancedUninstall(false)
		if kept, _ := filepath.Glob(core.WorkPath(core.ProxyCertificatesFolderPrefix + "*")); len(kept) != 0 {
			t.Errorf("%s: kept %v", sslType, kept)
		}
		if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, "proxy")); exists {
			t.Errorf("%s: the proxy's folder is left", sslType)
		}
	}
}

// Files a container wrote as another user can't be deleted by the current
// user: the folder is handed to them through a short container, then deleted.
func TestAdvancedUninstall_RemovesRootOwnedFiles(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can delete anything: nothing to show")
	}
	calls := uninstallFixture(t, core.SSLNone)
	locked := core.WorkPath("proxy", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil { // a folder its files can't be unlinked from
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	exec := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "run" {
			_ = os.Chmod(locked, 0o755) // what the container's chown does for the user
		}
		return exec(stdin, name, args...)
	}

	AdvancedUninstall(false)

	if exists, _ := core.PathExists(core.JoinPath(core.WorkDir, "proxy")); exists {
		t.Error("the proxy's folder is left")
	}
	claimed := false
	for _, call := range *calls {
		if strings.HasPrefix(call, "run --rm ") && strings.Contains(call, " -v "+filepath.Join(core.WorkDir, "proxy")+":/claim "+core.ImageBusybox+" sh -c chown -Rh") {
			claimed = true
		}
	}
	if !claimed {
		t.Errorf("no container handed the folder over: %q", *calls)
	}
}

// An instance that cannot be removed stops the uninstall with an error
// (never a fatal exit) and leaves the configuration in place.
func TestAdvancedUninstall_FailedRemovalIsAnErrorAndKeepsTheConfig(t *testing.T) {
	configPath := coretest.ConfigBaselineFixture(t)
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()
	origCallDir := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = origCallDir }()
	core.CallVirtualizerDir = func(string, []string) error { return errors.New("docker is not answering") }

	err := AdvancedUninstall(false)
	if err == nil || !strings.Contains(err.Error(), "docker is not answering") {
		t.Fatalf("want the removal's error, got %v", err)
	}
	if _, errStat := os.Stat(configPath); errStat != nil {
		t.Errorf("the configuration went although an instance is still there: %v", errStat)
	}
}

// A read-only folder of an instance that is left (the removal of the
// instance itself failed to delete it) goes through the same claim as the
// services' folders.
func TestAdvancedUninstall_ClaimsAReadOnlyFolderInInstances(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can delete anything: nothing to show")
	}
	calls := uninstallFixture(t, core.SSLNone)
	locked := core.WorkPath(core.InstancesWord, "leftover", "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "log"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	exec := core.ExecCommand
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 0 && args[0] == "run" {
			_ = os.Chmod(locked, 0o755)
		}
		return exec(stdin, name, args...)
	}
	AdvancedUninstall(false)
	if exists, _ := core.PathExists(core.WorkPath(core.InstancesWord)); exists {
		t.Errorf("the instances folder is left")
	}
	if !slices.ContainsFunc(*calls, func(c string) bool {
		return strings.Contains(c, core.WorkPath(core.InstancesWord, "leftover")+":/claim")
	}) {
		t.Errorf("no container handed the folder over: %q", *calls)
	}
}

// The folder of the kept certificate is private, and one of the same second
// is not reused.
func TestAdvancedUninstall_CertificateFolderIsPrivateAndNew(t *testing.T) {
	uninstallFixture(t, core.SSLCustom)
	for range 2 {
		// two keeps in the same second land in two folders
		if !keepCustomCertificate() {
			t.Fatal("not kept")
		}
	}
	kept, _ := filepath.Glob(core.WorkPath(core.ProxyCertificatesFolderPrefix + "*"))
	if len(kept) != 2 {
		t.Fatalf("certificate folders: %v", kept)
	}
	for _, dir := range kept {
		if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != core.PrivateFolderMode {
			t.Errorf("%s: %v %v", dir, info, err)
		}
	}
}

// A dry run says what it would do to the services and the certificate too.
func TestAdvancedUninstall_DryRunListsServicesAndCertificate(t *testing.T) {
	uninstallFixture(t, core.SSLCustom)
	buf, _ := coretest.CaptureLog(t)
	core.RunDry(func() { _ = AdvancedUninstall(false) })
	all := buf.String()
	if !strings.Contains(all, "proxy") || !strings.Contains(all, core.ProxyCertificatesFolderPrefix) {
		t.Errorf("the dry run says: %s", all)
	}
}

// A credentials file that holds nothing goes with the uninstall.
func TestAdvancedUninstall_DeletesAnEmptyCredentialsFile(t *testing.T) {
	coretest.CoreTestFixture(t)
	configPath := core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)
	if err := core.WriteFileDefault(configPath, []byte("cli_state:\n  version: 3.0.0\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(configPath)
	coretest.SetArchivePassword(t, "gone", "p")
	coretest.DropCredentials(t, "gone")
	if !core.ExistingFile(core.CredentialsPath()) {
		t.Fatal("no empty file to begin with")
	}
	defer core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })()
	AdvancedUninstall(false)
	if core.ExistingFile(core.CredentialsPath()) {
		t.Error("an empty credentials file was kept")
	}
}

// The alerts' secrets go with the installation: nothing is left to tell about.
// The file stays when it opens backups, else it goes.
func TestAdvancedUninstall_DropsTheSecretsOfTheAlerts(t *testing.T) {
	for _, backups := range []bool{true, false} {
		coretest.CoreTestFixture(t)
		configPath := core.JoinPath(core.WorkDir, core.DefaultConfigFilepath)
		if err := core.WriteFileDefault(configPath, []byte("cli_state:\n  version: 3.0.0\n")); err != nil {
			t.Fatal(err)
		}
		core.Conf.SetConfigFile(configPath)
		if backups {
			coretest.SetArchivePassword(t, "main", "p")
		}
		if err := core.UpdateCredentials("alerts", func(c *core.Credentials) error {
			c.Alerts = core.AlertCredentials{MailPassword: "mail-secret"}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		restore := core.SetCrontabMocksForTest(func() (string, error) { return "", nil }, func(string) error { return nil })
		AdvancedUninstall(false)
		restore()
		content, _ := os.ReadFile(core.CredentialsPath())
		if strings.Contains(string(content), "mail-secret") || (len(content) > 0) != backups {
			t.Errorf("with backups %v the file holds:\n%s", backups, content)
		}
	}
}
