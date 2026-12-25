package engine

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// leftHelper makes Docker know a helper container that never started and
// mounts volume, and returns the Docker commands in their order.
func leftHelper(t *testing.T, volume string) *[]string {
	t.Helper()
	var calls []string
	exec, dir := core.ExecCommand, core.CallVirtualizerDir
	t.Cleanup(func() { core.ExecCommand, core.CallVirtualizerDir = exec, dir })
	core.ExecCommand = func(in io.Reader, name string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		switch {
		case args[0] == "ps" && slices.Contains(args, "label="+core.ComponentLabel+"="+core.HelperComponent):
			return []byte("left1\t" + volume + "\n"), nil
		case args[0] == "volume" && args[1] == "rm":
			return []byte(args[len(args)-1] + "\n"), nil
		case args[0] == "rm" || args[0] == "network":
			return nil, nil
		}
		return exec(in, name, args...)
	}
	core.CallVirtualizerDir = func(folder string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		return dir(folder, args)
	}
	return &calls
}

// goesBefore fails unless the helper was removed before the volumes were.
func goesBefore(t *testing.T, calls []string, volumes string) {
	t.Helper()
	helper := slices.Index(calls, "rm left1")
	removal := slices.IndexFunc(calls, func(c string) bool { return strings.HasPrefix(c, volumes) })
	if helper < 0 || removal < 0 || helper > removal {
		t.Errorf("the helper left behind did not go before %q:\n  %s", volumes, strings.Join(calls, "\n  "))
	}
}

// A volume can't be removed while a helper container of an interrupted run
// mounts it, though that one never started.
func TestALeftoverHelperGoesBeforeAVolume(t *testing.T) {
	t.Run("reset", func(t *testing.T) {
		resetTestSetup(t, true, true)
		installThisInstallation(t)
		calls := leftHelper(t, "rst-1a2b3c_chemotion_app")
		if err := ResetInstance("rst"); err != nil {
			t.Fatal(err)
		}
		goesBefore(t, *calls, "volume rm rst-1a2b3c_chemotion_app")
	})
	t.Run("upgrade", func(t *testing.T) {
		fx, _ := upgradeSteps(t)
		installThisInstallation(t)
		calls := leftHelper(t, "upginst-123_chemotion_app")
		if err := InstanceUpgrade(fx.givenName, fx.newComposeSource, true); err != nil {
			t.Fatal(err)
		}
		goesBefore(t, *calls, "volume rm -f upginst-123_chemotion_app")
	})
	t.Run("remove", func(t *testing.T) {
		resetTestSetup(t, true, true)
		installThisInstallation(t)
		calls := leftHelper(t, "rst-1a2b3c_chemotion_db")
		if _, err := RemoveInstance("rst", false, true); err != nil {
			t.Log(err) // the folder's removal is not what this is about
		}
		goesBefore(t, *calls, "compose down --remove-orphans --volumes")
	})
	t.Run("uninstall", func(t *testing.T) {
		uninstallFixture(t, "none")
		calls := leftHelper(t, "chemorc-proxy_certs")
		AdvancedUninstall(false)
		goesBefore(t, *calls, "compose down --volumes")
	})
}
