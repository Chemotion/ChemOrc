package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"

	prompt "charm.land/huh/v2"
	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

// A fatal must end the command by panicking up to Execute, never by exiting
// the process: os.Exit skips Execute's deferred ReleaseConfigLock, every
// deferred cleanup on the way up, and the recover that turns the fatal into
// main's exit code. zerolog's .Fatal() calls os.Exit, so neither the console
// notifier nor the prompt error path may use it. Runs in a child process,
// because the bug being guarded against would kill the test binary itself.
func TestFatalDoesNotExitTheProcess(t *testing.T) {
	if os.Getenv("CHEMORC_FATAL_CHILD") == "1" {
		fatalChild()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestFatalDoesNotExitTheProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "CHEMORC_FATAL_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child process failed (%v); a fatal exited the process:\n%s", err, out)
	}
	for _, marker := range []string{"AFTER-NOTIFY", "PROMPT-ABORT-RECOVERED", "PROMPT-FAIL-RECOVERED"} {
		if !strings.Contains(string(out), marker) {
			t.Errorf("child output lacks %s:\n%s", marker, out)
		}
	}
}

func fatalChild() {
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	core.NotifyUI("fatal", "notify fatal from the test")
	println("AFTER-NOTIFY")
	for _, c := range []struct {
		err    error
		marker string
	}{{prompt.ErrUserAborted, "PROMPT-ABORT-RECOVERED"}, {toError("boom"), "PROMPT-FAIL-RECOVERED"}} {
		func() {
			defer func() {
				if r := recover(); r != nil && (core.FatalToError(r) != nil || r == errUserCancelled) {
					println(c.marker)
				}
			}()
			checkPromptErr(c.err, "test")
		}()
	}
}

// Execute's recover turns a engine fatal into the returned error with its
// cause intact, so callers can errors.Is it instead of matching text.
func TestExecuteKeepsTheFatalCause(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	sentinel := errors.New("planted cause")
	planted := &cobra.Command{Use: "plantedfatal", Hidden: true, RunE: func(*cobra.Command, []string) error {
		core.Fatal(toError("doing the thing: %w", sentinel), "planted fatal")
		return nil
	}}
	rootCmd.AddCommand(planted)
	defer rootCmd.RemoveCommand(planted)
	var err error
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"plantedfatal"})
		err = Execute()
	})
	if !errors.Is(err, sentinel) {
		t.Errorf("Execute returned %v, which does not wrap the fatal's cause", err)
	}
}

// The last line of a failed run names the command and the reference a user
// quotes in a ticket ("<run>/<op>" of the action that failed), and says the
// details are in chem_orc.log; a fatal recovered by Execute gets the same.
func TestTheFinalErrorLineCarriesTheReference(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	var failedOp string
	planted := &cobra.Command{Use: "plantedfail", Hidden: true, RunE: func(*cobra.Command, []string) (err error) {
		done := core.ActionStart("planted", "")
		defer func() { done(err, recover()) }()
		failedOp = core.CurrentOpID()
		return toError("planted failure")
	}}
	plantedFatal := &cobra.Command{Use: "plantedfatal2", Hidden: true, RunE: func(*cobra.Command, []string) error {
		core.Fatal(toError("planted cause"), "planted fatal")
		return nil
	}}
	rootCmd.AddCommand(planted, plantedFatal)
	defer rootCmd.RemoveCommand(planted, plantedFatal)
	origBoth := core.ZBoth
	defer func() { core.ZBoth = origBoth }()
	for _, name := range []string{"plantedfail", "plantedfatal2"} {
		var buf bytes.Buffer
		_ = captureOutput(func() {
			core.ZBoth = zerolog.New(&buf) // captureOutput rebuilds the loggers
			rootCmd.SetArgs([]string{name})
			_ = Execute()
		})
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		var last map[string]any
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
			t.Fatalf("%s: last line not JSON: %v", name, lines)
		}
		ref, _ := last["ref"].(string)
		if !strings.HasPrefix(ref, core.RunID()) {
			t.Errorf("%s: ref %q does not start with the run %s", name, ref, core.RunID())
		}
		if name == "plantedfail" && ref != core.RunID()+"/"+failedOp {
			t.Errorf("ref %q, want the failed action's %s/%s", ref, core.RunID(), failedOp)
		}
		want := "`" + rootCmd.Name() + " " + name + "` failed (reference " + ref + "); details in " + core.LogDisplayName
		if last["message"] != want || last["level"] != "error" || last["error"] == nil {
			t.Errorf("%s: final line %v, want message %q at error with the error", name, last, want)
		}
	}
}

// A cancelled prompt (Ctrl-C, Esc) ends the command with "Cancelled." and
// nothing else: no failure line with an op reference, no warn-log entry; the
// exit code stays non-zero.
func TestCancelEndsQuietly(t *testing.T) {
	for name, run := range map[string]func() error{
		"prompt":                     func() error { checkPromptErr(prompt.ErrUserAborted, "selection"); return nil },
		"download":                   func() error { return toError("could not get it: %w", core.ErrPullCancelled) },
		"download deep in an action": func() error { return core.Stopped(core.ErrPullCancelled) },
	} {
		t.Run(name, func(t *testing.T) { cancelEndsQuietly(t, run) })
	}
}

func cancelEndsQuietly(t *testing.T, run func() error) {
	teardown := testSetup(t)
	defer teardown()
	planted := &cobra.Command{Use: "plantedcancel", Hidden: true, RunE: func(*cobra.Command, []string) error { return run() }}
	rootCmd.AddCommand(planted)
	defer rootCmd.RemoveCommand(planted)
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"plantedcancel"})
		err = Execute()
	})
	if !errors.Is(err, errUserCancelled) {
		t.Errorf("Execute returned %v, want the cancel sentinel", err)
	}
	if code := ExitCode(fmt.Errorf("the restore: %w", &core.InterruptedError{Signal: syscall.SIGTERM})); code != 143 {
		t.Errorf("an interrupted operation ends with %d, want 143", code)
	}
	if code := ExitCode(err); code != 130 || ExitCode(nil) != 0 || ExitCode(errors.New("x")) != 1 {
		t.Errorf("the exit code is %d, want 130 as after Ctrl-C", code)
	}
	if !strings.Contains(output, "Cancelled.") {
		t.Errorf("no \"Cancelled.\" in the output: %q", output)
	}
	for _, bad := range []string{"failed", "reference", "Cannot proceed"} {
		if strings.Contains(output, bad) {
			t.Errorf("the output of a cancel mentions %q: %q", bad, output)
		}
	}
}
