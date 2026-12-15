package engine

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/chigopher/pathlib"
)

// While an instance is being made it is in the in-memory config (the steps
// need it) but is marked as being created, so a list or a switch from the
// dashboard doesn't take it for an instance; a failed creation clears the
// mark with the instance.
func TestInstanceCreateMarksTheInstanceWhileItIsMade(t *testing.T) {
	origWorkDir, origConf, origCall, origCurrent := core.WorkDir, core.Conf, core.CallVirtualizerDir, core.CurrentInstance
	t.Cleanup(func() {
		core.WorkDir, core.Conf, core.CallVirtualizerDir, core.CurrentInstance = origWorkDir, origConf, origCall, origCurrent
	})
	core.WorkDir = *pathlib.NewPath(t.TempDir())
	core.Conf = core.NewSafeViper()
	core.CurrentInstance = ""
	var duringUp, inConfigDuringUp bool
	core.CallVirtualizerDir = func(_ string, args []string) error {
		if len(args) > 1 && args[1] == "up" {
			duringUp = core.InstanceCreating("beta")
			inConfigDuringUp = contains(core.AllInstances(), "beta")
			return coretest.ErrStubFailed
		}
		return nil
	}
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(_ io.Reader, _ string, _ ...string) ([]byte, error) {
		return []byte("Error: No such volume"), errors.New("exit status 1")
	}
	compose := core.WorkDir.Join("my-compose.yml").String()
	if err := os.WriteFile(compose, []byte("services:\n  eln:\n    image: eln:4\n    ports:\n      - \"4000:4000\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	err := InstanceCreate(map[string]string{"givenName": "beta", "name": "beta-d4e5f6", "accessAddress": "http://localhost", "use": compose})
	if err == nil || !strings.Contains(err.Error(), "up") {
		t.Fatalf("InstanceCreate = %v, want the compose up failure", err)
	}
	if !duringUp || !inConfigDuringUp {
		t.Errorf("during the create: marked %v, in the config %v; want both", duringUp, inConfigDuringUp)
	}
	if core.InstanceCreating("beta") {
		t.Error("the mark stayed after the failed creation")
	}
	if names := core.SettledInstances(); len(names) != 0 {
		t.Errorf("instances after the failed creation = %v", names)
	}
}

// The settled instances leave out one that is being created.
func TestSettledInstancesLeaveOutOneBeingCreated(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "half", "name"), "half-1")
	if !contains(core.AllInstances(), "half") {
		t.Fatalf("setup: %v", core.AllInstances())
	}
	done := core.MarkInstanceCreating("half")
	if contains(core.SettledInstances(), "half") || !contains(core.AllInstances(), "half") {
		t.Error("an instance being created is listed as settled, or dropped from the config")
	}
	done()
	if !contains(core.SettledInstances(), "half") {
		t.Error("the instance is not settled again once the mark is gone")
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
