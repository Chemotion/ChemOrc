package core

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// ErrPullCancelled is what a download of images that was stopped on request
// ends with: Ctrl-C in a terminal, CancelPull from the dashboard. Whoever
// started the download stops there, before it changes anything.
var ErrPullCancelled = errors.New("the download was cancelled")

// pullWatch follows one running download: it notices when nothing moves any
// more, and it can end it.
type pullWatch struct {
	mu         sync.Mutex
	stop       context.CancelFunc
	cancelled  bool
	stalled    bool
	lastChange time.Time
	seen       map[string]bool // what it showed so far
	rest       []byte
	fromDash   bool // the dashboard waits for it
}

var (
	pullMu      sync.Mutex
	currentPull *pullWatch // nil while nothing is downloaded
)

// isPull says whether args only download images.
func isPull(args []string) bool {
	words := strings.Fields(CommandOp(Virtualizer, args))
	return len(words) > 1 && words[len(words)-1] == "pull" && slices.Contains([]string{"pull", "image", "compose"}, words[1])
}

// startPullWatch returns the context a download runs in and its watch. end
// must be called when it is over. An interrupt of this process ends the
// download, not the process: what started it cleans up and stops.
func startPullWatch(command string) (ctx context.Context, w *pullWatch, end func()) {
	ctx, stop := context.WithCancel(context.Background())
	w = &pullWatch{stop: stop, lastChange: time.Now(), seen: map[string]bool{}, fromDash: progressFollowed()}
	pullMu.Lock()
	currentPull = w
	pullMu.Unlock()

	signals := make(chan os.Signal, 1)
	interruptNotify(signals, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	finished := make(chan struct{})
	Go(func() {
		defer close(finished)
		tick := time.NewTicker(pullCheckEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case sig := <-signals:
				LogInfo("Stopping the download (%s).", sig)
				w.cancel()
			case <-tick.C:
				w.check(command)
			}
		}
	})
	return ctx, w, func() {
		interruptStop(signals)
		close(done)
		<-finished
		pullMu.Lock()
		if currentPull == w {
			currentPull = nil
		}
		pullMu.Unlock()
		stop()
	}
}

// The seams of the watch, replaced in tests.
var (
	pullStallAfter = PullStallAfter
	pullCheckEvery = 5 * time.Second
)

// CancelPull ends the download that runs now; false when there is none.
func CancelPull() bool {
	pullMu.Lock()
	w := currentPull
	pullMu.Unlock()
	if w == nil {
		return false
	}
	LogInfo("Stopping the download, as asked in the dashboard.")
	w.cancel()
	return true
}

// PullState says whether images are downloaded now, and since when nothing
// has moved: zero while something does.
func PullState() (pulling bool, stalledSince time.Time) {
	pullMu.Lock()
	w := currentPull
	pullMu.Unlock()
	if w == nil {
		return false, time.Time{}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cancelled {
		return false, time.Time{}
	}
	if w.stalled {
		return true, w.lastChange
	}
	return true, time.Time{}
}

func (w *pullWatch) cancel() {
	w.mu.Lock()
	w.cancelled = true
	w.mu.Unlock()
	w.stop()
}

func (w *pullWatch) wasCancelled() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.cancelled
}

// check says once that nothing has moved for pullStallAfter. The download
// goes on: the network may come back.
func (w *pullWatch) check(command string) {
	w.mu.Lock()
	still := time.Since(w.lastChange)
	say := !w.stalled && !w.cancelled && still >= pullStallAfter
	if say {
		w.stalled = true
	}
	w.mu.Unlock()
	if !say {
		return
	}
	how := "Ctrl-C to stop"
	if w.fromDash {
		how = PullCancelLabel + " to stop"
	}
	ZLog.Debug().Str("command", command).Msg("The download stands still")
	LogWarn(nil, "The download shows no progress for %d min — check the network; %s.", int(still.Minutes()), how)
}

// pullTicks are what a display changes while nothing moves: its marks and
// the time that runs at the end of a line.
var pullTicks = regexp.MustCompile(`[\x{2800}-\x{28FF}✔✘✓!]|\s\d+(?:\.\d+)?s\s*$`)

// Write takes what the download prints. Only a line it has not shown yet is
// progress: a display draws the others again. Unpacking needs no network and
// always counts.
func (w *pullWatch) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.rest = append(w.rest, p...)
	for {
		i := bytes.IndexAny(w.rest, "\r\n")
		if i < 0 {
			break
		}
		w.line(string(w.rest[:i]))
		w.rest = w.rest[i+1:]
	}
	if len(w.rest) > ProgressLineBytes*10 { // no end of a line to come
		w.rest = nil
	}
	return len(p), nil
}

func (w *pullWatch) line(text string) {
	text = terminalCodes.ReplaceAllString(text, "")
	text = strings.TrimSpace(pullTicks.ReplaceAllString(text, ""))
	if text == "" || (w.seen[text] && !strings.Contains(text, "Extracting")) {
		return
	}
	if len(w.seen) >= PullLinesSeen {
		clear(w.seen)
	}
	w.seen[text] = true
	w.lastChange = time.Now()
	if w.stalled {
		w.stalled = false
		ZLog.Info().Msg("The download moves again")
	}
}

// pullCommand is the command of a download: ending ctx interrupts it, so
// that it can leave Docker in order, and kills it after PullCancelGrace.
func pullCommand(ctx context.Context, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, Virtualizer, args...)
	cmd.Cancel = func() error {
		if err := cmd.Process.Signal(os.Interrupt); err != nil {
			return cmd.Process.Kill() // Windows has no interrupt for another process
		}
		return nil
	}
	cmd.WaitDelay = PullCancelGrace
	return cmd
}

// pullLayerBar is what `docker pull` draws of a layer in work.
var pullLayerBar = regexp.MustCompile(`^([0-9a-f]{6,}: (?:Downloading|Extracting|Verifying Checksum|Waiting)).*$`)

// plainPullLines passes on what `docker pull` draws as lines: every state of
// a layer once, without codes and bars. Without a terminal it would not say
// how far a layer is, and a slow one would look like one that stands still.
type plainPullLines struct {
	to   io.Writer
	rest []byte
	seen map[string]bool
}

func (l *plainPullLines) Write(p []byte) (int, error) {
	l.rest = append(l.rest, p...)
	for {
		i := bytes.IndexAny(l.rest, "\r\n")
		if i < 0 {
			return len(p), nil
		}
		line := strings.TrimSpace(terminalCodes.ReplaceAllString(string(l.rest[:i]), ""))
		l.rest = l.rest[i+1:]
		if m := pullLayerBar.FindStringSubmatch(line); m != nil {
			line = m[1]
		}
		if line != "" && !l.seen[line] {
			l.seen[line] = true
			_, _ = io.WriteString(l.to, line+"\n")
		}
	}
}

// ComposeImages lists the images the compose project in dir uses, as compose
// reads its files. A test that wants some sets it: it never asks the real
// engine, whose answer depends on the machine.
var ComposeImages = func(dir string) ([]string, error) {
	if testing.Testing() {
		return nil, nil
	}
	out, err := ExecCommandDir(dir, nil, Virtualizer, "compose", "config", "--images")
	return strings.Fields(string(out)), err
}

// PullMissing downloads the images of the compose project in dir that are
// not on this host, before `compose up` would do it: up can't be stopped
// without leaving half of its work. Which images those are, compose says;
// when it can't, up is left to say what is wrong.
func PullMissing(givenName, dir string) error {
	if DryRun() || Airgapped() {
		return nil
	}
	images, err := ComposeImages(dir)
	if err != nil {
		LogDebugErr(err, "Could not list the images of the compose project in %s", dir)
		return nil
	}
	missing := MissingImages(images)
	if len(missing) == 0 {
		return nil
	}
	LogDecision(givenName, "images").Strs("missing", missing).Str("choice", "download").Msgf("%d image(s) are not on this computer yet", len(missing))
	timed := TimeStep(givenName, "pull")
	err = CallVirtualizerDir(dir, []string{"compose", "pull", "--policy", "missing", "--ignore-buildable"})
	timed(err)
	return err
}
