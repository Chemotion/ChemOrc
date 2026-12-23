//go:build windows

package core

import (
	"errors"
	"syscall"
)

// errorNotSameDevice is Windows' ERROR_NOT_SAME_DEVICE.
const errorNotSameDevice syscall.Errno = 17

// crossDevice reports whether err is a rename's refusal to cross volumes.
func crossDevice(err error) bool {
	return errors.Is(err, errorNotSameDevice) || errors.Is(err, syscall.EXDEV)
}
