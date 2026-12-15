package core

import "strings"

// InstanceStatus retrieves the running status of a Chemotion instance.
func InstanceStatus(givenName string) (status string) {
	status = "unknown"
	out := GetColumn(givenName, "Status", "")
	var (
		countUp      int
		countExited  int
		countCreated int
	)
	for _, line := range out {
		l := strings.TrimSpace(line)
		if len(l) > 0 {
			if strings.HasPrefix(l, StatusUp) {
				countUp++
			} else if strings.HasPrefix(l, StatusExited) {
				countExited++
			} else if strings.HasPrefix(l, StatusCreated) {
				countCreated++
			}
		}
	}
	if countUp > 0 {
		status = StatusUp
	} else if countExited > 0 {
		status = StatusExited
	} else if countCreated > 0 {
		status = StatusCreated
	}
	return
}

// IsShutDown reports whether an InstanceStatus result is a shut-down
// instance (Exited or Created), the only states in which its containers may
// be taken down for an upgrade. "unknown" (docker ps failed) is not one.
func IsShutDown(status string) bool {
	return status == StatusExited || status == StatusCreated
}
