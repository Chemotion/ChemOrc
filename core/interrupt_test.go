package core

import (
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
)

type interruptSink struct{ lines []string }

func (s *interruptSink) Write(p []byte) (int, error) {
	s.lines = append(s.lines, string(p))
	return len(p), nil
}

// An interrupted run leaves one warn line naming the signal, the operation
// and the reference, runs the clean-up and exits with 128 + the signal.
func TestHandleInterrupt_LogsAndCleansUp(t *testing.T) {
	sink := &interruptSink{}
	orig, origLevel, origNotify := ZLog, zerolog.GlobalLevel(), NotifyUI
	t.Cleanup(func() { ZLog, NotifyUI = orig, origNotify; zerolog.SetGlobalLevel(origLevel) })
	zerolog.SetGlobalLevel(zerolog.TraceLevel)
	ZLog = zerolog.New(sink)
	NotifyUI = func(string, string) {}

	pop := PushOp("op1")
	defer pop()
	var cleaned atomic.Bool
	code := HandleInterrupt(syscall.SIGTERM, "snapshot of m", func() { cleaned.Store(true) })
	if code != ExitCodeSignalBase+int(syscall.SIGTERM) {
		t.Errorf("exit code = %d", code)
	}
	if !cleaned.Load() {
		t.Error("clean-up did not run")
	}
	joined := strings.Join(sink.lines, "")
	for _, want := range []string{`"level":"warn"`, "Interrupted by terminated during snapshot of m", "/op1"} {
		if !strings.Contains(joined, want) {
			t.Errorf("log lacks %q: %s", want, joined)
		}
	}
}

// The watcher reacts to a signal by exiting, and stops watching on stop().
func TestOnInterrupt_ExitsOnSignal(t *testing.T) {
	var ch chan<- os.Signal
	oN, oS, oE, origNotify := interruptNotify, interruptStop, interruptExit, NotifyUI
	t.Cleanup(func() { interruptNotify, interruptStop, interruptExit, NotifyUI = oN, oS, oE, origNotify })
	interruptNotify = func(c chan<- os.Signal, _ ...os.Signal) { ch = c }
	interruptStop = func(chan<- os.Signal) {}
	exited := make(chan int, 1)
	interruptExit = func(code int) { exited <- code }
	NotifyUI = func(string, string) {}

	stop := OnInterrupt("test", nil)
	ch <- os.Interrupt
	if code := <-exited; code != ExitCodeSignalBase+int(syscall.SIGINT) {
		t.Errorf("exit code = %d", code)
	}
	stop()
	stop()
}
