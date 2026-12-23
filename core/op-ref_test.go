package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/rs/zerolog"
)

// resetOps empties the operation stack and the failures remembered, for a
// test and after it.
func resetOps(t *testing.T) {
	t.Helper()
	opMu.Lock()
	opStack, opFailures = nil, nil
	opMu.Unlock()
	t.Cleanup(func() {
		opMu.Lock()
		opStack, opFailures = nil, nil
		opMu.Unlock()
	})
}

func decodeLines(t *testing.T, lines []string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range lines {
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		out = append(out, m)
	}
	return out
}

func lineWith(t *testing.T, lines []map[string]any, message string) map[string]any {
	t.Helper()
	for _, line := range lines {
		if line["message"] == message {
			return line
		}
	}
	t.Fatalf("no line %q in %v", message, lines)
	return nil
}

func TestEveryLineInsideAnActionCarriesItsOp(t *testing.T) {
	resetOps(t)
	path := initLogIn(t, "on")
	ZLog.Info().Msg("before")
	var outerOp, innerOp string
	func() {
		done := ActionStart("upgrade", "stg3b")
		defer func() { done(nil, recover()) }()
		outerOp = CurrentOpID()
		logger := WithInstance("stg3b")
		logger.Info().Msg("outer line")
		func() {
			done := ActionStart("snapshot", "stg3b")
			defer func() { done(nil, recover()) }()
			innerOp = CurrentOpID()
			LogInfo("inner line")
		}()
	}()
	ZLog.Info().Msg("after")
	lines := decodeLines(t, writtenLines(t, path))
	if len(outerOp) != 2*OpIDBytes || len(innerOp) != 2*OpIDBytes || outerOp == innerOp {
		t.Fatalf("op ids %q, %q: want two different %d-digit ids", outerOp, innerOp, 2*OpIDBytes)
	}
	for _, msg := range []string{"before", "after"} {
		if line := lineWith(t, lines, msg); line["op"] != nil {
			t.Errorf("a line outside any action carries op: %v", line)
		}
	}
	if line := lineWith(t, lines, "outer line"); line["op"] != outerOp || line["parent_op"] != nil {
		t.Errorf("outer line: want op %s and no parent, got %v", outerOp, line)
	}
	if line := lineWith(t, lines, "inner line"); line["op"] != innerOp || line["parent_op"] != outerOp {
		t.Errorf("inner line: want op %s parent %s, got %v", innerOp, outerOp, line)
	}
	for _, msg := range []string{"Started: snapshot", "Done: snapshot"} {
		if line := lineWith(t, lines, msg); line["op"] != innerOp {
			t.Errorf("%s: want op %s, got %v", msg, innerOp, line)
		}
	}
	if op, _ := CurrentOp(); op != "" {
		t.Errorf("an op is still current after both actions ended: %s", op)
	}
}

func TestAnOpErrorCarriesTheOpItFailedIn(t *testing.T) {
	resetOps(t)
	path := initLogIn(t, "on")
	var op string
	var errAction error
	func() {
		done := ActionStart("start", "stg3b")
		defer func() { done(errAction, recover()) }()
		op = CurrentOpID()
		errAction = NewCommandError("compose up", "stg3b", []string{"docker", "compose", "up"}, nil, errors.New("exit status 1"))
	}()
	var opErr *OpError
	if !errors.As(errAction, &opErr) || opErr.OpID != op {
		t.Fatalf("OpError.OpID = %v, want %s", opErr, op)
	}
	failed := lineWith(t, decodeLines(t, writtenLines(t, path)), "Failed: start")
	fields, _ := failed["error"].(map[string]any)
	if fields["op"] != "compose up" || fields["op_id"] != op {
		t.Errorf("error object: want op \"compose up\" and op_id %s, got %v", op, fields)
	}
}

func TestReferenceForNamesTheOperationThatFailed(t *testing.T) {
	resetOps(t)
	if got := ReferenceFor(errors.New("no action ran")); got != logRunID {
		t.Errorf("no failed action: reference %q, want the run %q", got, logRunID)
	}
	errDisk := errors.New("disk full")
	var innerOp string
	errOuter := func() (err error) {
		done := ActionStart("upgrade", "stg3b")
		defer func() { done(err, recover()) }()
		errInner := func() (err error) {
			done := ActionStart("snapshot", "stg3b")
			defer func() { done(err, recover()) }()
			innerOp = CurrentOpID()
			return errDisk
		}()
		return fmt.Errorf("upgrade stopped: %w", errInner)
	}()
	if got, want := ReferenceFor(errOuter), logRunID+"/"+innerOp; got != want {
		t.Errorf("reference %q, want the innermost failed action %q", got, want)
	}
	if got := ReferenceFor(&OpError{Op: "compose up", OpID: "abcdef", Err: errDisk}); got != logRunID+"/abcdef" {
		t.Errorf("an OpError's own op comes first, got %q", got)
	}
	// a fatal recovered at the command boundary is not the action's error
	// value: the last failed action stands in
	if got := ReferenceFor(errors.New("unrelated")); !strings.HasPrefix(got, logRunID+"/") {
		t.Errorf("reference %q, want the last failed action", got)
	}
}

func TestTheConsoleNeverShowsTheReferenceFields(t *testing.T) {
	var buf bytes.Buffer
	logger := zerolog.New(NewConsoleWriter(&buf))
	logger.Info().Str("op", "aaaaaa").Str("parent_op", "bbbbbb").Str("req", "cccccc").Str("ref", "dddddd").Msg("hello")
	if out := buf.String(); strings.Contains(out, "aaaaaa") || strings.Contains(out, "bbbbbb") || strings.Contains(out, "cccccc") || strings.Contains(out, "dddddd") {
		t.Errorf("console shows reference fields: %s", out)
	}
}

// The same error failing in two actions, one after the other, is referred to
// the later one; inside one action it is still the innermost.
func TestReferenceForPrefersTheLatestFailure(t *testing.T) {
	resetOps(t)
	errDisk := errors.New("disk full")
	var first, second string
	_ = func() (err error) {
		done := ActionStart("snapshot", "a")
		defer func() { done(err, recover()) }()
		first = CurrentOpID()
		return errDisk
	}()
	_ = func() (err error) {
		done := ActionStart("snapshot", "a")
		defer func() { done(err, recover()) }()
		second = CurrentOpID()
		return errDisk
	}()
	if got, want := ReferenceFor(errDisk), logRunID+"/"+second; got != want {
		t.Errorf("reference %q, want the later failure %q (not %q)", got, want, first)
	}
}
