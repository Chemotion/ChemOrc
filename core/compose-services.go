package core

import (
	"strings"
)

// RunningComposeServices lists the services of the compose project in
// instanceDir that have a running container.
func RunningComposeServices(instanceDir string) (map[string]bool, error) {
	out, err := ExecCommandDir(instanceDir, nil, Virtualizer, "compose", "ps", "--status", "running", "--services")
	if err != nil {
		return nil, ToError("could not list the running services: %w", err)
	}
	running := map[string]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		if s := strings.TrimSpace(line); s != "" {
			running[s] = true
		}
	}
	return running, nil
}
