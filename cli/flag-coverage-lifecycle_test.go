package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// --force-retired lets a quiet `on` and `restart` turn a retired instance on;
// without it both refuse and start nothing.
func TestForceRetiredStartsARetiredInstance(t *testing.T) {
	for _, command := range []string{"on", "restart"} {
		t.Run(command, func(t *testing.T) {
			defer testSetup(t)()
			retire(t)
			testRunningState = false
			if _, err := runEncCLI(t, "--quiet", command); err == nil || !strings.Contains(err.Error(), "--force-retired") {
				t.Fatalf("without the flag: %v", err)
			}
			if testRunningState {
				t.Fatal("the retired instance was started without --force-retired")
			}
			if _, err := runEncCLI(t, "--quiet", command, "--force-retired"); err != nil {
				t.Fatal(err)
			}
			if !testRunningState {
				t.Error("--force-retired did not start the instance")
			}
		})
	}
}

// --with-backups deletes the instance's backups with it, only after the
// answer yes; without it they are moved aside. Quiet mode refuses it and
// removes nothing.
func TestInstanceRemoveWithBackups(t *testing.T) {
	setup := func(t *testing.T) (instanceDir string) {
		core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
		core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "port"), 4001)
		instanceDir = core.WorkPath(core.InstancesWord, "otherinst-56789")
		backups := filepath.Join(instanceDir, core.InstanceBackupFolder)
		if err := os.MkdirAll(backups, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(backups, "snapshot.tar"), []byte("data"), 0o600); err != nil {
			t.Fatal(err)
		}
		return instanceDir
	}
	keptFolders := func() []string {
		matches, _ := filepath.Glob(filepath.Join(core.WorkPath(core.InstancesWord), "otherinst-56789"+core.RemovedFolderInfix+"*"))
		return matches
	}

	t.Run("quiet refuses", func(t *testing.T) {
		defer testSetup(t)()
		dir := setup(t)
		_, err := runEncCLI(t, "--quiet", "instance", "maintain", "remove", "--name", "otherinst", "--force", "--with-backups")
		if err == nil || !strings.Contains(err.Error(), "--with-backups") {
			t.Fatalf("error %v", err)
		}
		if _, statErr := os.Stat(dir); statErr != nil {
			t.Error("the instance folder was touched")
		}
	})
	t.Run("asked and agreed: the backups go", func(t *testing.T) {
		defer testSetup(t)()
		setup(t)
		prompter = stubPrompter{confirmFn: func() bool { return true }, stringFn: func() string { return "otherinst" }}
		if _, err := runEncCLI(t, "instance", "maintain", "remove", "--name", "otherinst", "--force", "--with-backups"); err != nil {
			t.Fatal(err)
		}
		if got := keptFolders(); len(got) != 0 {
			t.Errorf("backups kept in %v despite --with-backups", got)
		}
	})
	t.Run("asked and refused: the backups are kept", func(t *testing.T) {
		defer testSetup(t)()
		setup(t)
		prompter = stubPrompter{confirmFn: func() bool { return false }, stringFn: func() string { return "otherinst" }}
		if _, err := runEncCLI(t, "instance", "maintain", "remove", "--name", "otherinst", "--force", "--with-backups"); err != nil {
			t.Fatal(err)
		}
		if got := keptFolders(); len(got) != 1 {
			t.Errorf("backups kept in %v, want one folder", got)
		}
	})
	t.Run("asked and agreed: the logins of a remote place stay, and the answer says so", func(t *testing.T) {
		defer testSetup(t)()
		setup(t)
		if err := core.UpdateInstanceCredentials("otherinst-56789", "test", func(c *core.InstanceCredentials) error {
			c.Places = map[string]core.CredentialsPlace{core.BackupKindArchive: {Location: "s3:https://s3.example.org/b/other"}}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		prompter = stubPrompter{confirmFn: func() bool { return true }, stringFn: func() string { return "otherinst" }}
		out, err := runEncCLI(t, "instance", "maintain", "remove", "--name", "otherinst", "--force", "--with-backups")
		if err != nil {
			t.Fatal(err)
		}
		c, _ := core.ReadCredentials()
		if len(c.Instances) != 1 {
			t.Fatalf("credentials = %+v", c.Instances)
		}
		for key := range c.Instances {
			if !strings.HasPrefix(key, "otherinst-56789"+core.RemovedFolderInfix) || !strings.Contains(out, "For the backups of otherinst that stay, the logins of the remote places") || !strings.Contains(out, key) {
				t.Errorf("key %q, output %q", key, out)
			}
		}
	})
}
