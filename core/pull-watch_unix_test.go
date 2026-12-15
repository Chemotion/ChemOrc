//go:build !windows

package core

import (
	"bytes"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"
)

func watchFor(t *testing.T) *pullWatch {
	t.Helper()
	return &pullWatch{stop: func() {}, seen: map[string]bool{}, lastChange: time.Now().Add(-time.Hour)}
}

func (w *pullWatch) moved() bool { return time.Since(w.lastChange) < time.Minute }

func TestIsPull(t *testing.T) {
	for command, want := range map[string]bool{
		"pull a:1": true, "pull --platform linux/amd64 a:1": true, "compose -f a.yml pull": true, "compose pull --policy missing": true, "image pull a:1": true,
		"compose up -d": false, "compose build --pull": false, "run --pull never a": false, "volume ls": false,
	} {
		if got := isPull(strings.Fields(command)); got != want {
			t.Errorf("%s: %v", command, got)
		}
	}
}

// A display that is drawn again with another mark or time is no progress; a
// size that grows is, and so is unpacking.
func TestWhatCountsAsProgressOfAPull(t *testing.T) {
	for _, c := range []struct {
		first, then string
		want        bool
	}{
		{"\x1b[1A ⠋ eln Pulling   1.1s \n", "\x1b[1A ⠙ eln Pulling   1.2s \n", false},
		{" abc Downloading 1.049MB\n", " abc Downloading 1.049MB\n", false},
		{" abc Downloading 1.049MB\n", " abc Downloading 3.146MB\n", true},
		{"⠋ eln [⣿⣀] 12MB / 90MB Pulling 1.1s\n", "⠙ eln [⣿⣀] 13MB / 90MB Pulling 1.2s\n", true},
		{"abc: Extracting 1 s\r", "abc: Extracting 1 s\r", true},
		{"abc: Pulling fs layer\n", "\n\n", false},
		{"abc: Pulling fs layer\n", "half a li", false},
	} {
		w := watchFor(t)
		_, _ = w.Write([]byte(c.first))
		if !w.moved() {
			t.Errorf("%q is no progress", c.first)
		}
		w.lastChange = time.Now().Add(-time.Hour)
		_, _ = w.Write([]byte(c.then))
		if got := w.moved(); got != c.want {
			t.Errorf("%q after %q: %v", c.then, c.first, got)
		}
	}
}

// What `docker pull` drew, recorded: each state of a layer is one line.
func TestPlainPullLines(t *testing.T) {
	var out bytes.Buffer
	l := &plainPullLines{to: &out, seen: map[string]bool{}}
	drawn := "3.12: Pulling from library/python\r\n\r\n" +
		"\x1b[1A\x1b[2K\r34eb5116f7f2: Pulling fs layer \r\x1b[1B\x1b[1A\x1b[2K\r34eb5116f7f2: Downloading [====>      ]  872.4kB/2.676MB\r\x1b[1B" +
		"\x1b[1A\x1b[2K\r34eb5116f7f2: Downloading [=======>   ]  1.9MB/2.676MB\r\x1b[1B\x1b[1A\x1b[2K\r34eb5116f7f2: Extracting 1 s\r\x1b[1B" +
		"\x1b[1A\x1b[2K\r34eb5116f7f2: Pull complete \r\x1b[1BDigest: sha256:14cf\r\n"
	for _, piece := range strings.SplitAfter(drawn, "[") { // cut anywhere
		_, _ = l.Write([]byte(piece))
	}
	want := "3.12: Pulling from library/python\n34eb5116f7f2: Pulling fs layer\n34eb5116f7f2: Downloading\n34eb5116f7f2: Extracting\n34eb5116f7f2: Pull complete\nDigest: sha256:14cf\n"
	if out.String() != want {
		t.Errorf("%q\nwant\n%q", out.String(), want)
	}
}

// standInDocker puts a script in the engine's place.
func standInDocker(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(bin+"/"+Virtualizer, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	origConf := Conf
	t.Cleanup(func() { Conf = origConf })
	Conf = NewSafeViper()
}

func waitUntil(t *testing.T, what string, is func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !is(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

// A cancelled pull is interrupted, not killed, and is no failed command.
func TestCancelPull(t *testing.T) {
	if CancelPull() {
		t.Fatal("cancelled a pull that isn't there")
	}
	left := t.TempDir() + "/left-in-order"
	for _, args := range [][]string{{"pull", "a:1"}, {"compose", "pull"}} {
		_ = os.Remove(left)
		standInDocker(t, `trap 'touch `+left+`; exit 130' INT; echo "abc: Pulling fs layer"; while :; do sleep 0.05; done`)
		ended := make(chan error, 1)
		end := ProgressBegin()
		go func() { ended <- CallVirtualizerDir("", args) }()
		waitUntil(t, "the first line", func() bool { return len(CurrentProgress().Lines) > 0 })
		if pulling, stalled := PullState(); !pulling || !stalled.IsZero() {
			t.Errorf("%v: pulling %v, stalled %v", args, pulling, stalled)
		}
		if !CancelPull() {
			t.Errorf("%v: nothing to cancel", args)
		}
		err := <-ended
		end()
		if !errors.Is(err, ErrPullCancelled) {
			t.Errorf("%v: %v", args, err)
		}
		if _, err := os.Stat(left); err != nil {
			t.Errorf("%v: it was not interrupted: %v", args, err)
		}
		if pulling, _ := PullState(); pulling {
			t.Errorf("%v: still pulling", args)
		}
	}
}

func TestCtrlCCancelsThePull(t *testing.T) {
	var caught chan<- os.Signal
	t.Cleanup(func() { interruptNotify, interruptStop = signal.Notify, signal.Stop })
	ready := make(chan struct{})
	interruptNotify = func(c chan<- os.Signal, _ ...os.Signal) { caught = c; close(ready) }
	interruptStop = func(chan<- os.Signal) {}
	standInDocker(t, `trap 'exit 130' INT; while :; do sleep 0.05; done`)
	ended := make(chan error, 1)
	go func() { ended <- CallVirtualizerDir("", []string{"compose", "pull"}) }()
	<-ready
	time.Sleep(200 * time.Millisecond) // the script sets its trap
	caught <- syscall.SIGINT
	if err := <-ended; !errors.Is(err, ErrPullCancelled) {
		t.Errorf("%v", err)
	}
}

// A pull that stands still is said once, goes on, and ends well.
func TestStalledPullIsSaidAndGoesOn(t *testing.T) {
	origAfter, origEvery, origNotify := pullStallAfter, pullCheckEvery, NotifyUI
	t.Cleanup(func() { pullStallAfter, pullCheckEvery, NotifyUI = origAfter, origEvery, origNotify })
	pullStallAfter, pullCheckEvery = 200*time.Millisecond, 10*time.Millisecond
	said := make(chan string, 20)
	NotifyUI = func(level, msg string) {
		if level == "warn" {
			said <- msg
		}
	}
	goOn := t.TempDir() + "/go-on"
	standInDocker(t, `echo " abc Downloading 1MB"; while [ ! -e `+goOn+` ]; do sleep 0.02; done; echo " abc Download complete"`)
	ended := make(chan error, 1)
	go func() { ended <- CallVirtualizerDir("", []string{"compose", "pull"}) }()
	waitUntil(t, "the standstill", func() bool { _, since := PullState(); return !since.IsZero() })
	time.Sleep(100 * time.Millisecond)
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil {
		t.Errorf("it did not go on: %v", err)
	}
	if n := len(said); n != 1 {
		t.Fatalf("said %d times", n)
	}
	if msg := <-said; !strings.Contains(msg, "check the network; Ctrl-C to stop") {
		t.Errorf("%q", msg)
	}
}

func TestPullMissing(t *testing.T) {
	origImages, origPresent, origCall, origConf := ComposeImages, imagePresent, CallVirtualizerDir, Conf
	t.Cleanup(func() {
		ComposeImages, imagePresent, CallVirtualizerDir, Conf = origImages, origPresent, origCall, origConf
	})
	Conf = NewSafeViper()
	var calls []string
	CallVirtualizerDir = func(dir string, args []string) error {
		calls = append(calls, dir+": "+strings.Join(args, " "))
		return ErrPullCancelled
	}
	imagePresent = func(image string) bool { return image == "here:1" }
	list, listErr := []string{"here:1"}, error(nil)
	ComposeImages = func(string) ([]string, error) { return list, listErr }
	if err := PullMissing("x", "d"); err != nil || calls != nil {
		t.Errorf("all images are here: %v, %v", err, calls)
	}
	list, listErr = nil, errors.New("no compose file")
	if err := PullMissing("x", "d"); err != nil || calls != nil {
		t.Errorf("compose doesn't know: %v, %v", err, calls)
	}
	list, listErr = []string{"here:1", "new:2"}, nil
	if err := PullMissing("x", "d"); !errors.Is(err, ErrPullCancelled) || len(calls) != 1 || calls[0] != "d: compose pull --policy missing --ignore-buildable" {
		t.Errorf("%v, %v", err, calls)
	}
	Conf.Set(JoinKey(StateWord, "airgap"), true)
	calls = nil
	if err := PullMissing("x", "d"); err != nil || calls != nil {
		t.Errorf("air-gapped: %v, %v", err, calls)
	}
}
