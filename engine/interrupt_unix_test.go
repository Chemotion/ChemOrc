//go:build !windows

package engine

import (
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// interruptThisProcess sends SIGTERM to the test process, as `kill` would,
// and waits until the held operation noticed it.
func interruptThisProcess(t *testing.T) {
	t.Helper()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for range 400 {
		if core.Interrupted() != nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the signal was not noticed")
}

// wantInterrupted checks that err is the interrupt, with the exit code of
// SIGTERM.
func wantInterrupted(t *testing.T, err error) {
	t.Helper()
	var interrupted *core.InterruptedError
	if !errors.As(err, &interrupted) || interrupted.ExitCode() != core.ExitCodeSignalBase+int(syscall.SIGTERM) {
		t.Fatalf("err = %v, want the interrupt", err)
	}
}

// A restore by replacement that is stopped at any step puts everything back.
func TestInstanceReplace_InterruptedIsUndone(t *testing.T) {
	for _, step := range []string{"stop", "compose up --no-start", "ON_ERROR_STOP=1 -f -", "tar xz"} {
		t.Run(step, func(t *testing.T) {
			_, crontab, started := replaceFixture(t)
			t.Cleanup(core.ForgetInterrupt)
			before := *crontab
			cfgBefore, _ := os.ReadFile(core.Conf.ConfigFileUsed())
			callDir, execDir := core.CallVirtualizerDir, core.ExecCommandDir
			t.Cleanup(func() { core.CallVirtualizerDir, core.ExecCommandDir = callDir, execDir })
			sent := false
			at := func(args []string) {
				if !sent && strings.Contains(strings.Join(args, " "), step) {
					sent = true
					interruptThisProcess(t)
				}
			}
			if step == "stop" {
				replaceStop = func(string) error { at([]string{"stop"}); return nil }
			}
			core.CallVirtualizerDir = func(dir string, args []string) error { at(args); return callDir(dir, args) }
			core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
				at(args)
				return execDir(dir, stdin, name, args...)
			}
			_, err := InstanceReplace("main", ReplaceOptions{TakeName: true, MoveBackups: true, MoveSchedules: true})
			if !sent {
				t.Fatal("the step was never reached")
			}
			wantInterrupted(t, err)
			if !strings.Contains(err.Error(), "everything was put back") {
				t.Errorf("err = %v", err)
			}
			if core.GetInternalName("main") != "main-123" || len(core.AllInstances()) != 1 {
				t.Errorf("instances %v, main is %s", core.AllInstances(), core.GetInternalName("main"))
			}
			if *crontab != before {
				t.Error("the schedules did not come back")
			}
			if cfg, _ := os.ReadFile(core.Conf.ConfigFileUsed()); string(cfg) != string(cfgBefore) {
				t.Errorf("chem_orc.yml:\n%s\nwas\n%s", cfg, cfgBefore)
			}
			if entries, _ := os.ReadDir(core.WorkDir.Join(core.InstancesWord).String()); len(entries) != 1 {
				t.Errorf("instances/ holds %v", entries)
			}
			if strings.Join(*started, ",") != "main" {
				t.Errorf("started %v, want the old instance again", *started)
			}
		})
	}
}

// An upgrade that is stopped while it takes the containers down keeps the
// app volume and puts the old compose file back.
func TestInstanceUpgrade_InterruptedKeepsTheAppVolume(t *testing.T) {
	fx := upgradeTestSetup(t)
	upgradeTestStubVirtualizer(t, "")
	t.Cleanup(core.ForgetInterrupt)
	inner := core.CallVirtualizerDir
	var calls []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		if strings.Contains(strings.Join(args, " "), "compose down") {
			interruptThisProcess(t)
		}
		return inner(dir, args)
	}
	wantInterrupted(t, InstanceUpgrade(fx.givenName, fx.newComposeSource.String(), false))
	if strings.Contains(strings.Join(calls, "|"), "volume rm") {
		t.Errorf("the app volume was removed: %v", calls)
	}
	if body, _ := fx.instanceDir.Join(core.ComposeFilename).ReadFile(); string(body) != fx.oldComposeBody {
		t.Errorf("the old compose file is not back:\n%s", body)
	}
}
