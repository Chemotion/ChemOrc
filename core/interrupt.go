package core

import (
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"
)

// The seams of OnInterrupt, replaced in tests.
var (
	interruptNotify = signal.Notify
	interruptStop   = signal.Stop
	interruptExit   = os.Exit
)

// OnInterrupt watches for SIGINT and SIGTERM while an operation that leaves
// files behind runs. On a signal it writes one warn line (what was running,
// the run reference), runs cleanup — given InterruptCleanupWait, no longer
// — and ends the process with ExitCodeSignalBase plus the signal's number.
// what names the operation ("snapshot of m"); cleanup may be nil. Call the
// returned function when the operation ends; it is safe to call twice. Where
// the platform has no SIGTERM, only the interrupt is caught. Inside a held
// operation (HoldInterrupt) it does nothing: that one ends the run in order,
// and the caller's own failure path cleans up.
func OnInterrupt(what string, cleanup func()) (stop func()) {
	if holding() {
		return func() {}
	}
	sigs := make(chan os.Signal, 1)
	interruptNotify(sigs, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	var once sync.Once
	Go(func() {
		select {
		case sig := <-sigs:
			interruptExit(HandleInterrupt(sig, what, cleanup))
		case <-done:
		}
	})
	return func() {
		once.Do(func() {
			interruptStop(sigs)
			close(done)
		})
	}
}

// HandleInterrupt records that sig interrupted what, runs cleanup for at
// most InterruptCleanupWait and returns the exit code of the run. Quiet mode
// prints nothing (LogWarn); the log file has the line.
func HandleInterrupt(sig os.Signal, what string, cleanup func()) int {
	ref := logRunID
	if op := CurrentOpID(); op != "" {
		ref += "/" + op
	}
	LogWarn(nil, "Interrupted by %s during %s (reference %s); the run did not finish.", sig, what, ref)
	if cleanup != nil {
		finished := make(chan struct{})
		Go(func() {
			defer close(finished)
			cleanup()
		})
		select {
		case <-finished:
		case <-time.After(InterruptCleanupWait):
			LogWarn(nil, "Clean-up after the interrupt of %s did not finish in %s.", what, InterruptCleanupWait)
		}
	}
	return exitCodeOfSignal(sig)
}

// exitCodeOfSignal is the exit code of a run that sig ended.
func exitCodeOfSignal(sig os.Signal) int {
	if s, ok := sig.(syscall.Signal); ok {
		return ExitCodeSignalBase + int(s)
	}
	return ExitCodeSignalBase + 1
}
