package cli

import (
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// targetSetup makes a configuration with the instances named, none selected.
func targetSetup(t *testing.T, names ...string) {
	t.Helper()
	coretest.CoreTestFixture(t)
	for _, name := range names {
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-12345")
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "image"), "complat/chemotion:eln-4.0.2")
	}
}

// giveName sets --name of the command at path for one test.
func giveName(t *testing.T, path, name string) {
	t.Helper()
	flag := findCommand(t, path).Flags().Lookup("name")
	before, changed := flag.Value.String(), flag.Changed
	if err := flag.Value.Set(name); err != nil {
		t.Fatal(err)
	}
	flag.Changed = true
	t.Cleanup(func() {
		_ = flag.Value.Set(before)
		flag.Changed = changed
	})
}

func expectTarget(t *testing.T, path, want string) {
	t.Helper()
	got, err := targetInstance(findCommand(t, path))
	if err != nil || got != want {
		t.Errorf("%s acts on %q (%v), want %q", path, got, err, want)
	}
}

// -i sets the selection; --name goes before it.
func TestTargetInstanceFromSelectionAndName(t *testing.T) {
	targetSetup(t, "first", "second")
	core.CurrentInstance = "first"
	const path = "instance settings services list"
	expectTarget(t, path, "first")
	giveName(t, path, "second")
	expectTarget(t, path, "second")
	giveName(t, path, "absent")
	if _, err := targetInstance(findCommand(t, path)); err == nil || err.Error() != "instance absent does not exist" {
		t.Errorf("err = %v, want that absent does not exist", err)
	}
}

func TestTargetInstanceTakesTheOnlyInstance(t *testing.T) {
	targetSetup(t, "only")
	cmd := findCommand(t, "instance check status")
	if err := instanceCmd.PersistentPreRunE(cmd, nil); err != nil {
		t.Fatal(err)
	}
	expectTarget(t, "instance check status", "only")
}

func TestTargetInstanceNone(t *testing.T) {
	targetSetup(t, "first", "second")
	cmd := findCommand(t, "instance settings services list")
	if name := namedInstance(cmd); name != "" {
		t.Errorf("named %q without a selection", name)
	}
	if _, err := targetInstance(cmd); err == nil || err.Error() != "no instance specified" {
		t.Errorf("err = %v, want that none is specified", err)
	}
}

// --name of a command that makes an instance does not name the one acted on;
// a remote duplicate's --name is its source.
func TestTargetInstanceAndTheNameOfANewInstance(t *testing.T) {
	targetSetup(t, "first", "second")
	core.CurrentInstance = "first"
	for _, path := range []string{"instance new fresh", "instance new from-backup", "instance new duplicate local", "system maintain parcel import"} {
		giveName(t, path, "newone")
		expectTarget(t, path, "first")
	}
	giveName(t, "instance new duplicate remote", "second")
	expectTarget(t, "instance new duplicate remote", "second")
}
