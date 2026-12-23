//go:build !windows

package cli

import "syscall"

// replaceProgram runs program in place of this process.
func replaceProgram(program string, args, env []string) error {
	return syscall.Exec(program, append([]string{program}, args...), env)
}
