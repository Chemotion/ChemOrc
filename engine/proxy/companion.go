package proxy

import (
	"os"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// The proxy's hooks in the companion registry (core.ProxyCompanion).
func init() {
	core.ProxyCompanion.Configured = func() bool { return core.ExistingFile(core.ProxyCompanion.ComposePath()) }
	core.ProxyCompanion.StaleContainer = staleProxyContainer
}

// otherProxyNames are, for each proxy type, the name markers of the other
// types' containers: our compose files name containers deterministically
// (ProxyProjectName plus "-nginx", "-apache", "-traefik"), so a substring
// match is reliable. Every type is covered symmetrically, so a fourth type
// doesn't silently need its own case.
var otherProxyNames = map[string][]string{
	"nginx":   {"traefik", "apache"},
	"traefik": {"nginx", "apache"},
	"apache":  {"nginx", "traefik"},
}

// staleProxyContainer judges a container of the proxy (by its name and its
// ComponentLabel value) for cleanup. It is conservative: when staleness
// can't be told with confidence (a compose file of a shape this chemOrc
// doesn't know) the container is left alone.
//
//   - proxy: with no compose file at all it is orphaned; with one, only a
//     container of another known proxy type than the configured one is
//     stale.
//   - certbot and the state pages' container: not every compose file has
//     them, so a container is current only while the compose file declares
//     its service.
func staleProxyContainer(name, component string) bool {
	content := ""
	exists := false
	if data, err := os.ReadFile(core.ProxyCompanion.ComposePath()); err == nil {
		content, exists = string(data), true
	}
	switch component {
	case core.ProxyCompanion.Component:
		if !exists {
			return true
		}
		proxyType, _ := DetectProxyType() // "" when unrecognised: nothing is stale
		lowerName := strings.ToLower(name)
		for _, other := range otherProxyNames[proxyType] {
			if strings.Contains(lowerName, other) {
				return true
			}
		}
		return false
	case "certbot", core.ProxyPagesComponent:
		return !strings.Contains(content, "\n  "+component+":\n")
	}
	return false
}
