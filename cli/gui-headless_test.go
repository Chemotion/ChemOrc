package cli

import (
	"errors"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"
)

// The headless server's signal watcher: a signal shuts the server down; once
// the server stops, stop() unregisters the channel (signal.Stop) and the
// watching goroutine ends instead of blocking on the channel forever.
func TestWatchShutdownSignalsStopsAndEnds(t *testing.T) {
	origNotify, origStop := signalNotify, signalStop
	t.Cleanup(func() { signalNotify, signalStop = origNotify, origStop })
	var notified, stopped []chan<- os.Signal
	var sigChan chan<- os.Signal
	signalNotify = func(c chan<- os.Signal, sig ...os.Signal) { notified = append(notified, c); sigChan = c }
	signalStop = func(c chan<- os.Signal) { stopped = append(stopped, c) }

	shutdowns := make(chan struct{}, 2)
	stop := watchShutdownSignals(func() { shutdowns <- struct{}{} })
	if len(notified) != 1 {
		t.Fatalf("%d signal channels registered, want 1", len(notified))
	}

	// a signal reaches the shutdown
	sigChan <- syscall.SIGTERM
	select {
	case <-shutdowns:
	case <-time.After(2 * time.Second):
		t.Fatal("a signal did not shut the server down")
	}

	// stop unregisters the channel and waits for the goroutine to end
	ended := make(chan struct{})
	go func() { stop(); close(ended) }()
	select {
	case <-ended:
	case <-time.After(2 * time.Second):
		t.Fatal("stop did not return: the watching goroutine is still blocked")
	}
	if !slices.Contains(stopped, notified[0]) {
		t.Error("the signal channel was not stopped")
	}
	select {
	case <-shutdowns:
		t.Error("the server was shut down again after stop")
	default:
	}
}

// With no signal at all, stop() alone ends the goroutine and does not shut
// the server down.
func TestWatchShutdownSignalsStopWithoutSignal(t *testing.T) {
	origNotify, origStop := signalNotify, signalStop
	t.Cleanup(func() { signalNotify, signalStop = origNotify, origStop })
	signalNotify = func(c chan<- os.Signal, sig ...os.Signal) {}
	stoppedCalls := 0
	signalStop = func(c chan<- os.Signal) { stoppedCalls++ }

	shutDown := false
	stop := watchShutdownSignals(func() { shutDown = true })
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("stop did not return")
	}
	if stoppedCalls != 1 || shutDown {
		t.Errorf("signalStop calls = %d, shutDown = %v; want 1, false", stoppedCalls, shutDown)
	}
}

func TestHeadlessHostName(t *testing.T) {
	origHost, origLookup := osHostname, lookupCanonicalName
	t.Cleanup(func() { osHostname, lookupCanonicalName = origHost, origLookup })
	osHostname = func() (string, error) { return "server1", nil }
	lookupCanonicalName = func(string) (string, error) { return "server1.example.org.", nil }
	if got := headlessHostName(); got != "server1.example.org" {
		t.Errorf("fully qualified name = %q", got)
	}
	lookupCanonicalName = func(string) (string, error) { return "", errors.New("no such host") }
	if got := headlessHostName(); got != "server1" {
		t.Errorf("unresolvable name = %q, want the plain host name", got)
	}
	osHostname = func() (string, error) { return "", errors.New("no hostname") }
	if got := headlessHostName(); got != "<SERVER_NAME>" {
		t.Errorf("no name = %q", got)
	}
}
