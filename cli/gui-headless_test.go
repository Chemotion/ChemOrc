package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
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

func fakeSSHDFiles(files map[string]string) (func(string) ([]byte, error), func(string) ([]string, error)) {
	read := func(path string) ([]byte, error) {
		if content, ok := files[path]; ok {
			return []byte(content), nil
		}
		return nil, os.ErrNotExist
	}
	glob := func(pattern string) ([]string, error) {
		var found []string
		for path := range files {
			if ok, _ := filepath.Match(pattern, path); ok {
				found = append(found, path)
			}
		}
		return found, nil
	}
	return read, glob
}

// The port is the first one the server's configuration sets, in the files it
// includes too, and what a Match block sets for some connections only is
// not the port of the host.
func TestSSHDPortFollowsIncludeAndStopsAtMatch(t *testing.T) {
	for name, tc := range map[string]struct {
		files map[string]string
		want  int
	}{
		"none":             {map[string]string{"/etc/ssh/sshd_config": "# Port 2200\nPermitRootLogin no\n"}, 22},
		"no file":          {map[string]string{}, 22},
		"plain":            {map[string]string{"/etc/ssh/sshd_config": "Port 2222\n"}, 2222},
		"first wins":       {map[string]string{"/etc/ssh/sshd_config": "Port 2222\nPort 2223\n"}, 2222},
		"after match":      {map[string]string{"/etc/ssh/sshd_config": "Match User bob\n  Port 2200\n"}, 22},
		"before match":     {map[string]string{"/etc/ssh/sshd_config": "Port 2201\nMatch User bob\n  Port 2200\n"}, 2201},
		"included":         {map[string]string{"/etc/ssh/sshd_config": "Include /etc/ssh/sshd_config.d/*.conf\n", "/etc/ssh/sshd_config.d/10-port.conf": "Port 2300\n"}, 2300},
		"relative":         {map[string]string{"/etc/ssh/sshd_config": "Include sshd_config.d/*.conf\n", "/etc/ssh/sshd_config.d/10-port.conf": "Port 2301\n"}, 2301},
		"include then own": {map[string]string{"/etc/ssh/sshd_config": "Include /etc/ssh/sshd_config.d/*.conf\nPort 2400\n", "/etc/ssh/sshd_config.d/10-x.conf": "PasswordAuthentication no\n"}, 2400},
		"bad value":        {map[string]string{"/etc/ssh/sshd_config": "Port x\nPort 70000\nPort 2500\n"}, 2500},
	} {
		read, glob := fakeSSHDFiles(tc.files)
		if got := sshdPort("/etc/ssh/sshd_config", read, glob); got != tc.want {
			t.Errorf("%s: port = %d, want %d", name, got, tc.want)
		}
	}
}

// The connect command names the user running the server, or a placeholder;
// never root by guess.
func TestHeadlessSSHUserIsNeverGuessed(t *testing.T) {
	orig := currentUserName
	defer func() { currentUserName = orig }()
	currentUserName = func() string { return "alice" }
	if got := headlessSSHUser(); got != "alice" {
		t.Errorf("user = %q", got)
	}
	currentUserName = func() string { return "" }
	if got := headlessSSHUser(); got != "<USER>" {
		t.Errorf("user = %q", got)
	}
}

// The server stops with its terminal too, not only at Ctrl-C and SIGTERM.
func TestWatchShutdownSignalsAsksForTheEndingSignals(t *testing.T) {
	origNotify, origStop := signalNotify, signalStop
	t.Cleanup(func() { signalNotify, signalStop = origNotify, origStop })
	var asked []os.Signal
	signalNotify = func(_ chan<- os.Signal, sig ...os.Signal) { asked = sig }
	signalStop = func(chan<- os.Signal) {}
	watchShutdownSignals(func() {})()
	if !slices.Equal(asked, core.EndingSignals()) {
		t.Errorf("asked for %v, want %v", asked, core.EndingSignals())
	}
}
