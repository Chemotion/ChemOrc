//go:build windows

package cli

import (
	"os"
	"os/exec"
)

// replaceProgram starts program with the arguments and the console of this
// process, which then ends: a Windows process cannot be replaced by another.
// The program file was renamed aside before the new one was written (a
// running .exe can be renamed but not overwritten), so the path is the new one.
func replaceProgram(program string, args, env []string) error {
	cmd := exec.Command(program, args...)
	cmd.Env = env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Start()
}
