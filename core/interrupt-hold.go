package core

import (
	"errors"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

// InterruptedError is why a held operation stopped: this process got Signal.
type InterruptedError struct{ Signal os.Signal }

func (e *InterruptedError) Error() string { return "interrupted by the signal " + e.Signal.String() }

// ExitCode is what the run ends with: ExitCodeSignalBase plus the signal.
func (e *InterruptedError) ExitCode() int { return exitCodeOfSignal(e.Signal) }

// held are the operations that must not be cut off (HoldInterrupt).
var held = struct {
	sync.Mutex
	running []*string     // what runs, outermost first
	stop    func()        // ends the watch for signals
	idle    chan struct{} // closed when the last one ended
	signal  os.Signal     // the first one caught; stays for the rest of the run
}{}

// HoldInterrupt keeps SIGINT, SIGTERM and SIGHUP from ending the process
// while an operation runs that has to undo what it began: one that stopped
// halfway would leave an instance renamed, half restored or without its
// services. what names the operation ("restore of m").
//
// The signal is remembered instead. The operation asks for it between two
// steps (Interrupted) and returns that error, so it fails into its own undo
// like any other failure. Defer the returned function with the operation's
// error before anything that undoes is deferred, so that it runs after it:
//
//	defer core.HoldInterrupt("restore of m")(&err)
//
// It reports a step that failed because Ctrl-C ended its command as the
// interrupt it was. A running command is not ended: it gets a Ctrl-C of the
// terminal itself, and after a SIGTERM it finishes. Held operations nest and
// may run side by side (the dashboard).
func HoldInterrupt(what string) (release func(err *error)) {
	name := &what
	held.Lock()
	held.running = append(held.running, name)
	if len(held.running) == 1 {
		held.stop, held.idle = watchHeld(), make(chan struct{})
	}
	held.Unlock()
	return func(err *error) {
		held.Lock()
		for i, running := range held.running {
			if running == name {
				held.running = append(held.running[:i], held.running[i+1:]...)
				break
			}
		}
		stop, idle := held.stop, held.idle
		if len(held.running) > 0 {
			stop = nil
		} else {
			held.stop = nil
		}
		held.Unlock()
		if stop != nil {
			stop() // waits for the watcher, which locks held
			close(idle)
		}
		interrupted := Interrupted()
		var already *InterruptedError
		if interrupted != nil && *err != nil && !errors.As(*err, &already) && !errors.Is(*err, ErrPullCancelled) {
			*err = ToError("%w: %w", interrupted, *err)
		}
	}
}

// hangupIgnored: this process was started to survive its terminal (nohup).
// Read before anything asks for the signal, which ends the ignoring.
var hangupIgnored = signal.Ignored(syscall.SIGHUP)

// EndingSignals are the signals that end this run: Ctrl-C, SIGTERM and, unless
// it was started to survive that, the end of its terminal.
func EndingSignals() []os.Signal {
	if hangupIgnored {
		return []os.Signal{os.Interrupt, syscall.SIGTERM}
	}
	return []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}
}

// undoing counts the undos that run (Undoing).
var undoing atomic.Int32

// Undoing runs undo, which takes a held operation back. What it starts again
// is waited for as usual, also when a signal is why it runs (StopWaiting).
func Undoing(undo func() error) error {
	undoing.Add(1)
	defer undoing.Add(-1)
	return undo()
}

// StopWaiting reports whether a signal ends a wait for a service: not while
// an undo runs, which needs the service as much as the operation did.
func StopWaiting() bool { return undoing.Load() == 0 && Interrupted() != nil }

// watchHeld remembers the signals that come until stop is called.
func watchHeld() (stop func()) {
	sigs, done, ended := make(chan os.Signal, 1), make(chan struct{}), make(chan struct{})
	interruptNotify(sigs, EndingSignals()...)
	Go(func() {
		defer close(ended)
		for {
			select {
			case sig := <-sigs:
				held.Lock()
				first, what := held.signal == nil, heldNames()
				if first {
					held.signal = sig
				}
				held.Unlock()
				if first {
					LogWarn(nil, "Interrupted by the signal %s during the %s. What was begun is finished or undone first; please wait.", sig, what)
				} else {
					LogInfo("Still finishing or undoing the %s; please wait.", what)
				}
			case <-done:
				return
			}
		}
	})
	return func() {
		interruptStop(sigs)
		close(done)
		<-ended
	}
}

// heldNames lists what runs; held is locked.
func heldNames() string {
	names := make([]string, 0, len(held.running))
	for _, name := range held.running {
		names = append(names, *name)
	}
	return strings.Join(names, ", ")
}

// Interrupted returns the *InterruptedError of a signal that came during a
// held operation of this run, else nil.
func Interrupted() error {
	held.Lock()
	defer held.Unlock()
	if held.signal == nil {
		return nil
	}
	return &InterruptedError{Signal: held.signal}
}

// holding reports whether a held operation runs.
func holding() bool {
	held.Lock()
	defer held.Unlock()
	return len(held.running) > 0
}

// WaitForHeld returns when no held operation runs any more: a dashboard that
// stops lets them finish, or undo themselves after a signal.
func WaitForHeld() {
	held.Lock()
	what, idle := heldNames(), held.idle
	held.Unlock()
	if what == "" {
		return
	}
	LogInfo("Waiting for the %s to end before stopping.", what)
	<-idle
}

// ForgetInterrupt forgets a caught signal: for tests, whose process goes on
// after one.
func ForgetInterrupt() {
	held.Lock()
	defer held.Unlock()
	held.signal = nil
}
