package engine

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

// removeBackupsFixture is a work folder with one instance, alpha
// (alpha-a1b2c3), whose backup/ and archive/ hold files when withFiles,
// and whose archive password is in chem_orc.yml. Docker answers nothing.
func removeBackupsFixture(t *testing.T, withFiles bool) string {
	t.Helper()
	origWorkDir, origConf, origCall, origExec, origNow := core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand, removeNow
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CallVirtualizerDir, core.ExecCommand, removeNow = origWorkDir, origConf, origCall, origExec, origNow
	})
	core.WorkDir = *pathlib.NewPath(t.TempDir())
	core.Conf = core.NewSafeViper()
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) { return nil, nil }
	removeNow = func() time.Time { return time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local) }
	cfg := core.WorkDir.Join(core.DefaultConfigFilepath).String()
	yml := "version: \"3.0\"\ncli_state:\n  selected: beta\n  version: 3.0.0\ninstances:\n  alpha:\n    name: alpha-a1b2c3\n    image: complat/chemotion:eln-4.0.2\n    port: 4000\n    accessaddress: http://localhost:4000\n    resticPassword: s3cr3t\n"
	if err := os.WriteFile(cfg, []byte(yml), 0600); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(cfg)
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	dir := core.WorkDir.Join(core.InstancesWord, "alpha-a1b2c3")
	for _, f := range []string{core.InstanceBackupFolder, core.InstanceArchiveFolder, "shared"} {
		if err := dir.Join(f).MkdirAll(); err != nil {
			t.Fatal(err)
		}
	}
	if withFiles {
		for _, f := range []string{core.InstanceBackupFolder + "/alpha-a1b2c3-4.0.2-20261201-020000.sql.gz", core.InstanceArchiveFolder + "/config"} {
			if err := dir.Join(f).WriteFile([]byte("x")); err != nil {
				t.Fatal(err)
			}
		}
	}
	return dir.String()
}

// A removed instance's backups are kept, moved aside with the archive's
// password; a second removal on the same second gets its own folder.
func TestRemoveInstance_KeepsBackupsAside(t *testing.T) {
	dir := removeBackupsFixture(t, true)
	if err := core.WorkDir.Join(core.InstancesWord, "alpha-a1b2c3"+core.RemovedFolderInfix+"20261207-100000").MkdirAll(); err != nil {
		t.Fatal(err)
	}
	keptIn, err := RemoveInstance("alpha", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := core.WorkDir.Join(core.InstancesWord, "alpha-a1b2c3"+core.RemovedFolderInfix+"20261207-100000-2").String(); keptIn != want {
		t.Errorf("kept in %q, want %q", keptIn, want)
	}
	if core.ExistingDir(dir) {
		t.Error("the instance folder is still there")
	}
	for _, f := range []string{core.InstanceBackupFolder + "/alpha-a1b2c3-4.0.2-20261201-020000.sql.gz", core.InstanceArchiveFolder + "/config"} {
		if !core.ExistingFile(filepath.Join(keptIn, f)) {
			t.Errorf("%s was not kept", f)
		}
	}
	pass, err := os.ReadFile(filepath.Join(keptIn, core.InstanceArchiveFolder, core.ResticPasswordFilename))
	if err != nil || strings.TrimSpace(string(pass)) != "s3cr3t" {
		t.Errorf("the archive's password went with the instance: %q, %v", pass, err)
	}
	if info, err := os.Stat(filepath.Join(keptIn, core.InstanceArchiveFolder, core.ResticPasswordFilename)); err == nil && info.Mode().Perm() != core.PrivateFileMode {
		t.Errorf("the password file has mode %o", info.Mode().Perm())
	}
}

// --with-backups deletes them; an instance without backups keeps nothing.
func TestRemoveInstance_WithBackupsAndWithout(t *testing.T) {
	for _, tc := range []struct {
		name               string
		files, withBackups bool
	}{{"with-backups", true, true}, {"no backups", false, false}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := removeBackupsFixture(t, tc.files)
			keptIn, err := RemoveInstance("alpha", false, tc.withBackups)
			if err != nil {
				t.Fatal(err)
			}
			if keptIn != "" {
				t.Errorf("kept the backups in %s", keptIn)
			}
			entries, _ := os.ReadDir(filepath.Dir(dir))
			if len(entries) != 0 {
				t.Errorf("instances/ holds %v", entries)
			}
		})
	}
}

// recordCompose records the compose calls of a removal; fail, when set,
// decides which of them fail.
func recordCompose(t *testing.T, fail func(args []string) error) *[]string {
	t.Helper()
	var calls []string
	core.CallVirtualizerDir = func(_ string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		if fail != nil {
			return fail(args)
		}
		return nil
	}
	return &calls
}

// When the backups can't be kept, no volume has been removed yet and the
// message says what state the instance is in.
func TestRemoveInstance_KeepFailureLeavesVolumes(t *testing.T) {
	dir := removeBackupsFixture(t, true)
	calls := recordCompose(t, nil)
	// an unreadable backup/ makes keeping them fail
	if err := os.RemoveAll(filepath.Join(dir, core.InstanceBackupFolder)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, core.InstanceBackupFolder), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := RemoveInstance("alpha", false, false)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, c := range *calls {
		if strings.Contains(c, "--volumes") {
			t.Errorf("volumes were removed before the backups were kept: %s", c)
		}
	}
	for _, want := range []string{"nothing was removed", "data and backups are all still there", "turn it on"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	if !core.ExistingDir(dir) {
		t.Error("the instance folder is gone")
	}
}

// A failing volume removal after the backups were moved says where they are.
func TestRemoveInstance_VolumeFailureNamesTheBackups(t *testing.T) {
	removeBackupsFixture(t, true)
	recordCompose(t, func(args []string) error {
		if strings.Contains(strings.Join(args, " "), "--volumes") {
			return core.ToError("volume busy")
		}
		return nil
	})
	keptIn, err := RemoveInstance("alpha", false, false)
	if err == nil || keptIn == "" || !strings.Contains(err.Error(), keptIn) {
		t.Fatalf("keptIn %q, err %v: the error must name the folder", keptIn, err)
	}
	if !core.ExistingFile(filepath.Join(keptIn, core.InstanceArchiveFolder, "config")) {
		t.Error("the backups were not kept")
	}
}

// The containers are stopped, not removed, before the backups are moved: the
// volumes without a name are removed only together with their containers.
func TestRemoveInstance_StopThenDownWithVolumes(t *testing.T) {
	for force, halt := range map[bool]string{false: "compose stop --timeout " + core.StopTimeoutSeconds, true: "compose kill"} {
		removeBackupsFixture(t, true)
		calls := recordCompose(t, nil)
		if _, err := RemoveInstance("alpha", force, false); err != nil {
			t.Fatal(err)
		}
		if want := halt + "|compose down --remove-orphans --volumes"; !strings.HasPrefix(strings.Join(*calls, "|"), want) || strings.Count(strings.Join(*calls, "|"), "compose down") != 1 {
			t.Errorf("force %v: calls %v, want %s", force, *calls, want)
		}
	}
}
