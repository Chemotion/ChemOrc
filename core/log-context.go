package core

import (
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

// Every line in chem_orc.log carries who wrote it: several processes share
// the file (the GUI server, CLI commands, cron snapshots), so `run` (a short
// random id per process), `pid` and `iface` (IfaceCLI, IfaceGUI, IfaceCron)
// tell their lines apart. The console never shows them.
var (
	logRunID = RunID()
	logIface = IfaceCLI
	logMu    sync.Mutex
	logFile  io.Writer // the file side of the loggers, set by InitLog
	logQuiet bool
	// logFields are the file-only fields: the console never shows them.
	logFields = []string{"run", "pid", "iface", "op", "parent_op", "req", "ref"}
)

// invokedIface is the interface named by InvokedByEnv (cron sets it in the
// crontab line), or IfaceCLI.
func invokedIface() string {
	if os.Getenv(InvokedByEnv) == IfaceCron {
		return IfaceCron
	}
	return IfaceCLI
}

// TakeScheduledRunArg turns ScheduledRunArg, when it is the first argument,
// into InvokedByEnv=IfaceCron and takes it out of os.Args, so that the rest
// of the program meets a scheduled run in one form only. It runs before the
// arguments are read and before InitLog.
func TakeScheduledRunArg() {
	if len(os.Args) < 2 || os.Args[1] != ScheduledRunArg {
		return
	}
	os.Args = slices.Delete(slices.Clone(os.Args), 1, 2)
	_ = os.Setenv(InvokedByEnv, IfaceCron) // fails only for a malformed name
}

// withContext adds the per-process fields every line carries, and the
// current operation (`op`, `parent_op`; see op-ref.go) to every line written
// inside one.
func withContext(ctx zerolog.Context) zerolog.Logger {
	return withContextIface(ctx, logIface)
}

func withContextIface(ctx zerolog.Context, iface string) zerolog.Logger {
	return ctx.Timestamp().Str("run", logRunID).Int("pid", os.Getpid()).Str("iface", iface).Logger().Hook(opHook{})
}

// DashboardLog is the logger for what the dashboard's page reports about
// itself: the same file and context as ZLog, but `iface` is IfaceDashboard
// instead of the server's own (a second `iface` member would make the line
// ambiguous). Before InitLog, and under tests that replace ZLog, it is ZLog.
func DashboardLog() zerolog.Logger {
	logMu.Lock()
	defer logMu.Unlock()
	if logFile == nil {
		return ZLog
	}
	return withContextIface(zerolog.New(logFile).With(), IfaceDashboard)
}

// SetLogWriterForTest makes w the file side of the loggers (what InitLog
// sets to chem_orc.log), at trace level, and returns the function that
// restores the previous state.
func SetLogWriterForTest(w io.Writer) func() {
	logMu.Lock()
	defer logMu.Unlock()
	origFile, origQuiet, origLevel, origLog, origBoth := logFile, logQuiet, zerolog.GlobalLevel(), ZLog, ZBoth
	logFile, logQuiet = w, true
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	buildLoggers()
	return func() {
		logMu.Lock()
		defer logMu.Unlock()
		logFile, logQuiet = origFile, origQuiet
		zerolog.SetGlobalLevel(origLevel)
		ZLog, ZBoth = origLog, origBoth
	}
}

// buildLoggers (re)creates ZLog (file) and ZBoth (file + console unless
// quiet) on logFile.
func buildLoggers() {
	ZLog = withContext(zerolog.New(logFile).With())
	if logQuiet {
		ZBoth = ZLog
		return
	}
	multi := zerolog.MultiLevelWriter(logFile, NewConsoleWriter(os.Stdout))
	ZBoth = withContext(zerolog.New(multi).With())
}

// SetLogInterface names the interface this process serves (IfaceGUI for the
// dashboard's server) in every later log line.
func SetLogInterface(iface string) {
	logMu.Lock()
	defer logMu.Unlock()
	logIface = iface
	if logFile != nil {
		buildLoggers()
	}
}

// WithInstance is the logger for work on one instance: every line carries
// `instance`.
func WithInstance(givenName string) zerolog.Logger {
	if givenName == "" {
		return ZLog
	}
	return ZLog.With().Str("instance", givenName).Logger()
}

// OnAction, when set, is told of every action that starts; the function it
// returns (nil for none) is told how the action ended. engine/proxy sets it.
var OnAction func(action, givenName string) (ended func(err error))

// OnStartStep, when set, is told what the ELN of an instance does while it
// starts, "" when that step is over. engine/proxy sets it.
var OnStartStep func(givenName, step string)

// StartStep names a step of the start of an instance, as ProgressStep does,
// and tells OnStartStep. The returned function ends it.
func StartStep(givenName, text string) func() {
	end := ProgressStep(text)
	if OnStartStep != nil {
		OnStartStep(givenName, text+".")
	}
	return func() {
		end()
		if OnStartStep != nil {
			OnStartStep(givenName, "")
		}
	}
}

// ActionStart logs that a state-changing action started and returns the
// function that logs how it ended, with its duration. Both lines are at info,
// with `action` and `instance`. The action is an operation with its own
// reference (op-ref.go): every line written until it ends carries its `op`,
// and a failure is remembered for ReferenceFor. Use it at the top of a core action, passing
// the result and recover() from a deferred literal (recover only works there):
//
//	done := ActionStart("snapshot", givenName)
//	defer func() { done(err, recover()) }()
//
// A recovered panic (a core fatal) is logged as the failure and raised again.
func ActionStart(action, givenName string) func(err error, recovered any) {
	var ended func(error)
	if OnAction != nil {
		ended = OnAction(action, givenName)
	}
	logger := WithInstance(givenName).With().Str("action", action).Logger()
	op := NewOpID()
	pop := PushOp(op)
	_, parent := CurrentOp()
	logger.Info().Msgf("Started: %s", action)
	start := time.Now()
	return func(err error, recovered any) {
		defer pop()
		if recovered != nil {
			if err = FatalToError(recovered); err == nil {
				err = fmt.Errorf("panic: %v", recovered)
			}
		}
		if ended != nil {
			ended(err)
		}
		event := logger.Info().Int64("duration_ms", time.Since(start).Milliseconds())
		if errors.Is(err, ErrPullCancelled) {
			event.Str("outcome", "cancelled").Msgf("Cancelled: %s", action)
		} else if err != nil {
			recordOpFailure(op, parent, err)
			event.Str("outcome", "failed").Err(err).Msgf("Failed: %s", action)
		} else {
			event.Str("outcome", "done").Msgf("Done: %s", action)
		}
		if recovered != nil {
			panic(recovered)
		}
	}
}

// TimeStep times one slow step inside an action — a pull, `compose up`,
// waiting for the instance to answer, a database dump or restore, a data
// archive — and returns the function that logs, at info, how long it took:
// `step`, `duration_ms`, `outcome` and the error, with `instance` set. So
// "it's slow" can be answered from the log:
//
// Whoever waits for the action sees the step meanwhile (ProgressStep).
//
//	timed := TimeStep(givenName, "database dump")
//	err := dump()
//	timed(err)
func TimeStep(givenName, step string) func(err error) {
	start := time.Now()
	stepDone := ProgressStep(stepText(step))
	return func(err error) {
		stepDone()
		logger := WithInstance(givenName)
		event := logger.Info().Str("step", step).Int64("duration_ms", time.Since(start).Milliseconds())
		if errors.Is(err, ErrPullCancelled) {
			event.Str("outcome", "cancelled").Msgf("Step cancelled after %s: %s", time.Since(start).Round(time.Millisecond), step)
			return
		}
		if err != nil {
			event.Str("outcome", "failed").Err(err).Msgf("Step failed after %s: %s", time.Since(start).Round(time.Millisecond), step)
			return
		}
		event.Str("outcome", "done").Msgf("Step took %s: %s", time.Since(start).Round(time.Millisecond), step)
	}
}

// redactedCommandLine is args as one line for the log, with the values of
// SecretFlags and PersonalFlags, of the SecretCommandFlags and
// PersonalCommandFlags of a command word in args, and of any secret-looking
// name=value replaced by <redacted>.
func redactedCommandLine(args []string) string {
	hidden := append(secretFlags(args), PersonalFlags...)
	for _, arg := range args {
		hidden = append(hidden, PersonalCommandFlags[arg]...)
	}
	secret := flagNamed(hidden)
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if name, _, hasValue := strings.Cut(arg, "="); hasValue && secret(name) {
			arg = name + "=<redacted>"
		} else if secret(arg) && i+1 < len(args) {
			out = append(out, arg)
			i++
			arg = "<redacted>"
		}
		out = append(out, RedactSecrets(arg))
	}
	return strings.Join(out, " ")
}

// secretFlags are the flags of args with a secret value: SecretFlags, and
// the SecretCommandFlags of a command word in args.
func secretFlags(args []string) []string {
	flags := slices.Clone(SecretFlags)
	for _, arg := range args {
		flags = append(flags, SecretCommandFlags[arg]...)
	}
	return flags
}

// flagNamed says whether a word of a command line is one of flags.
func flagNamed(flags []string) func(arg string) bool {
	return func(arg string) bool {
		name, ok := strings.CutPrefix(arg, "--")
		return ok && slices.Contains(flags, name)
	}
}

// WithoutSecretArgs is err, or another error when its text repeats the value
// of a secret flag: quoted or bare, given after an equals sign or after a
// space. A flag whose value is optional takes one only after an equals sign;
// after a space the value is an argument of its own, which the command
// line's parser repeats in its complaint.
func WithoutSecretArgs(err error, args []string) error {
	if err == nil {
		return nil
	}
	secret := flagNamed(secretFlags(args))
	text := err.Error()
	for i, arg := range args {
		if name, value, hasValue := strings.Cut(arg, "="); hasValue && secret(name) {
			if value != "" && repeatsValue(text, value) {
				return ToError("%s was given a value that is not shown here", name)
			}
		} else if secret(arg) && i+1 < len(args) {
			if value := args[i+1]; value != "" && repeatsValue(text, value) {
				return ToError("%s needs its value after an equals sign: %s=<value>", arg, arg)
			}
		}
	}
	return err
}

// repeatsValue: text quotes value, or has it as a word of its own.
func repeatsValue(text, value string) bool {
	if strings.Contains(text, strconv.Quote(value)) {
		return true
	}
	return regexp.MustCompile(`(^|[\s"'=:])` + regexp.QuoteMeta(value) + `($|[\s"'])`).MatchString(text)
}

// LogSecurity writes a security event — a failed GUI login, a lockout — as a
// warning with `security` naming the event and `remote` the client address,
// in the same file and with the same context as everything else.
func LogSecurity(event, remote, message string) {
	ZLog.Warn().Str("security", event).Str("remote", remote).Msg(message)
}

// LogWhere prints debug level logging of where we are running at the moment
func LogWhere() {
	if CurrentInstance == "" {
		LogDebug("Running; no instance selected yet")
	} else {
		LogDebug("Running; selected instance: %s", CurrentInstance)
	}
	LogDebug("Called as: %s", redactedCommandLine(os.Args))
}
