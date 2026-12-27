package cli

import (
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// TestInstanceNewQuietModeMissingName covers the quiet-mode error path for
// `instance new fresh` with no --name (the happy path, with
// --name/--address given, is covered elsewhere).
func TestInstanceNewQuietModeMissingName(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"--quiet", "instance", "new", "fresh"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for `instance new fresh` with no --name in quiet mode")
	} else if !strings.Contains(err.Error(), "quiet mode") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestInstanceRemoveOnlyInstance covers the "cannot delete the only
// instance" guard (cli/instance-maintain-remove.go) — testSetup's default fixture
// registers exactly one instance ("testinst"), matching this case exactly.
func TestInstanceRemoveOnlyInstance(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "remove", "--name", "testinst", "--force"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error removing the only instance")
	} else if !strings.Contains(err.Error(), "cannot delete the only instance") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestInstanceRemoveCurrentlySelected covers the "cannot delete the
// currently selected instance" guard.
func TestInstanceRemoveCurrentlySelected(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	_ = core.Conf.WriteConfig()

	// testinst is the default selected instance (see testSetup).
	rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "remove", "--name", "testinst", "--force"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error removing the currently selected instance")
	} else if !strings.Contains(err.Error(), "currently selected instance") || strings.Contains(err.Error(), " instance switch ") || !strings.Contains(err.Error(), " switch <name>`") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestInstanceRemoveRunningWithoutForceQuietMode covers the quiet-mode
// guard that requires --force to remove a running instance (the happy --force path is covered elsewhere).
func TestInstanceRemoveRunningWithoutForceQuietMode(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	_ = core.Conf.WriteConfig()
	testRunningState = true

	rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "remove", "--name", "otherinst"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error removing a running instance without --force in quiet mode")
	} else if !strings.Contains(err.Error(), "--force") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestInstanceFilesQuietModeMissingArgs confirms `instance maintain files in`/`out` fail fast with a clear error in quiet mode when required positional
// args (or --name) are missing, rather than hanging on an interactive
// prompt that never comes (resolveString/resolvePositionalOrPrompt already
// guard this — this test locks that in as a regression guard).
func TestInstanceFilesQuietModeMissingArgs(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// No --name, no positional args at all: --name is resolved first.
	rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "files", "in"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for `instance maintain files in` with no --name in quiet mode")
	} else if !strings.Contains(err.Error(), "quiet mode") {
		t.Errorf("unexpected error: %v", err)
	}
	resetCommandFlagsRecursively(rootCmd)

	// --name given, only one of the two required positional args: the
	// second (destination) must error, not prompt/hang.
	rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "files", "in", "/host/src/file.txt", "--name", "testinst"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for `instance maintain files in` with only one positional arg in quiet mode")
	} else if !strings.Contains(err.Error(), "positional argument") {
		t.Errorf("unexpected error: %v", err)
	}
	resetCommandFlagsRecursively(rootCmd)

	rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "files", "out", "data/file.txt", "--name", "testinst"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for `instance maintain files out` with only one positional arg in quiet mode")
	} else if !strings.Contains(err.Error(), "positional argument") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestOnOffRestartWithSelectedInstanceFlag covers -i/--selected-instance
// targeting a non-default instance for on/off/restart — TestOnOffRestart
// (elsewhere in root_test.go) only ever exercises the default-selected
// instance.
func TestOnOffRestartWithSelectedInstanceFlag(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	_ = core.Conf.WriteConfig()

	origCurrentInstance := core.CurrentInstance
	defer func() { core.CurrentInstance = origCurrentInstance }()

	testRunningState = false
	rootCmd.SetArgs([]string{"-i", "otherinst", "on"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("`-i otherinst on` failed: %v", err)
	}
	if !testRunningState {
		t.Errorf("expected `-i otherinst on` to start the targeted instance")
	}

	rootCmd.SetArgs([]string{"-i", "otherinst", "off"})
	if err := rootCmd.Execute(); err != nil {
		t.Errorf("`-i otherinst off` failed: %v", err)
	}
	if testRunningState {
		t.Errorf("expected `-i otherinst off` to stop the targeted instance")
	}
}

// A quiet `instance remove` of an instance whose containers are gone (docker
// ps lists none) must not demand --force; a failed docker ps still does.
func TestInstanceRemoveWithoutContainersQuiet(t *testing.T) {
	for name, tc := range map[string]struct {
		psErr   error
		wantErr bool
	}{
		"no containers":   {nil, false},
		"docker ps fails": {errors.New("daemon down"), true},
	} {
		t.Run(name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
			core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "port"), 4001)
			_ = core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "otherinst-56789"))
			orig := core.ExecCommand
			defer func() { core.ExecCommand = orig }()
			core.ExecCommand = func(stdin io.Reader, n string, args ...string) ([]byte, error) {
				if strings.Contains(strings.Join(args, " "), "ps") {
					return []byte(""), tc.psErr
				}
				return orig(stdin, n, args...)
			}
			rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "remove", "--name", "otherinst"})
			err := rootCmd.Execute()
			resetCommandFlagsRecursively(rootCmd)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v; wantErr %v", err, tc.wantErr)
			}
		})
	}
}

// A reset of an instance that is running is an error (exit code), not a warning.
func TestInstanceResetRunningFails(t *testing.T) {
	defer testSetup(t)()
	testRunningState = true
	rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "reset"})
	if err := rootCmd.Execute(); err == nil || !strings.Contains(err.Error(), "not Exited or Created") {
		t.Errorf("err = %v, want a refusal", err)
	}
}

// The removal of an instance with folders chosen for its backups says they
// stay; the uninstall names them per instance.
func TestInstanceRemoveNamesTheChosenFolders(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	snapshots := t.TempDir()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	core.Conf.Set(core.BackupFolderKey("otherinst", core.BackupKindSnapshot), snapshots)
	_ = core.Conf.WriteConfig()
	if got, want := chosenFoldersOfAll(), []string{"otherinst: snapshots in " + snapshots}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("chosenFoldersOfAll = %q; want %q", got, want)
	}

	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "remove", "--name", "otherinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("remove: %v", err)
		}
	})
	if !strings.Contains(out, "The snapshots in "+snapshots+" stay where they are") {
		t.Errorf("the removal did not name the kept folder:\n%s", out)
	}
	if !core.ExistingDir(snapshots) {
		t.Error("the chosen folder went")
	}
}

func TestInstanceRemove(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Create multiple instances so deletion is permitted
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "port"), 4001)
	_ = core.Conf.WriteConfig()

	// Create temporary folder structure for removal to delete
	_ = core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "otherinst-56789"))

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "remove", "--name", "otherinst", "--force"})
		_ = rootCmd.Execute()
	})

	// Core removal should succeed
	if strings.Contains(output, "fail") {
		t.Errorf("remove failed, output: %s", output)
	}
}
