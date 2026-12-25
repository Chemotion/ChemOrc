package core

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The copy of the installation's key in a snapshot set, and the one of the
// work folder, are secret files like the credentials.
func TestCopiesOfTheInstallationKeyAreSecretFiles(t *testing.T) {
	for _, path := range []string{
		"instances/a/backup/a-4.0.2-20261225-120000" + SnapshotInstallationSuffix,
		"instances/a/backup/A-4.0.2-20261225-120000" + strings.ToUpper(SnapshotInstallationSuffix),
		"instances/a/" + InstallationFilename,
	} {
		if !IsSecretFile(path) {
			t.Errorf("%s holds the installation's private key", path)
		}
		if workspaceShapeAllowed(path, nil) {
			t.Errorf("%s may be read in the file explorer", path)
		}
	}
}

// A write that another goroutine makes while a dry run is going on leaves
// out what the dry run has set; a real change meanwhile outlives it.
func TestWriteDuringADryRunLeavesItsSettingsOut(t *testing.T) {
	coreTestFixture(t)
	path := WorkPath(DefaultConfigFilepath)
	if err := os.WriteFile(path, []byte("instances:\n  a:\n    port: 1\n    name: a-1\nother: old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	Conf.SetConfigFile(path)
	if err := Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	RunDry(func() {
		Conf.Set("instances.a.port", 2)
		Conf.Set("instances.b.port", 3)
		_ = Conf.Replace("other", nil)
		done := make(chan error)
		go func() { // not part of the dry run
			Conf.Set("instances.a.name", "a-2")
			Conf.Set("instances.a.port", 7)
			done <- Conf.WriteConfig()
		}()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	written, err := ReadYAML(path)
	if err != nil {
		t.Fatal(err)
	}
	for what, port := range map[string]int{"the file": written.GetInt("instances.a.port"), "memory": Conf.GetInt("instances.a.port")} {
		if port != 7 {
			t.Errorf("%s: port %d, want the real change 7", what, port)
		}
	}
	if written.IsSet("instances.b.port") || written.GetString("other") != "old" || written.GetString("instances.a.name") != "a-2" {
		content, _ := os.ReadFile(path)
		t.Errorf("the dry run is in the file:\n%s", content)
	}
	if Conf.GetString("other") != "old" || Conf.GetInt("instances.b.port") != 0 || Conf.GetString("instances.a.name") != "a-2" {
		t.Error("the dry run is still in memory, or undid a real change")
	}
	if len(Conf.dry) != 0 {
		t.Errorf("%d settings of the dry run are kept", len(Conf.dry))
	}
}

// A failed change of a dry run writes no file back.
func TestFailedDryRunLeavesFilesAlone(t *testing.T) {
	coreTestFixture(t)
	path := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(path, []byte("one"), 0o600); err != nil {
		t.Fatal(err)
	}
	RunDry(func() {
		_ = UpdateConfig(func(c *ConfigChange) error {
			if err := c.KeepFile(path); err != nil {
				t.Error(err)
			}
			if err := os.WriteFile(path, []byte("somebody else's"), 0o600); err != nil {
				t.Error(err)
			}
			return os.ErrInvalid
		})
	})
	if got, _ := os.ReadFile(path); string(got) != "somebody else's" {
		t.Errorf("the file holds %q", got)
	}
}

// The end of another block is not the end of one that has none.
func TestDropCronBlocksLeavesAnUnterminatedBlockAlone(t *testing.T) {
	content := strings.Join([]string{
		"# BEGIN CHEMORC a", "0 1 * * * cd '/work' && ./chemOrc x", // its end is missing
		"5 5 * * * /home/me/my-own-job",
		"# BEGIN CHEMORC b", "0 2 * * * cd '/work' && ./chemOrc y", "# END CHEMORC b", ""}, "\n")
	got, removed := dropCronBlocksRunningIn(content, "/work")
	if removed != 1 || !strings.Contains(got, "my-own-job") || !strings.Contains(got, "./chemOrc x") || strings.Contains(got, "./chemOrc y") {
		t.Errorf("removed %d:\n%s", removed, got)
	}
}

// Of two mounts on one point the later covers the earlier.
func TestMountFileSystemTakesTheCoveringMount(t *testing.T) {
	if got := mountFileSystem("/dev/sda1 /data ext4 rw 0 0\nserver:/x /data nfs4 rw 0 0\n", "/data/backups"); got != "nfs4" {
		t.Errorf("got %q, want nfs4", got)
	}
}

func TestLogLinesHoldNoURLPassword(t *testing.T) {
	coreTestFixture(t)
	for _, text := range []string{withoutSecretText(ToError("get https://me:hunter2@example.org/x failed")).Error(), RedactSecrets("https://me:hunter2@example.org/x")} {
		if strings.Contains(text, "hunter2") {
			t.Errorf("a password is logged: %s", text)
		}
	}
	if withoutSecretText(os.ErrInvalid) != os.ErrInvalid || withoutSecretText(nil) != nil {
		t.Error("an error without a secret must stay itself")
	}
}
