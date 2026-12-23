//go:build !windows

package core

import (
	"errors"
	"syscall"
)

// crossDevice reports whether err is a rename's refusal to cross file
// systems.
func crossDevice(err error) bool {
	return errors.Is(err, syscall.EXDEV)
}
