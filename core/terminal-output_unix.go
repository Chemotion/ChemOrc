//go:build !windows

package core

import (
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/creack/pty"
)

// onTerminal gives cmd a terminal of its own for its output, so that it
// draws its progress as it does when it is called by hand. What it draws
// goes to out. It is as large as this run's terminal when shown there
// (likeOurs), else wide enough for whole lines. Its input, and with it
// Ctrl-C, stays this run's. finish must be called when the command is over.
// ok is false when there is no terminal to be had: cmd is as before then.
func onTerminal(cmd *exec.Cmd, out io.Writer, likeOurs bool) (finish func(), ok bool) {
	ours, its, err := pty.Open()
	if err != nil {
		LogDebug("No terminal for a command's output (%s): it prints line by line", err.Error())
		return nil, false
	}
	resize := func() { _ = pty.InheritSize(os.Stdout, ours) }
	resized := make(chan os.Signal, 1)
	if likeOurs {
		resize()
		signal.Notify(resized, syscall.SIGWINCH)
	} else {
		_ = pty.Setsize(ours, &pty.Winsize{Rows: 100, Cols: 250})
	}
	go func() {
		for range resized {
			resize()
		}
	}()
	cmd.Stdout, cmd.Stderr = its, its
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		_, _ = io.Copy(out, ours) // ends with an error once nobody holds the other side
	}()
	return func() {
		signal.Stop(resized)
		close(resized)
		_ = its.Close()
		select {
		case <-copied:
		case <-time.After(2 * time.Second): // something it left running holds the terminal
		}
		_ = ours.Close()
	}, true
}
