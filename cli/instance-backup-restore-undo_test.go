package cli

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A failed restore, through the command: the new instance
// can't be built (its image can't be pulled), and the undo must leave
// chem_orc.yml as it was. A real run reads chem_orc.yml from the file and
// Sets values over it; the old instance's retired name must not stay in the
// file beside its own, both pointing at one folder.
func TestRestoreUndoesAFailedBuild(t *testing.T) {
	t.Cleanup(testSetup(t))
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-4.0.2")
	_ = core.Conf.WriteConfig()
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		core.ComposeFilename:      "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n    ports:\n      - \"4000:4000\"\n",
		core.OrcComposeFilename:   "services:\n  eln:\n    environment:\n      - PUBLIC_URL=http://localhost:4000\n",
		core.AdminComposeFilename: "",
	} {
		if err := core.WriteFileDefault(core.JoinPath(dir, name), []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := runCLI(t, "-q", "instance", "backup", "snapshot"); err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if err := runCLI(t, "-q", "instance", "backup", "schedule", "--snapshot", "daily"); err != nil {
		t.Fatalf("schedule: %v", err)
	}
	cronBefore, _ := core.ReadCrontab()
	cfgBefore, err := os.ReadFile(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	setsBefore, _ := os.ReadDir(core.JoinPath(dir, core.InstanceBackupFolder))
	// the restore runs as a new process would: chem_orc.yml read from the
	// file, nothing Set yet (testSetup's values are Set, which hid the bug)
	if err := core.Conf.Reload(); err != nil {
		t.Fatal(err)
	}

	callDir := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(d string, args []string) error {
		if strings.Contains(strings.Join(args, " "), "up --no-start") && !strings.HasSuffix(d, "testinst-12345") {
			return errors.New("docker compose up failed: manifest unknown")
		}
		return callDir(d, args)
	}
	err = runCLI(t, "-q", "instance", "backup", "restore", "-n", "testinst", "--type", "snapshot",
		"--take-name", "--move-backups", "--move-schedules", "--keep-retired")
	core.CallVirtualizerDir = callDir
	if err == nil || !strings.Contains(err.Error(), "everything was put back") {
		t.Fatalf("restore: err = %v, want the undone failure", err)
	}

	if cfgAfter, _ := os.ReadFile(core.Conf.ConfigFileUsed()); string(cfgAfter) != string(cfgBefore) {
		t.Errorf("chem_orc.yml after the undo:\n%s\nwas\n%s", cfgAfter, cfgBefore)
	}
	if cronAfter, _ := core.ReadCrontab(); cronAfter != cronBefore {
		t.Errorf("crontab after the undo:\n%s\nwas\n%s", cronAfter, cronBefore)
	}
	setsAfter, _ := os.ReadDir(core.JoinPath(dir, core.InstanceBackupFolder))
	if len(setsAfter) != len(setsBefore) {
		t.Errorf("backup folder: %d files, was %d", len(setsAfter), len(setsBefore))
	}
	entries, _ := os.ReadDir(core.WorkPath(core.InstancesWord))
	for _, e := range entries {
		if e.Name() != "testinst-12345" {
			t.Errorf("left in instances/: %s", e.Name())
		}
	}
}
