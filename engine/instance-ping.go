package engine

import (
	"net/http"

	"github.com/Chemotion/chemOrc/core"
)

// InstancePing sends a HEAD request to the instance (see core.InstancePingURL) to
// verify it is responsive. It is the startup check of `on`/`restart` and
// `manage ping`.
var InstancePing = func(givenName string) (response string) {
	url := core.InstancePingURL(givenName)
	client := core.NetClient()
	client.Timeout = core.PingTimeout
	req, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return err.Error()
	}
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
		response = resp.Status
	} else {
		response = err.Error()
	}
	return
}

// PortAnswered is portAnswered; a seam, so a test does not depend on what
// the machine it runs on has open.
var PortAnswered = portAnswered

// portAnswered probes the instance's own published port once, before the
// instance is started. It returns the address and the Server header ("" if
// none) when anything speaks HTTP there; a refused connection, a timeout or
// an address that is not the published port (the access address fallback,
// which behind a proxy legitimately answers) give answered false. The probe
// only reads.
func portAnswered(givenName string) (url, server string, answered bool) {
	url, published := core.InstancePingTarget(givenName)
	if !published {
		core.LogDebug("No port probe for %s: its address is not the published port mapping", givenName)
		return url, "", false
	}
	client := core.NetClient()
	client.Timeout = core.PortProbeTimeout
	req, err := http.NewRequest("HEAD", url, nil)
	if err != nil {
		return url, "", false
	}
	resp, err := client.Do(req)
	if err != nil {
		core.LogDebug("Port probe of %s for %s: nothing answers (%s)", url, givenName, err)
		return url, "", false
	}
	resp.Body.Close()
	return url, resp.Header.Get("Server"), true
}
