package cli

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// fakeTunnel ends when end is called.
type fakeTunnel struct {
	ended  chan struct{}
	once   sync.Once
	killed atomic.Bool
	waited atomic.Bool
}

func newFakeTunnel() *fakeTunnel { return &fakeTunnel{ended: make(chan struct{})} }
func (f *fakeTunnel) end()       { f.once.Do(func() { close(f.ended) }) }
func (f *fakeTunnel) Wait() error {
	<-f.ended
	f.waited.Store(true)
	return errors.New("connection lost")
}
func (f *fakeTunnel) Kill() { f.killed.Store(true); f.end() }

// A tunnel that ends is brought up again, on growing pauses that stop at the
// longest one; the user is told once when it is lost and once when it is
// back; the loss of the link twice is handled twice.
func TestSuperviseTunnelReconnects(t *testing.T) {
	first := newFakeTunnel()
	var mu sync.Mutex
	var pauses []time.Duration
	var said []string
	failures := 7 // attempts that fail before one works
	var tunnels []*fakeTunnel
	var reconnecting atomic.Bool
	redial := func() (tunnelProcess, error) {
		mu.Lock()
		defer mu.Unlock()
		if failures > 0 {
			failures--
			return nil, errors.New("no route to host")
		}
		f := newFakeTunnel()
		tunnels = append(tunnels, f)
		return f, nil
	}
	pause := func(d time.Duration, done <-chan struct{}) bool {
		mu.Lock()
		pauses = append(pauses, d)
		mu.Unlock()
		return true
	}
	say := func(s string) func() {
		return func() {
			mu.Lock()
			said = append(said, s)
			mu.Unlock()
		}
	}
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		superviseTunnel(done, first, redial, &reconnecting, pause, say("lost"), say("back"))
		close(finished)
	}()

	first.end() // the link dies
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(tunnels) == 1 && !reconnecting.Load() })
	mu.Lock()
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
	if len(pauses) != len(want) {
		t.Fatalf("pauses %v, want %v", pauses, want)
	}
	for i := range want {
		if pauses[i] != want[i] {
			t.Errorf("pauses %v, want %v", pauses, want)
			break
		}
	}
	if len(said) != 2 || said[0] != "lost" || said[1] != "back" {
		t.Errorf("said %v", said)
	}
	pauses = nil
	second := tunnels[0]
	mu.Unlock()

	second.end() // the network changes again; this time the first attempt works
	waitFor(t, func() bool { mu.Lock(); defer mu.Unlock(); return len(tunnels) == 2 && !reconnecting.Load() })
	mu.Lock()
	if len(pauses) != 1 || pauses[0] != core.GUIReconnectFirstPause {
		t.Errorf("after a second loss the pauses are %v", pauses)
	}
	if len(said) != 4 {
		t.Errorf("said %v", said)
	}
	last := tunnels[1]
	mu.Unlock()

	close(done)
	<-finished
	if !last.killed.Load() {
		t.Error("the tunnel was left running when the client ended")
	}
}

// The client ending during a pause stops the supervisor, without another attempt.
func TestSuperviseTunnelStopsDuringThePause(t *testing.T) {
	first := newFakeTunnel()
	var reconnecting atomic.Bool
	attempts := 0
	done := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		superviseTunnel(done, first, func() (tunnelProcess, error) { attempts++; return nil, errors.New("x") }, &reconnecting,
			func(d time.Duration, done <-chan struct{}) bool { return false }, func() {}, func() {})
		close(finished)
	}()
	first.end()
	<-finished
	if attempts != 0 {
		t.Errorf("%d attempts after the client ended", attempts)
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatal("timed out")
}

// While the tunnel is being brought back, silence from the dashboard is not
// the end of the session; once it is not being brought back and the grace is
// over, it is.
func TestWatchRemoteGUIToleratesALostTunnel(t *testing.T) {
	var reconnecting atomic.Bool
	reconnecting.Store(true)
	calls := 0
	tolerate := func(silent time.Duration) bool { return reconnecting.Load() }
	err := watchRemoteGUI(make(chan struct{}), func() (int, error) {
		calls++
		switch {
		case calls == 1:
			return 200, nil
		case calls < 6:
			return 0, errors.New("EOF")
		case calls == 6:
			reconnecting.Store(false) // back: the next failure ends the watch
			return 200, nil
		}
		return 0, errors.New("EOF")
	}, time.Millisecond, time.Hour, tolerate)
	if err != nil || calls != 7 {
		t.Errorf("err %v after %d probes, want the watch to end at the 7th", err, calls)
	}
}

// interruptAfter returns arm, which makes the process receive SIGINT d later
// (once, the first time it is called), and stop, which cancels it. A fake
// tunnel arms it when it is made: the connection is then up, and the command
// has installed its signal handler.
func interruptAfter(d time.Duration) (arm, stop func()) {
	var once sync.Once
	cancel := make(chan struct{})
	arm = func() {
		once.Do(func() {
			go func() {
				select {
				case <-time.After(d):
					if p, err := os.FindProcess(os.Getpid()); err == nil {
						_ = p.Signal(os.Interrupt)
					}
				case <-cancel:
				}
			}()
		})
	}
	return arm, func() { close(cancel) }
}

// stubSSHProcess makes startSSHTunnel run a harmless process that lives
// until it is killed.
func stubSSHProcess(t *testing.T) {
	t.Helper()
	orig := sshTunnelCommand
	t.Cleanup(func() { sshTunnelCommand = orig })
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd { return exec.Command("sleep", "30") }
}

// A new ssh counts as the tunnel only once the local port answers.
func TestRedialTunnelWaitsForThePort(t *testing.T) {
	stubSSHProcess(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	p, err := redialTunnel(nil, port, 5*time.Second, make(chan struct{}))()
	if err != nil {
		t.Fatalf("redial with the port answering: %v", err)
	}
	p.Kill()
	_ = p.Wait()
}

// A link that never lets the port come up is not reported as reconnected,
// and the ssh started for it is ended and reaped.
func TestRedialTunnelGivesUpWhenThePortNeverAnswers(t *testing.T) {
	stubSSHProcess(t)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close() // nothing listens there now
	if p, err := redialTunnel(nil, port, 300*time.Millisecond, make(chan struct{}))(); err == nil {
		p.Kill()
		t.Fatal("redial reported the tunnel up with the port closed")
	}
}

// Leaving while a new ssh is coming up ends it at once.
func TestRedialTunnelStopsWhenTheClientLeaves(t *testing.T) {
	stubSSHProcess(t)
	done := make(chan struct{})
	close(done)
	start := time.Now()
	if p, err := redialTunnel(nil, 1, time.Hour, done)(); err == nil {
		p.Kill()
		t.Fatal("redial succeeded although the client left")
	}
	if time.Since(start) > 5*time.Second {
		t.Error("redial did not stop at once")
	}
}

// After a long outage the reconnected tunnel gets the whole grace again.
func TestDeadLinkToleranceCountsFromTheReconnection(t *testing.T) {
	var reconnecting atomic.Bool
	tolerate := deadLinkTolerance(&reconnecting)
	reconnecting.Store(true)
	if !tolerate(10 * time.Minute) {
		t.Fatal("silence while reconnecting must be tolerated")
	}
	reconnecting.Store(false)
	if !tolerate(10 * time.Minute) {
		t.Error("the grace must start when the tunnel is back, not at the first silence")
	}
}

// A tunnel that came up as the client left is waited for, not left behind.
func TestSuperviseTunnelReapsATunnelThatCameUpAsTheClientLeft(t *testing.T) {
	first := newFakeTunnel()
	done := make(chan struct{})
	late := newFakeTunnel()
	var reconnecting atomic.Bool
	finished := make(chan struct{})
	go func() {
		superviseTunnel(done, first, func() (tunnelProcess, error) {
			close(done)
			return late, nil
		}, &reconnecting, func(time.Duration, <-chan struct{}) bool { return true }, func() {}, func() {})
		close(finished)
	}()
	first.end()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("superviseTunnel did not return")
	}
	if !late.killed.Load() || !late.waited.Load() {
		t.Errorf("late tunnel killed=%v waited=%v, want both", late.killed.Load(), late.waited.Load())
	}
}
