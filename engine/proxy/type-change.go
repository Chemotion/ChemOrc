package proxy

import "github.com/Chemotion/chemOrc/core"

// InstancesToRestart names the running instances that need a restart after
// the proxy's type changed from oldType to the configured one (nginx to
// Traefik, say): a container keeps the routing it was made with, so a
// routed instance answers 404 until its containers are made again. None
// when the type did not change, or there was no proxy before. The command
// line and the dashboard both use it.
func InstancesToRestart(oldType string) []string {
	settings, ok := ReadProxySettings()
	if !ok || oldType == "" || oldType == settings.Type {
		return nil
	}
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	var names []string
	for _, inst := range proxiedInstances(instances) {
		if instanceStatus(inst.Name) == core.StatusUp {
			names = append(names, inst.Name)
		}
	}
	return names
}

// instanceStatus is a seam of the tests: what docker says about an instance.
var instanceStatus = core.InstanceStatus
