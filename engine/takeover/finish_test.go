package takeover

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
)

// A folder taken over from chemCLI works as if chemOrc had made it, from the
// first command on: once its configuration is loaded, FinishTakeover writes
// each instance's compose.orc.yml as chemOrc writes it for its own. Then the
// image's backup writes into the instance's backup folder, where the
// takeover moved chemCLI's backups and where snapshots look (it was still
// chemCLI's shared/backup, so the first snapshot, also the one before the
// upgrade of an ELN older than 4, found no dump), and no later command has
// anything left to change in the file.
func TestFinishTakeoverWritesChemOrcsComposeFile(t *testing.T) {
	dir := takeoverFolder(t)
	stubChemCLIDocker(t)
	fixedTakeoverClock(t)
	if _, err := takeOverFixture(t); err != nil {
		t.Fatal(err)
	}
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(filepath.Join(dir, core.DefaultConfigFilepath))
	if err := core.Conf.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	FinishTakeover()
	for given, internal := range map[string]string{"main": fixtureMain, "legacy": fixtureLegacy, "proxied": fixtureProxied} {
		instance := filepath.Join(dir, core.InstancesWord, internal)
		if got := backup.GetBackupMountPath(instance); got != core.BackupMountSource {
			t.Errorf("%s: the eln service mounts %s at %s, want %s", given, got, core.BackupMountTarget, core.BackupMountSource)
		}
		orc := filepath.Join(instance, core.OrcComposeFilename)
		before, _ := os.ReadFile(orc)
		inst, err := core.GetInstance(given)
		if err != nil {
			t.Fatal(err)
		}
		if err := compose.WriteOverrideCompose(given, map[string]string{"name": internal, "accessAddress": inst.AccessAddress}); err != nil {
			t.Fatal(err)
		}
		if after, _ := os.ReadFile(orc); string(after) != string(before) {
			t.Errorf("%s: the next command still changed %s:\n--- after the takeover\n%s\n--- after the next write\n%s", given, core.OrcComposeFilename, before, after)
		}
	}
}
