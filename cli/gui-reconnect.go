package cli

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// tunnelProcess is a running SSH tunnel as superviseTunnel sees it.
type tunnelProcess interface {
	// Wait returns once the tunnel has ended, with why.
	Wait() error
	// Kill ends the tunnel; it is safe to call after it has ended.
	Kill()
}

// sshTunnel is an ssh process that forwards the local port.
type sshTunnel struct {
	cmd    *exec.Cmd
	said   *errorText
	ended  chan struct{}
	result error
}

// startSSHTunnel starts ssh with args. A first connection may ask for a
// password on the terminal (interactive); a reconnection never does.
func startSSHTunnel(args []string, interactive bool) (*sshTunnel, error) {
	cmd := sshTunnelCommand("ssh", args...)
	if interactive {
		cmd.Stdin = os.Stdin
		if !quietMode() {
			cmd.Stdout = os.Stdout
		}
	}
	t := &sshTunnel{cmd: cmd, said: keepErrorText(cmd), ended: make(chan struct{})}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		t.result = t.said.explain(cmd.Wait())
		close(t.ended)
	}()
	return t, nil
}

func (t *sshTunnel) Wait() error { <-t.ended; return t.result }

func (t *sshTunnel) Kill() {
	if t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
}

// redialTunnel is the function superviseTunnel calls to bring the tunnel up
// again, on the same local port. It never asks for a password: ssh runs in
// batch mode, so a login that needs one fails instead of waiting on a
// terminal nobody watches. The tunnel counts as up when the local port
// answers: ssh binds it only once it is connected, so a link that swallows
// everything is not mistaken for a reconnection. It gives up, and ends the
// new ssh, after limit or when done closes.
func redialTunnel(args []string, localPort int, limit time.Duration, done <-chan struct{}) func() (tunnelProcess, error) {
	batch := append([]string{"-o", "BatchMode=yes"}, args...)
	address := net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort))
	return func() (tunnelProcess, error) {
		t, err := startSSHTunnel(batch, false)
		if err != nil {
			return nil, err
		}
		giveUp := func(why error) (tunnelProcess, error) {
			t.Kill()
			<-t.ended
			return nil, why
		}
		deadline := time.NewTimer(limit)
		defer deadline.Stop()
		poll := time.NewTicker(core.GUIReconnectPollInterval)
		defer poll.Stop()
		for {
			select {
			case <-t.ended:
				return nil, t.result
			case <-done:
				return giveUp(errors.New("the client is leaving"))
			case <-deadline.C:
				return giveUp(fmt.Errorf("the tunnel did not come up within %s", limit))
			case <-poll.C:
				if conn, errDial := net.DialTimeout("tcp", address, core.GUIReconnectPollInterval); errDial == nil {
					_ = conn.Close()
					return t, nil
				}
			}
		}
	}
}

// superviseTunnel keeps the tunnel up until done closes: when it ends (a
// dead link is found by ssh's keep-alives, or the network changed) it says so,
// then tries redial again and again, pausing first and then twice as long
// after each failure, never longer than core.GUIReconnectMaxPause, and says
// when it is back. reconnecting is true from the loss until then. pause waits
// for the time or until done closes, and returns false for the latter.
// current is killed on the way out.
func superviseTunnel(done <-chan struct{}, current tunnelProcess, redial func() (tunnelProcess, error),
	reconnecting *atomic.Bool, pause func(time.Duration, <-chan struct{}) bool, lost, back func()) {
	for {
		ended := make(chan error, 1)
		go func(p tunnelProcess) { ended <- p.Wait() }(current)
		select {
		case <-done:
			current.Kill()
			<-ended
			return
		case err := <-ended:
			core.ZLog.Debug().Err(err).Msg("The SSH tunnel ended; reconnecting it")
		}
		reconnecting.Store(true)
		lost()
		wait := core.GUIReconnectFirstPause
		for attempt := 1; ; attempt++ {
			if !pause(wait, done) {
				return
			}
			p, err := redial()
			if err == nil {
				select {
				case <-done:
					p.Kill()
					_ = p.Wait()
					return
				default:
				}
				current = p
				core.ZLog.Debug().Int("attempts", attempt).Msg("The SSH tunnel is up again")
				break
			}
			core.ZLog.Debug().Err(err).Int("attempt", attempt).Dur("next_pause", min(wait*2, core.GUIReconnectMaxPause)).Msg("Could not reconnect the SSH tunnel yet")
			wait = min(wait*2, core.GUIReconnectMaxPause)
		}
		reconnecting.Store(false)
		back()
	}
}

// sleepUnlessDone waits d; false when done closed first.
func sleepUnlessDone(d time.Duration, done <-chan struct{}) bool {
	select {
	case <-done:
		return false
	case <-time.After(d):
		return true
	}
}

// deadLinkTolerance is the watcher's answer to "may the dashboard stay silent
// this long": always while the tunnel is being brought back, and for the
// grace after that counted from the moment it was back, so a long outage does
// not use up the grace of the reconnected tunnel.
func deadLinkTolerance(reconnecting *atomic.Bool) func(time.Duration) bool {
	var lastReconnecting time.Time
	return func(silent time.Duration) bool {
		if reconnecting.Load() {
			lastReconnecting = time.Now()
			return true
		}
		if !lastReconnecting.IsZero() {
			silent = min(silent, time.Since(lastReconnecting))
		}
		return silent < core.GUIDeadLinkGrace
	}
}
