package core

import (
	"errors"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// holdTestSignals replaces the signal functions: the returned function
// delivers a signal to everyone who watches, as the runtime does.
func holdTestSignals(t *testing.T) (send func(os.Signal)) {
	t.Helper()
	var watching []chan<- os.Signal
	oN, oS, oE, origNotify := interruptNotify, interruptStop, interruptExit, NotifyUI
	t.Cleanup(func() {
		interruptNotify, interruptStop, interruptExit, NotifyUI = oN, oS, oE, origNotify
		ForgetInterrupt()
	})
	interruptNotify = func(c chan<- os.Signal, _ ...os.Signal) { watching = append(watching, c) }
	interruptStop = func(c chan<- os.Signal) {
		for i, w := range watching {
			if w == c {
				watching = append(watching[:i], watching[i+1:]...)
				return
			}
		}
	}
	interruptExit = func(code int) { t.Errorf("the process ended with %d in the middle of a held operation", code) }
	NotifyUI = func(string, string) {}
	return func(sig os.Signal) {
		t.Helper()
		if len(watching) == 0 {
			t.Fatal("nobody watches for a signal")
		}
		for _, w := range watching {
			w <- sig
		}
		for range 200 {
			if Interrupted() != nil {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatal("the signal was not noticed")
	}
}

// A signal during a held operation ends neither the process nor a step: the
// operation finds it between two steps, undoes itself and fails with it.
func TestHoldInterrupt_TheOperationUndoesItself(t *testing.T) {
	send := holdTestSignals(t)
	undone := false
	operation := func() (err error) {
		defer HoldInterrupt("restore of m")(&err)
		defer func() { undone = err != nil }()
		if err := Interrupted(); err != nil {
			t.Fatalf("interrupted before any signal: %v", err)
		}
		// a snapshot inside the operation leaves the end to it
		stop := OnInterrupt("snapshot of m", func() { t.Error("the inner clean-up ran on its own") })
		send(syscall.SIGTERM)
		stop()
		return Interrupted()
	}
	err := operation()
	if interrupted, ok := errors.AsType[*InterruptedError](err); !ok || interrupted.ExitCode() != ExitCodeSignalBase+int(syscall.SIGTERM) {
		t.Fatalf("got %v, want an InterruptedError for SIGTERM", err)
	}
	if !undone {
		t.Error("the undo did not run before the operation ended")
	}
	if Interrupted() == nil {
		t.Error("a later operation of the same run must not start")
	}
}

// Ctrl-C ends the running docker command too: its failure is then reported
// as the interrupt it was.
func TestHoldInterrupt_NamesTheInterruptBehindAFailedStep(t *testing.T) {
	send := holdTestSignals(t)
	failed := errors.New("exit status 130")
	err := func() (err error) {
		defer HoldInterrupt("restore of m")(&err)
		send(os.Interrupt)
		return failed
	}()
	if _, ok := errors.AsType[*InterruptedError](err); !ok || !errors.Is(err, failed) || strings.Count(err.Error(), "interrupted") != 1 {
		t.Fatalf("got %v, want the interrupt and the failed step", err)
	}
}

// An operation that was done when the signal was noticed is a success.
func TestHoldInterrupt_AFinishedOperationStaysDone(t *testing.T) {
	send := holdTestSignals(t)
	err := func() (err error) {
		defer HoldInterrupt("restore of m")(&err)
		send(os.Interrupt)
		return nil
	}()
	if err != nil {
		t.Fatalf("got %v", err)
	}
}

// Only the outermost operation stops watching, and a stopping dashboard can
// wait for the operations that still run.
func TestWaitForHeld(t *testing.T) {
	watching := 0
	oN, oS := interruptNotify, interruptStop
	t.Cleanup(func() { interruptNotify, interruptStop = oN, oS })
	interruptNotify = func(chan<- os.Signal, ...os.Signal) { watching++ }
	interruptStop = func(chan<- os.Signal) { watching-- }

	var err error
	outer, inner := HoldInterrupt("upgrade of m"), HoldInterrupt("snapshot of m")
	inner(&err)
	if watching != 1 {
		t.Fatalf("%d watchers after the inner operation, want 1", watching)
	}
	waited := make(chan struct{})
	go func() { WaitForHeld(); close(waited) }()
	select {
	case <-waited:
		t.Fatal("did not wait for the operation that still runs")
	case <-time.After(50 * time.Millisecond):
	}
	outer(&err)
	select {
	case <-waited:
	case <-time.After(5 * time.Second):
		t.Fatal("still waiting after the last operation ended")
	}
	if watching != 0 {
		t.Errorf("%d watchers left", watching)
	}
	WaitForHeld() // none: returns at once
}

// The end of the terminal (SIGHUP) ends a run like Ctrl-C, unless the run was
// started to survive it (nohup).
func TestEndingSignals(t *testing.T) {
	orig := hangupIgnored
	t.Cleanup(func() { hangupIgnored = orig })
	for _, ignored := range []bool{false, true} {
		hangupIgnored = ignored
		got := EndingSignals()
		if slices.Contains(got, os.Signal(syscall.SIGHUP)) == ignored || !slices.Contains(got, os.Interrupt) || !slices.Contains(got, os.Signal(syscall.SIGTERM)) {
			t.Errorf("SIGHUP ignored %v: %v", ignored, got)
		}
	}
}

// Every watch asks for the same signals.
func TestEveryWatchAsksForTheEndingSignals(t *testing.T) {
	holdTestSignals(t)
	orig := hangupIgnored
	t.Cleanup(func() { hangupIgnored = orig })
	hangupIgnored = false
	var asked [][]os.Signal
	interruptNotify = func(_ chan<- os.Signal, sigs ...os.Signal) { asked = append(asked, sigs) }
	OnInterrupt("archive of m", func() {})()
	var err error
	HoldInterrupt("restore of m")(&err)
	if len(asked) != 2 {
		t.Fatalf("%d watches, want 2", len(asked))
	}
	for _, sigs := range asked {
		if !slices.Equal(sigs, EndingSignals()) {
			t.Errorf("watches %v, want %v", sigs, EndingSignals())
		}
	}
}

// A signal ends the waits of the operation, but not those of its undo.
func TestStopWaitingNotWhileUndoing(t *testing.T) {
	send := holdTestSignals(t)
	var err error
	release := HoldInterrupt("restore of m")
	if StopWaiting() {
		t.Error("a wait ends without a signal")
	}
	send(syscall.SIGTERM)
	if !StopWaiting() {
		t.Error("the signal does not end a wait of the operation")
	}
	if errUndo := Undoing(func() error {
		if StopWaiting() {
			return errors.New("the undo does not wait")
		}
		return nil
	}); errUndo != nil {
		t.Error(errUndo)
	}
	if !StopWaiting() {
		t.Error("after the undo, waits go on")
	}
	release(&err)
}
