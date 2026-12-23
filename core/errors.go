package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/rs/zerolog"
)

// InstanceNotFoundError represents a failure when a designated instance name cannot be found
type InstanceNotFoundError struct {
	InstanceName string
}

func (e *InstanceNotFoundError) Error() string {
	return fmt.Sprintf("instance '%s' not found", e.InstanceName)
}

// VirtualizerError represents a failure of the virtualizer (docker/podman) compose execution
type VirtualizerError struct {
	Command string
	Err     error
}

func (e *VirtualizerError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("container virtualization error on command '%s': %v", e.Command, e.Err)
	}
	return fmt.Sprintf("container virtualization command '%s' failed", e.Command)
}

// InvalidCronError represents a validation failure on a cron schedule expression
type InvalidCronError struct {
	Expr   string
	Reason string
}

func (e *InvalidCronError) Error() string {
	return fmt.Sprintf("invalid cron expression '%s': %s", e.Expr, e.Reason)
}

// OpError is a failed operation with the facts needed to understand it,
// carried as data rather than spelled into a message: what was being done
// (Op), on which instance, the command that ran, its exit code and the last
// lines of its output (redacted), and the id of the operation it failed in
// (OpID, written as `op_id`: `op` is the operation's name here). It is returned up the stack unchanged and
// logged once, where it is handled; `.Err(err)` then writes its fields as a
// JSON object (see marshalError), e.g.
//
//	{"error":{"message":"compose up failed for stg3b: exit status 1","op":"compose up","op_id":"5e6f7a","instance":"stg3b","exit_code":1,"output":"…","cause":"exit status 1"}}
type OpError struct {
	Op       string // what chemOrc was doing, e.g. "compose up"
	OpID     string // the operation reference it failed in (CurrentOpID), if any
	Instance string // the instance it was done to, if any
	Cmd      string // the command line that ran, if any (redacted)
	ExitCode int    // the command's exit code; 0 when it didn't run or exit
	Output   string // the last lines of the command's output (redacted)
	Err      error  // the cause
}

func (e *OpError) Error() string {
	msg := e.Op + " failed"
	if e.Instance != "" {
		msg += " for " + e.Instance
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

func (e *OpError) Unwrap() error { return e.Err }

// NewCommandError builds the OpError of a command that failed: the exit
// code from err, the first and last lines of output (OutputExcerpt), and secrets
// redacted from both the command line and the output.
func NewCommandError(op, instance string, argv []string, output []byte, err error) *OpError {
	opErr := &OpError{
		Op:       op,
		OpID:     CurrentOpID(),
		Instance: instance,
		Cmd:      RedactSecrets(strings.Join(argv, " ")),
		Output:   RedactSecrets(OutputExcerpt(output)),
		Err:      err,
	}
	if code := ExitCodeOf(err); code > 0 {
		opErr.ExitCode = code
	}
	return opErr
}

// ExitCodeOf returns the exit code a failed command ended with, or -1 when
// err isn't the failure of a command that ran. Test stubs that fake a
// failure as "exit status N" are understood too.
func ExitCodeOf(err error) int {
	for e := err; e != nil; e = errors.Unwrap(e) {
		var code int
		switch typed := e.(type) {
		case *exec.ExitError:
			return typed.ExitCode()
		case *OpError:
			if typed.ExitCode != 0 {
				return typed.ExitCode
			}
		default:
			if _, errScan := fmt.Sscanf(e.Error(), "exit status %d", &code); errScan == nil {
				return code
			}
		}
	}
	return -1
}

// secretAssignment matches name=value pairs whose name says they hold a
// secret, in command lines and command output.
var secretAssignment = regexp.MustCompile(`(?i)\b(sig|[A-Z0-9_.-]*(?:password|passwd|secret|token|api[_-]?key|private[_-]?key|credential|[_.-]key|(?:[_.-]|\b)sas(?:[_.-]|\b))[A-Z0-9_.-]*)(\s*[=:]\s*)("[^"]*"|'[^']*'|\S+)`)

// authorizationValue matches an Authorization header or assignment, with
// the scheme (Bearer, Basic, Token) kept apart so it stays in the line.
var authorizationValue = regexp.MustCompile(`(?i)(\bauthorization["']?\s*[=:]\s*"?(?:(?:bearer|basic|token)\s+)?)[^\s"']+`)

// bearerToken matches a bearer credential outside a header.
var bearerToken = regexp.MustCompile(`(?i)(\bbearer\s+)[A-Za-z0-9._~+/=-]+`)

// urlPassword matches the password in a URL's user information
// (postgres://user:password@db/…).
var urlPassword = regexp.MustCompile(`([A-Za-z][A-Za-z0-9+.-]*://[^:/?#@\s]*:)[^@/?#\s]+@`)

// ageSecretKey matches an age secret key (an X25519 one, AGE-SECRET-KEY-1…,
// or a hybrid post-quantum one, AGE-SECRET-KEY-PQ-1…; Bech32, upper case):
// a backup key. chemOrc never logs one; this is the second guard.
var ageSecretKey = regexp.MustCompile(`AGE-SECRET-KEY-(?:[A-Z0-9]+-)?1[0-9A-Za-z]+`)

// ageSecretKeyRedacted replaces an age secret key: the prefix stays, so a
// reader still sees that a key was there.
const ageSecretKeyRedacted = "AGE-SECRET-KEY-" + Redacted

// RedactSecrets replaces the value of every secret-looking name=value pair,
// JSON field (secretJSONField, e.g. a payload a failing command echoes), the
// password in a URL and every age secret key with <redacted>.
func RedactSecrets(text string) string {
	text = ageSecretKey.ReplaceAllLiteralString(text, ageSecretKeyRedacted)
	text = secretAssignment.ReplaceAllString(text, "$1$2<redacted>")
	text = secretJSONField.ReplaceAllString(text, `$1"<redacted>"`)
	text = authorizationValue.ReplaceAllString(text, "$1<redacted>")
	text = bearerToken.ReplaceAllString(text, "$1<redacted>")
	return urlPassword.ReplaceAllString(text, "$1<redacted>@")
}

// opErrorLog is how `.Err` writes an error that is or wraps an OpError: an
// object with the OpError's fields, the whole error text as message (it
// includes any context the OpError was wrapped in), and its cause.
type opErrorLog struct {
	err error
	op  *OpError
}

func (o opErrorLog) MarshalZerologObject(e *zerolog.Event) {
	e.Str("message", o.err.Error())
	e.Str("op", o.op.Op)
	if o.op.OpID != "" {
		e.Str("op_id", o.op.OpID)
	}
	if o.op.Instance != "" {
		e.Str("instance", o.op.Instance)
	}
	if o.op.Cmd != "" {
		e.Str("cmd", o.op.Cmd)
		e.Int("exit_code", o.op.ExitCode)
	}
	if o.op.Output != "" {
		e.Str("output", o.op.Output)
	}
	if o.op.Err != nil {
		e.Str("cause", o.op.Err.Error())
	}
}

// marshalError is zerolog.ErrorMarshalFunc: an error carrying an OpError is
// logged as an object with its fields, any other error as its text.
func marshalError(err error) any {
	if opErr, ok := errors.AsType[*OpError](err); ok {
		return opErrorLog{err: err, op: opErr}
	}
	return err
}

func init() {
	zerolog.ErrorMarshalFunc = marshalError
}

// consoleErrValue is how the console shows a line's error field: the error's
// message, not the object an OpError is logged as.
func consoleErrValue(value any) string {
	if raw, ok := value.([]byte); ok { // an object arrives as its JSON
		var fields struct {
			Message string `json:"message"`
		}
		if json.Unmarshal(raw, &fields) == nil && fields.Message != "" {
			return strconv.Quote(fields.Message)
		}
		return string(raw)
	}
	return fmt.Sprint(value)
}

// NewConsoleWriter is the terminal side of the log: the message and, after
// it, the error's message; not the per-process fields every file line has.
func NewConsoleWriter(out io.Writer) zerolog.ConsoleWriter {
	return zerolog.ConsoleWriter{Out: out, FormatErrFieldValue: consoleErrValue, FieldsExclude: logFields}
}
