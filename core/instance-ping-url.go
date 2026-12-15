package core

import "strings"

// InstancePingURL is the address the ping of an instance asks: the instance's own
// published port on this machine, read from its compose file's port mapping
// (the bind address, if it names one, else 127.0.0.1). It does not depend on
// accessAddress, which behind a proxy may carry another port or none (e.g.
// https://eln.example.org while --http-port is 8088) and need not be
// reachable from this machine. Without a readable port mapping it falls back
// to the access address.
func InstancePingURL(givenName string) string {
	url, _ := InstancePingTarget(givenName)
	return url
}

// InstancePingTarget is InstancePingURL that also says whether the address
// came from the instance's own published port mapping (true) or is the access
// address fallback (false).
func InstancePingTarget(givenName string) (url string, published bool) {
	accessAddress := ""
	if inst, err := GetInstance(givenName); err == nil {
		accessAddress = inst.AccessAddress
	} else {
		accessAddress = Conf.GetString(JoinKey(InstancesWord, givenName, "accessAddress"))
	}
	composePath := WorkDir.Join(InstancesWord, GetInternalName(givenName), ComposeFilename).String()
	if !ExistingFile(composePath) {
		return accessAddress, false
	}
	bindPrefix, hostPort, set, err := PublishedExposure(composePath)
	if err != nil || !set {
		return accessAddress, false
	}
	host := strings.TrimSuffix(bindPrefix, ":")
	switch host {
	case "", "0.0.0.0", "[::]", "::":
		host = "127.0.0.1"
	}
	return "http://" + host + ":" + hostPort, true
}
