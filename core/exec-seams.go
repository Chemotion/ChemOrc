package core

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
)

// ExecCommandDir executes a command directly (bypassing the shell) in a specific directory with optional stdin.
// A failed command returns an *OpError (command, exit code, last output
// lines). A failed query is logged only at debug — failing is often its
// answer, and the caller decides whether it matters.
var ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) (result []byte, err error) {
	return execCommandDir(context.Background(), dir, stdin, name, args...)
}

// ExecCommandContext is ExecCommand bound to ctx: once ctx is done, the
// command is killed, and its answer is the error it ended with. Under a
// test it answers through ExecCommand, which the tests stub; a test of the
// ending stubs this seam itself.
var ExecCommandContext = func(ctx context.Context, stdin io.Reader, name string, args ...string) (result []byte, err error) {
	if testing.Testing() {
		return ExecCommand(stdin, name, args...)
	}
	return execCommandDir(ctx, "", stdin, name, args...)
}

// execCommandDir runs a command for ExecCommandDir and ExecCommandContext.
func execCommandDir(ctx context.Context, dir string, stdin io.Reader, name string, args ...string) (result []byte, err error) {
	if name == Virtualizer {
		if args, err = InstanceComposeArgs(dir, args); err != nil {
			LogDebugErr(err, "Refused to run a %s command", Virtualizer) // the caller says whether it matters
			return nil, err
		}
		if args, err = airgapPullPolicy(args); err != nil {
			LogWarn(err, "Refused to run a %s command", Virtualizer)
			return nil, err
		}
	}
	schtasksUnderTest(name)
	if DryRun() && !isVersionProbe(name, args) && !IsDryRunQuery(name, args) {
		LogInfo("[DRY-RUN] ExecCommandDir would run: %s in dir %s", RedactSecrets(name+" "+strings.Join(args, " ")), dir)
		return []byte("accepting connections"), nil
	}
	if testing.Testing() && name == Virtualizer && changesNetworks(args) {
		// A test got here past the exec seams: it would make or remove a
		// real Docker network on the developer's machine.
		panic(ToSprintf("a test ran `%s %s` for real; stub core.ExecCommand", name, strings.Join(args, " ")))
	}
	cmd := exec.CommandContext(ctx, name, args...)
	if name == Virtualizer {
		cmd.Env = ComposeEnv() // chemOrc names the compose files itself (InstanceComposeArgs)
	}
	cmd.Dir = dir
	cmd.Stdin = stdin
	// Queries (status, inspect, versions) run here, many of them while the
	// dashboard polls: they are debug lines and the output of any command a
	// trace line, so neither floods the log by default. Commands that change
	// something are info.
	op, line := CommandOp(name, args), RedactSecrets(name+" "+strings.Join(args, " "))
	logger := WithInstance(GetInstanceNameFromDir(dir))
	event := logger.Info()
	if isReadOnly(op) {
		event = logger.Debug()
	}
	event.Str("cmd", line).Str("dir", dir).Msg("Running a command")
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	err = RunProcess(cmd)
	if result = output.Bytes(); err != nil {
		err = NewCommandError(op, GetInstanceNameFromDir(dir), append([]string{name}, args...), result, err)
		if isReadOnly(op) { // a query failing is often the answer ("no such image")
			logger.Debug().Err(err).Msg("The command failed")
		} else {
			LogWarn(err, "A command failed")
		}
	}
	logger.Trace().Str("cmd", line).Str("output", RedactSecrets(string(result))).Msg("Output of the command")
	return
}

// changesNetworks reports whether docker args create, remove, connect or
// disconnect a network (`network create|rm|connect|disconnect|prune`).
func changesNetworks(args []string) bool {
	if len(args) < 2 || args[0] != "network" {
		return false
	}
	switch args[1] {
	case "create", "rm", "remove", "connect", "disconnect", "prune":
		return true
	}
	return false
}

// ExecCommand executes a command directly (bypassing the shell) with optional stdin.
var ExecCommand = func(stdin io.Reader, name string, args ...string) (result []byte, err error) {
	return ExecCommandDir("", stdin, name, args...)
}
