package core

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/rs/zerolog"
)

// fatalError is what LogFatal raises. Instead of calling os.Exit from deep in the
// business logic, an unrecoverable core failure panics with this type; the command
// boundary (cli.Execute / the API server) recovers it into a returned error via
// FatalToError. This keeps core free of os.Exit and lets failures propagate.
// It keeps its cause, so the boundary can still errors.Is/As it (a lock
// conflict, an OpError's exit code) instead of matching text.
type fatalError struct {
	msg string
	err error
}

// withCause joins a message and the error behind it: a colon takes the place
// of a full stop at the message's end.
func withCause(msg string, err error) string {
	return strings.TrimSuffix(msg, ".") + ": " + err.Error()
}

func (e *fatalError) Error() string {
	if e.err == nil {
		return RedactSecrets(e.msg)
	}
	return RedactSecrets(withCause(e.msg, e.err))
}

func (e *fatalError) Unwrap() error { return e.err }

// FatalToError converts a recovered panic value into an error if it originated
// from LogFatal; otherwise it returns nil (the caller should re-panic, since a
// non-fatal panic is a real bug, not a controlled abort).
func FatalToError(r any) error {
	if fe, ok := r.(*fatalError); ok {
		return fe
	}
	return nil
}

// uiHook hands every line core logs to the interface (NotifyUI), so one call
// both writes the line and shows it, and the two can't drift apart. It runs
// only for lines that are written (the level is enabled). The interface gets
// the error's text after the message; the log keeps the error as data.
type uiHook struct{ err error }

func (h uiHook) Run(_ *zerolog.Event, level zerolog.Level, message string) {
	if NotifyUI == nil || level == zerolog.NoLevel || level == zerolog.Disabled {
		return
	}
	if h.err != nil {
		message = withCause(message, h.err)
	}
	NotifyUI(level.String(), RedactSecrets(message))
}

// coreLog is the logger core's helpers write through: the log file, and the
// interface through uiHook. err is what uiHook appends for the interface.
func coreLog(err error) *zerolog.Logger {
	logger := ZLog.Hook(uiHook{err: err})
	return &logger
}

func sprintfIfArgs(format string, args []any) string {
	if len(args) == 0 {
		return format
	}
	return fmt.Sprintf(format, args...)
}

// LogInstance starts a line about one instance at level, for the log file
// and the interface: the message is what the user reads, typed fields
// (`.Str("decision", …)`) give the log the facts. For decisions chemOrc
// takes on its own (which compose file, which admin file) and the problems
// it finds in an instance's files.
func LogInstance(givenName string, level zerolog.Level) *zerolog.Event {
	logger := WithInstance(givenName).Hook(uiHook{})
	return logger.WithLevel(level)
}

// LogDecision starts a line for the log only that records a choice chemOrc
// made on its own, at info: `decision` names what was decided, `instance`
// is set when givenName isn't "". Add typed fields — `choice` (what was
// chosen), `reason` (why), and any facts it rests on — and end with Msg. A
// decision the user should see goes through LogInstance instead, with the
// same fields.
func LogDecision(givenName, decision string) *zerolog.Event {
	logger := WithInstance(givenName)
	return logger.Info().Str("decision", decision)
}

// LogInfo logs an info line to the log file and the interface.
func LogInfo(format string, args ...any) {
	coreLog(nil).Info().Msg(RedactSecrets(sprintfIfArgs(format, args)))
}

// LogWarn logs a warning with the error that explains it, carried as data.
func LogWarn(err error, format string, args ...any) {
	coreLog(err).Warn().Err(withoutSecretText(err)).Msg(RedactSecrets(sprintfIfArgs(format, args)))
}

// LogDebug logs a debug line to the log file and the interface.
func LogDebug(format string, args ...any) {
	coreLog(nil).Debug().Msg(RedactSecrets(sprintfIfArgs(format, args)))
}

// LogDebugErr is LogDebug with the error that explains it, carried as data.
func LogDebugErr(err error, format string, args ...any) {
	coreLog(err).Debug().Err(withoutSecretText(err)).Msg(RedactSecrets(sprintfIfArgs(format, args)))
}

// withoutSecretText is err for the log: itself, or its redacted text when
// that holds a secret.
func withoutSecretText(err error) error {
	if err == nil {
		return nil
	}
	if text := err.Error(); RedactSecrets(text) != text {
		return errors.New(RedactSecrets(text))
	}
	return err
}

// LogFatal logs at error level and ends the command by panicking a
// *fatalError, which keeps err as its cause, up to the command boundary.
func LogFatal(err error, format string, args ...any) {
	msg := sprintfIfArgs(format, args)
	coreLog(err).Error().Err(withoutSecretText(err)).Msg(RedactSecrets(msg))
	panic(&fatalError{msg: msg, err: err})
}

// Failure is the error of an operation that failed: what failed, for the user,
// and err as its cause ("<message>: <err>"). It is what LogFatal ends a
// command with, returned instead: engine functions return it and the
// interface reports it, once.
func Failure(err error, format string, args ...any) error {
	return &fatalError{msg: sprintfIfArgs(format, args), err: err}
}

// Stopped is the error of an operation whose download was cancelled (err):
// nothing went wrong.
func Stopped(err error) error {
	return &fatalError{msg: "Stopped", err: err}
}

// Fatal is LogFatal for the interfaces: it logs, notifies, and ends the command
// by panicking up to the command boundary. Never use zerolog's .Fatal() instead;
// it calls os.Exit and skips every deferred cleanup, including the config lock.
func Fatal(err error, format string, args ...any) {
	LogFatal(err, format, args...)
}

// ConsoleError shows an error on the console only (nothing in quiet mode): for
// one that names a person, whose line in the log leaves the name out.
func ConsoleError(err error, format string, args ...any) {
	if !Conf.GetBool(JoinKey(StateWord, "quiet")) {
		console := zerolog.New(NewConsoleWriter(os.Stdout)).With().Timestamp().Logger()
		console.Error().Err(err).Msgf(format, args...)
	}
}

// InfoWithSecret shows message on the console (unless --quiet) but writes it
// to the log file with secret replaced by "<redacted>". For messages the user
// must see that carry a GUI session token (the dashboard URL, the headless
// connect command): chem_orc.log is served by the dashboard's workspace view
// and mirrored by `gui connect`, so a token logged there leaks to anyone who
// can read either.
func InfoWithSecret(message, secret string) {
	logged := message
	if secret != "" {
		logged = strings.ReplaceAll(message, secret, "<redacted>")
	}
	ZLog.Info().Msg(logged)
	if !Conf.GetBool(JoinKey(StateWord, "quiet")) {
		fmt.Println(message)
	}
}

var emailInText = regexp.MustCompile(`[^\s"'<>,;()]+@[^\s"'<>,;()]+`)

// WithoutEmails is text for the log: every e-mail address in it is replaced.
func WithoutEmails(text string) string {
	return emailInText.ReplaceAllString(text, "<email>")
}
