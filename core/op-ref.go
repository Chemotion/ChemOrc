package core

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"

	"github.com/rs/zerolog"
)

// Operation references. Every action (ActionStart) and every mutating
// dashboard request gets a short random id, its `op`; every log line written
// while it runs carries `op`, and `parent_op` when it runs inside another
// one. A failure is reported to the user as "<run>/<op>" (ReferenceFor): the
// reference someone quotes in a ticket, which finds the lines in
// chem_orc.log.
//
// The ids live on one stack per process, not in a context passed down: core
// has no context to pass. A dashboard serialises its mutating requests (the
// operation gate), but not its reads, so a line a concurrent GET writes can
// carry the running action's op (a known limit, see the developer guide).
var (
	opMu       sync.Mutex
	opStack    []string
	opFailures []opFailure // the actions that failed in this process, oldest first
)

// opFailure is an action that ended with err.
type opFailure struct {
	op  string
	err error
}

// opFailuresKept bounds opFailures in a long-running process (the dashboard).
const opFailuresKept = 32

// NewOpID is a short random id for one operation: OpIDBytes random bytes as hex.
func NewOpID() string {
	buf := make([]byte, OpIDBytes)
	if _, err := rand.Read(buf); err != nil {
		return "000000"
	}
	return hex.EncodeToString(buf)
}

// PushOp makes id the current operation until the returned function is
// called; the operation that was current becomes its parent.
func PushOp(id string) func() {
	opMu.Lock()
	opStack = append(opStack, id)
	opMu.Unlock()
	return func() {
		opMu.Lock()
		defer opMu.Unlock()
		for i := len(opStack) - 1; i >= 0; i-- {
			if opStack[i] == id {
				opStack = append(opStack[:i], opStack[i+1:]...)
				return
			}
		}
	}
}

// CurrentOp is the current operation's id and its parent's, "" when none.
func CurrentOp() (op, parent string) {
	opMu.Lock()
	defer opMu.Unlock()
	if n := len(opStack); n > 0 {
		op = opStack[n-1]
		if n > 1 {
			parent = opStack[n-2]
		}
	}
	return op, parent
}

// CurrentOpID is the current operation's id, "" when none: what an OpError
// built by hand puts in OpID.
func CurrentOpID() string {
	op, _ := CurrentOp()
	return op
}

// recordOpFailure remembers that the action op failed with err, for
// ReferenceFor.
func recordOpFailure(op string, err error) {
	opMu.Lock()
	defer opMu.Unlock()
	opFailures = append(opFailures, opFailure{op: op, err: err})
	if len(opFailures) > opFailuresKept {
		opFailures = opFailures[len(opFailures)-opFailuresKept:]
	}
}

// ReferenceFor is the reference a user quotes for err: "<run>/<op>", where op
// is the operation err comes from — the OpError's own op, else the first
// (innermost) failed action whose error err carries, else the last action
// that failed — or just "<run>" when no action failed.
func ReferenceFor(err error) string {
	if op := opFor(err); op != "" {
		return logRunID + "/" + op
	}
	return logRunID
}

func opFor(err error) string {
	var opErr *OpError
	if errors.As(err, &opErr) && opErr.OpID != "" {
		return opErr.OpID
	}
	opMu.Lock()
	defer opMu.Unlock()
	if err != nil {
		for _, failure := range opFailures {
			if errors.Is(err, failure.err) {
				return failure.op
			}
		}
	}
	if n := len(opFailures); n > 0 {
		return opFailures[n-1].op
	}
	return ""
}

// opHook writes the current operation into every line.
type opHook struct{}

func (opHook) Run(e *zerolog.Event, _ zerolog.Level, _ string) {
	if op, parent := CurrentOp(); op != "" {
		e.Str("op", op)
		if parent != "" {
			e.Str("parent_op", parent)
		}
	}
}
