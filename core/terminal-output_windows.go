package core

import (
	"io"
	"os/exec"
)

// onTerminal: there are no pseudo-terminals to be had here, and with the
// console itself the output would be missing from the error and the log. The
// command prints its progress line by line.
func onTerminal(*exec.Cmd, io.Writer, bool) (finish func(), ok bool) { return nil, false }
