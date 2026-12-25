//go:build !windows

package proxy

import (
	"errors"
	"io"
	"os"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// A signal while a changed proxy starts doesn't end chemOrc halfway: the
// change is finished, or taken back when the new proxy fails.
func TestASignalDuringTheStartLeavesAProxyThatWorks(t *testing.T) {
	for name, c := range map[string]struct {
		state string
		want  []string
	}{
		"the new proxy runs":  {"running 0", []string{"traefik"}},
		"the new proxy fails": {"restarting 1", []string{"traefik", "nginx"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(core.ForgetInterrupt)
			s := newStartScene(t)
			configured(t, "nginx", 8080)
			if err := StartProxy(); err != nil {
				t.Fatal(err)
			}
			configured(t, "traefik", 8081)
			s.ups, s.states["traefik"] = nil, c.state
			answer, sent := core.ExecCommand, false
			core.ExecCommand = func(in io.Reader, name string, args ...string) ([]byte, error) {
				if args[0] == "inspect" && !sent {
					sent = true
					if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
						t.Fatal(err)
					}
					for range 400 {
						if core.Interrupted() != nil {
							break
						}
						time.Sleep(5 * time.Millisecond)
					}
				}
				return answer(in, name, args...)
			}
			err := StartProxy()
			if core.Interrupted() == nil {
				t.Fatal("the signal was not noticed")
			}
			if failed := len(c.want) > 1; failed != errors.Is(err, ErrWentBack) || (err != nil) != failed {
				t.Errorf("error %v", err)
			}
			if now, _ := ReadProxySettings(); !slices.Equal(s.ups, c.want) || now.Type != c.want[len(c.want)-1] {
				t.Errorf("started %v, the settings are %+v", s.ups, now)
			}
		})
	}
}

// A restart downloads while the former proxy serves, and a signal between its
// stop and the start of the new one leaves none of them off.
func TestARestartLeavesAProxyRunning(t *testing.T) {
	for name, c := range map[string]struct {
		signal    bool
		errStop   error
		state     string
		errPull   error
		want      []string // the compose commands, `up` with its type
		wantError bool
	}{
		"no signal":                       {state: "running 0", want: []string{"pull", "down", "up traefik"}},
		"a signal during the stop":        {signal: true, state: "running 0", want: []string{"pull", "down", "up traefik"}},
		"a Ctrl-C ends the stop":          {signal: true, errStop: errors.New("signal: interrupt"), state: "running 0", want: []string{"pull", "down", "up traefik"}},
		"a signal, and the new one fails": {signal: true, state: "restarting 1", want: []string{"pull", "down", "up traefik", "up nginx"}, wantError: true},
		"the stop fails":                  {errStop: errors.New("no Docker"), want: []string{"pull", "down"}, wantError: true},
		"the download is cancelled":       {errPull: core.ErrPullCancelled, want: []string{"pull"}, wantError: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Cleanup(core.ForgetInterrupt)
			s := newStartScene(t)
			configured(t, "nginx", 8080)
			if err := StartProxy(); err != nil {
				t.Fatal(err)
			}
			configured(t, "traefik", 8081)
			s.states["traefik"] = c.state
			origImages := core.ComposeImages
			t.Cleanup(func() { core.ComposeImages = origImages })
			pulled := false
			core.ComposeImages = func(string) ([]string, error) { return []string{"traefik:x"}, nil }
			answer := core.ExecCommand
			core.ExecCommand = func(in io.Reader, name string, args ...string) ([]byte, error) {
				if args[0] == "image" && !pulled {
					return nil, errors.New("no such image")
				}
				return answer(in, name, args...)
			}
			var ran []string
			compose := core.CallVirtualizerDir
			core.CallVirtualizerDir = func(dir string, args []string) error {
				step := args[1]
				if step == "up" {
					settings, _ := ReadProxySettings()
					step += " " + settings.Type
				}
				ran = append(ran, step)
				switch args[1] {
				case "pull":
					pulled = c.errPull == nil
					return c.errPull
				case "down":
					if c.signal {
						if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
							t.Fatal(err)
						}
						for range 400 {
							if core.Interrupted() != nil {
								break
							}
							time.Sleep(5 * time.Millisecond)
						}
					}
					return c.errStop
				}
				return compose(dir, args)
			}
			err := RestartProxy()
			if !slices.Equal(ran, c.want) {
				t.Errorf("ran %v, want %v", ran, c.want)
			}
			if (err != nil) != c.wantError {
				t.Errorf("error %v", err)
			}
		})
	}
}
