package engine

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// A compose file with an eln image below ELN 4 creates no instance: nothing
// is written, no container made.
func TestInstanceCreateRefusesBelowMinimum(t *testing.T) {
	origCallVirtualizerDir := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = origCallVirtualizerDir })
	workDir := instanceNewExtraTestSetup(t)
	core.CallVirtualizerDir = func(dir string, args []string) error {
		t.Fatalf("docker must not be called for a refused ELN, got %v", args)
		return nil
	}
	composePath := filepath.Join(t.TempDir(), "old-compose.yml")
	if err := core.WriteFileDefault(composePath, []byte("services:\n  eln:\n    image: complat/chemotion:eln-3.1.5\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatal(err)
	}
	err := InstanceCreate(map[string]string{"givenName": "old", "name": "old-abc12", "accessAddress": "http://localhost", "use": composePath})
	if !errors.Is(err, core.ErrELNBelowMinimum) || !strings.Contains(err.Error(), "3.1.5") {
		t.Fatalf("InstanceCreate = %v, want a refusal of ELN 3.1.5", err)
	}
	if exists, _ := core.PathExists(core.JoinPath(workDir, core.InstancesWord, "old-abc12")); exists {
		t.Error("an instance folder was made for a refused ELN")
	}
	if core.Conf.IsSet(core.JoinKey(core.InstancesWord, "old")) {
		t.Error("the refused instance is in the configuration")
	}
}

// An upgrade to an ELN below 4 is refused before anything is pulled or
// changed; the old compose file stays.
func TestInstanceUpgradeRefusesTargetBelowMinimum(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	if err := core.WriteFileDefault(fx.newComposeSource, []byte("services:\n  eln:\n    image: complat/chemotion:eln-3.1.5\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatal(err)
	}
	pulls := 0
	core.CallVirtualizer = func(args []string) error {
		if strings.Contains(strings.Join(args, " "), "pull") {
			pulls++
		}
		return nil
	}
	err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true)
	if !errors.Is(err, core.ErrELNBelowMinimum) {
		t.Fatalf("InstanceUpgrade = %v, want a refusal", err)
	}
	if pulls != 0 {
		t.Errorf("%d pull(s) for a refused upgrade", pulls)
	}
	if _, found := upgradeTestFindBackupCompose(t, fx.instanceDir); found {
		t.Error("the compose file was swapped for a refused upgrade")
	}
	if image := core.Conf.GetString(core.JoinKey(core.InstancesWord, fx.givenName, "image")); image != "org/chemotion:eln-4.0.0" {
		t.Errorf("image = %q after a refused upgrade", image)
	}
}
