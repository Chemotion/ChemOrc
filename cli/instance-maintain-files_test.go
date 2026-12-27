package cli

import (
	"errors"
	"strings"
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

// TestInstanceFilesCLI exercises `instance maintain files in`/`out`
// end-to-end through the real command tree (rootCmd), proving the "files"
// command dispatches to its "in"/"out" subcommands. core.CallVirtualizer
// is stubbed by testSetup to just return true, so this doesn't touch Docker —
// it only verifies positional-arg resolution, the --name flag, and the
// success messages that engine.CopyIntoInstance/CopyOutInstance's callers emit.
func TestInstanceFilesCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// 1. Bare `instance maintain files` (no subcommand) must not crash. In quiet mode
	// runMenu refuses outright with a usage hint instead of prompting, which
	// is the established convention for every other bare parent command in
	// this tree (e.g. `system plugins dozzle`, `manage services`). Run this before
	// any non-quiet invocation in this test: core.WriteConfig's quiet/debug
	// preserve-restore round trip (triggered from root's PersistentPreRunE
	// via AutoCheckUpdate) only round-trips through the live --quiet flag
	// correctly the first time a fresh test's Viper has no cached override
	// for that key yet — once a non-quiet call has run and restored an
	// explicit `false`, Viper's Set()-based override permanently shadows the
	// flag on every later Get, by design (see core.WriteConfig).
	err := func() error {
		rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "files"})
		return rootCmd.Execute()
	}()
	if err == nil {
		t.Errorf("expected bare `instance maintain files` in quiet mode to error out with a usage hint, got nil error")
	} else if !strings.Contains(err.Error(), "requires a subcommand in quiet mode") {
		t.Errorf("expected a usage-hint error for bare `instance maintain files`, got: %v", err)
	}

	// 2. `instance maintain files in` with positional args and --name.
	outIn := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "files", "in", "/host/src/file.txt", "data/file.txt", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance maintain files in failed: %v", err)
		}
	})
	if !strings.Contains(outIn, "Successfully copied /host/src/file.txt to data/file.txt inside instance testinst") {
		t.Errorf("instance maintain files in: unexpected output: %s", outIn)
	}

	// 3. `instance maintain files out` with positional args and --name.
	outOut := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "files", "out", "data/file.txt", "/host/dest/file.txt", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance maintain files out failed: %v", err)
		}
	})
	if !strings.Contains(outOut, "Successfully copied data/file.txt from instance testinst to /host/dest/file.txt") {
		t.Errorf("instance maintain files out: unexpected output: %s", outOut)
	}
}
