//go:build !windows

package core

import "fmt"

// portProbeAddress is where CheckPortAvailable listens to try a port: every
// address, as the containers that will use the port do.
func portProbeAddress(port int) string { return fmt.Sprintf(":%d", port) }

// portAnswers: listening on every address already finds a taken port.
func portAnswers(int) bool { return false }
