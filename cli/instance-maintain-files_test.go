package cli

import (
	"errors"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// -i names the instance to copy into or out of, so quiet mode needs no --name.
func TestInstanceFilesTakeTheSelectedInstanceFlag(t *testing.T) {
	t.Cleanup(testSetup(t))
	t.Cleanup(func() { resetCommandFlagsRecursively(rootCmd) })
	for _, args := range [][]string{{"in", "/host/src/file.txt", "data/file.txt"}, {"out", "data/file.txt", "/host/file.txt"}} {
		if err := runCLI(t, append([]string{"-q", "-i", "testinst", "instance", "maintain", "files"}, args...)...); err != nil {
			t.Errorf("files %s with -i: %v", args[0], err)
		}
		resetCommandFlagsRecursively(rootCmd)
	}
}

// The instance named at the prompt is held to the ELN minimum like one named
// on the command line.
func TestInstanceFilesGuardThePickedInstance(t *testing.T) {
	t.Cleanup(testSetup(t))
	core.Conf.Set(core.JoinKey(core.InstancesWord, "oldinst", "name"), "oldinst-12345")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "oldinst", "image"), "complat/chemotion:eln-3.1.5")
	prompter = stubPrompter{stringFn: func() string { return "oldinst" }}
	for _, args := range [][]string{{"in", "/host/src/file.txt", "data/file.txt"}, {"out", "data/file.txt", "/host/file.txt"}} {
		err := runCLI(t, append([]string{"instance", "maintain", "files"}, args...)...)
		if !errors.Is(err, core.ErrELNBelowMinimum) {
			t.Errorf("files %s into a picked ELN 3.1.5 instance: err = %v, want a refusal", args[0], err)
		}
	}
}
