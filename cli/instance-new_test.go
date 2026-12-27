package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// `instance new` needs no instance to exist (the rest of the instance
// branch does): the first instance is made with it.
func TestInstanceNewWithoutInstances(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { return false }} // no extra options, no start
	core.Conf.Set(core.InstancesWord, map[string]any{})
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "")
	core.CurrentInstance = ""
	if n := len(core.AllInstances()); n != 0 {
		t.Fatalf("setup: %d instances left", n)
	}
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "fresh", "--name", "first", "--address", "http://localhost:4004"})
		err = rootCmd.Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	if err != nil || !strings.Contains(output, "Successfully created a new instance") {
		t.Errorf("instance new fresh with no instances: err = %v, output:\n%s", err, output)
	}
	if strings.Contains(output, "has no effect on") {
		t.Errorf("-i was called ineffective though not given:\n%s", output)
	}
}

func TestInstanceNew(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { return false }} // no extra options, no start

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "fresh", "--name", "newinst", "--address", "http://localhost:4002"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Successfully created a new instance") {
		t.Errorf("new failed, output: %s", output)
	}
}
