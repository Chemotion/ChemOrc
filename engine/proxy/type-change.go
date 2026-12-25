package proxy

import "github.com/Chemotion/chemOrc/core"

// InstancesToRestart names the running instances that need a restart after
// the proxy's type changed from oldType to the configured one (nginx to
// Traefik, say): a container keeps the routing it was made with, so a
// routed instance can't be reached through the proxy until its containers are
// made again. Where there was no proxy before (oldType ""), only Traefik needs
// that: it finds an instance by its containers' labels, while the others reach
// it over a network that a running instance joins. None when the type did not
// change. The command line and the dashboard both use it.
func InstancesToRestart(oldType string) []string {
	settings, ok := ReadProxySettings()
	if !ok || oldType == settings.Type || (oldType == "" && settings.Type != "traefik") {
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
