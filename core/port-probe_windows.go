//go:build windows

package core

import (
	"fmt"
	"net"
)

// portProbeAddress is where CheckPortAvailable listens to try a port. Windows
// asks the user about its firewall as soon as a program listens on all
// addresses, so on Windows the check listens on the loopback address only;
// portAnswers covers a port someone else listens on everywhere.
func portProbeAddress(port int) string { return fmt.Sprintf("127.0.0.1:%d", port) }

// portAnswers reports whether something accepts connections on the port.
func portAnswers(port int) bool {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), PortProbeDialTimeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
