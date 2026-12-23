package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// A port given as a flag is refused before anything is written when it
// belongs to another tool, and the proxy is refused a tool's port.
func TestConfigureRefusesPortsOfOthers(t *testing.T) {
	defer testSetup(t)()
	if _, err := runEncCLI(t, "--quiet", "system", "plugins", "glances", "configure", "--port=24511"); err != nil {
		t.Fatal(err)
	}
	if _, err := runEncCLI(t, "--quiet", "system", "plugins", "dozzle", "configure", "--port=24511"); err == nil || !strings.Contains(err.Error(), "belongs to") {
		t.Errorf("dozzle on the port of glances: %v", err)
	}
	for _, port := range []string{"0", "-5", "70000"} {
		if _, err := runEncCLI(t, "--quiet", "system", "plugins", "dozzle", "configure", "--port="+port); err == nil || !strings.Contains(err.Error(), "between 1 and") {
			t.Errorf("dozzle on port %s: %v", port, err)
		}
	}
	if dozzle.Tool.Configured() {
		t.Error("dozzle was configured for a refused port")
	}
	if _, err := runEncCLI(t, "--quiet", "system", "plugins", "proxy", "configure", "--type=nginx", fmt.Sprintf("--http-port=%d", 24511)); err == nil || !strings.Contains(err.Error(), "belongs to") {
		t.Errorf("the proxy on the port of glances: %v", err)
	}
	if proxy.ProxyConfigured() {
		t.Error("the proxy was configured for the port of a tool")
	}
}

// --dashboard-port is stored for Traefik, refused when it is a tool's or
// out of range, and ignored with another proxy.
func TestProxyConfigureDashboardPort(t *testing.T) {
	defer testSetup(t)()
	if _, err := runEncCLI(t, "--quiet", "system", "plugins", "glances", "configure", "--port=24511"); err != nil {
		t.Fatal(err)
	}
	configure := func(extra ...string) error {
		_, err := runEncCLI(t, append([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type=traefik", "--http-port=24521"}, extra...)...)
		return err
	}
	if err := configure("--dashboard-port=24511"); err == nil || !strings.Contains(err.Error(), "belongs to") {
		t.Errorf("a tool's port: %v", err)
	}
	if err := configure("--dashboard-port=0"); err == nil {
		t.Error("port 0 was accepted")
	}
	if proxy.ProxyConfigured() {
		t.Error("a refused configure wrote the proxy")
	}
	if err := configure("--dashboard-port=24531"); err != nil {
		t.Fatal(err)
	}
	if got := proxy.TraefikDashboardPort(); got != 24531 {
		t.Errorf("dashboard port %d, want 24531", got)
	}
	if err := configure(); err != nil || proxy.TraefikDashboardPort() != 24531 {
		t.Errorf("without the flag: %d (%v), want 24531 kept", proxy.TraefikDashboardPort(), err)
	}
}

// A port flag that is no port is refused, not replaced by the default.
func TestProxyConfigureRefusesInvalidPorts(t *testing.T) {
	defer testSetup(t)()
	for _, flag := range []string{"--http-port", "--https-port"} {
		for _, port := range []string{"0", "-1", "70000"} {
			if _, err := runEncCLI(t, "--quiet", "system", "plugins", "proxy", "configure", "--type=nginx", flag+"="+port); err == nil || !strings.Contains(err.Error(), "between 1 and") {
				t.Errorf("%s=%s: %v", flag, port, err)
			}
		}
	}
	if proxy.ProxyConfigured() {
		t.Error("the proxy was configured for a refused port")
	}
}
