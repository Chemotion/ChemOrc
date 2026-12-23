package proxy

import (
	"fmt"
	"slices"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/webtool"
)

// The tools keep clear of the proxy's ports (webtool.FreePort and CheckPort).
func init() { webtool.ProxyPorts = ConfiguredPorts }

// ports are the ports the proxy of these settings publishes: its web ports
// (the HTTPS one with an SSL type that has HTTPS) and, with Traefik, its
// dashboard's.
func (settings ProxySettings) ports() []int {
	ports := []int{settings.HTTPPort}
	if core.ProxyHTTPS(settings.SSL) {
		ports = append(ports, settings.HTTPSPort)
	}
	if settings.Type == "traefik" {
		ports = append(ports, settings.dashboardPort())
	}
	return ports
}

// dashboardPort is where Traefik's dashboard is published: the stored port,
// else the default.
func (settings ProxySettings) dashboardPort() int {
	if settings.DashboardPort > 0 {
		return settings.DashboardPort
	}
	return core.TraefikDashboardDefaultPort
}

// ConfiguredPorts are the ports the configured proxy publishes, running or
// not; none while no proxy is configured.
func ConfiguredPorts() []int {
	settings, ok := ReadProxySettings()
	if !ok {
		return nil
	}
	return settings.ports()
}

// TraefikDashboardPort is where Traefik's dashboard is published on this
// machine's loopback address: the port of the configured proxy, else the
// default.
func TraefikDashboardPort() int {
	settings, _ := ReadProxySettings()
	return settings.dashboardPort()
}

// PortOwner names the web tool or the instance, running or not, that the
// port belongs to; "" when it belongs to neither. The proxy's own ports are
// not asked for: it is the one configured.
func PortOwner(port int) string {
	if owner := webtool.ToolOwner(port, nil); owner != "" {
		return owner
	}
	return webtool.InstanceOwner(port)
}

// CheckPorts says whether the proxy may be configured for these ports (the
// HTTPS one only counts with an SSL type that has HTTPS, the dashboard's
// only with Traefik, and when one is asked for): numbers in range, all different, none that belongs to
// a web tool, and nothing listening on them except the proxy itself while it
// runs. It writes nothing; the command line and the dashboard both call it
// before they configure.
func CheckPorts(proxyType string, httpPort, httpsPort, dashboardPort int, sslType string) error {
	type named struct {
		name string
		port int
	}
	list := []named{{"HTTP", httpPort}}
	if core.ProxyHTTPS(sslType) {
		list = append(list, named{"HTTPS", httpsPort})
	}
	if proxyType == "traefik" && dashboardPort > 0 { // 0: kept or chosen free by the configure
		list = append(list, named{"dashboard", dashboardPort})
	}
	own := OwnPorts()
	for i, n := range list {
		if n.port <= 0 || n.port > core.MaxPort {
			return fmt.Errorf("the %s port must be a number between 1 and %d", n.name, core.MaxPort)
		}
		for _, before := range list[:i] {
			if before.port == n.port {
				return fmt.Errorf("the %s and the %s port are both %d; they must differ", before.name, n.name, n.port)
			}
		}
		if owner := PortOwner(n.port); owner != "" {
			return fmt.Errorf("the %s port %d belongs to %s; choose another port", n.name, n.port, owner)
		}
		if slices.Contains(own, n.port) {
			continue
		}
		if err := core.CheckPortAvailable(n.port); err != nil {
			return fmt.Errorf("the %s port: %w", n.name, err)
		}
	}
	return nil
}

// FreeDashboardPort is the first free port from the default one for Traefik's
// dashboard, leaving out the ports of the web tools (running or not), those
// given and the ones the running proxy holds itself, which count as free.
func FreeDashboardPort(avoid ...int) (int, error) {
	own := OwnPorts()
	last := core.TraefikDashboardDefaultPort + core.ToolPortTries - 1
	for port := core.TraefikDashboardDefaultPort; port <= last; port++ {
		if slices.Contains(avoid, port) || PortOwner(port) != "" {
			continue
		}
		if slices.Contains(own, port) || core.CheckPortAvailable(port) == nil {
			core.LogDecision("", "traefik dashboard port").Int("port", port).Msgf("Traefik's dashboard gets port %d", port)
			return port, nil
		}
	}
	return 0, core.ToError("no free port for Traefik's dashboard from %d to %d", core.TraefikDashboardDefaultPort, last)
}

// dashboardPortFor is the port Traefik's dashboard is configured for: the
// one asked for, else the one it has, else the first free one.
func dashboardPortFor(asked, httpPort, httpsPort int, sslType string) (int, error) {
	if asked > 0 {
		return asked, nil
	}
	if stored, ok := ReadProxySettings(); ok && stored.Type == "traefik" && stored.DashboardPort > 0 {
		return stored.DashboardPort, nil
	}
	avoid := []int{httpPort}
	if core.ProxyHTTPS(sslType) {
		avoid = append(avoid, httpsPort)
	}
	return FreeDashboardPort(avoid...)
}
