package engine

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

// stopAtPull makes every download end as cancelled, and records the rest.
func stopAtPull(t *testing.T) (calls *[]string) {
	t.Helper()
	calls = &[]string{}
	origDir, origCall, origImages, origExec := core.CallVirtualizerDir, core.CallVirtualizer, core.ComposeImages, core.ExecCommand
	t.Cleanup(func() {
		core.CallVirtualizerDir, core.CallVirtualizer, core.ComposeImages, core.ExecCommand = origDir, origCall, origImages, origExec
	})
	core.ComposeImages = func(string) ([]string, error) { return []string{"not-here:1"}, nil }
	core.CallVirtualizerDir = func(_ string, args []string) error {
		joined := strings.Join(args, " ")
		*calls = append(*calls, joined)
		if strings.Contains(joined, "pull") {
			return core.ErrPullCancelled
		}
		return nil
	}
	core.CallVirtualizer = func(args []string) error { return core.CallVirtualizerDir("", args) }
	return calls
}

func TestCancelledPullCreatesNoInstance(t *testing.T) {
	origWorkDir, origConf, origCurrent := core.WorkDir, core.Conf, core.CurrentInstance
	t.Cleanup(func() { core.WorkDir, core.Conf, core.CurrentInstance = origWorkDir, origConf, origCurrent })
	core.WorkDir = *pathlib.NewPath(t.TempDir())
	core.Conf = core.NewSafeViper()
	calls := stopAtPull(t)
	core.ExecCommand = noDocker
	compose := core.WorkDir.Join("my-compose.yml").String()
	if err := os.WriteFile(compose, []byte("services:\n  eln:\n    image: eln:4\n    ports:\n      - \"4000:4000\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := InstanceCreate(map[string]string{"givenName": "beta", "name": "beta-d4e5f6", "accessAddress": "http://localhost", "use": compose})
	if !errors.Is(err, core.ErrPullCancelled) {
		t.Fatalf("%v", err)
	}
	if len(*calls) != 1 {
		t.Errorf("it went on after the cancel: %q", *calls)
	}
	if core.Conf.IsSet("instances.beta") {
		t.Error("the instance is in the configuration")
	}
	if exists, _ := core.WorkDir.Join(core.InstancesWord, "beta-d4e5f6").Exists(); exists {
		t.Error("its folder is left")
	}
}

func TestCancelledPullUpgradesNothing(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	shutDown := core.ExecCommand
	calls := stopAtPull(t)
	core.ExecCommand = shutDown
	before, _ := os.ReadDir(core.WorkDir.String())
	var err error
	func() {
		defer func() { err = core.FatalToError(recover()) }()
		err = InstanceUpgrade(fx.givenName, fx.newComposeSource.String(), true)
	}()
	if !errors.Is(err, core.ErrPullCancelled) {
		t.Fatalf("%v", err)
	}
	if len(*calls) != 1 {
		t.Errorf("it went on after the cancel: %q", *calls)
	}
	if body, _ := fx.instanceDir.Join(core.ComposeFilename).ReadFile(); string(body) != fx.oldComposeBody {
		t.Errorf("the compose file changed:\n%s", body)
	}
	if after, _ := os.ReadDir(core.WorkDir.String()); len(after) != len(before) {
		t.Errorf("a file is left: %v", after)
	}
}

func noDocker(io.Reader, string, ...string) ([]byte, error) {
	return nil, errors.New("no Docker in tests")
}
