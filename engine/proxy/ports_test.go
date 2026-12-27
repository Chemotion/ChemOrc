package proxy

import (
	"fmt"
	"io"
	"net"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/webtool"
)

// The proxy's ports are refused before anything is written when they are out
// of range, equal, in use or a web tool's; the ones a running proxy holds
// itself are no collision, and the tools keep clear of the proxy's.
func TestCheckPortsRefusals(t *testing.T) {
	coretest.CoreTestFixture(t)
	ln, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busy := ln.Addr().(*net.TCPAddr).Port
	// Ports that are free now, asked of the system rather than guessed next
	// to busy: on a shared machine any other port may be taken.
	ports := coretest.FreePorts(t, 3)
	free, toolPort, otherFree := ports[0], ports[1], ports[2]
	tool := webtool.RegisterForTest(t, &webtool.Tool{
		Companion:   &core.Companion{Name: "portstool", Folder: "portstool", ComposeFile: core.ComposeFilename},
		Title:       "Portstool",
		DefaultPort: toolPort,
		PortPattern: regexp.MustCompile(`"127\.0\.0\.1:(\d+):80"`),
	})
	_ = tool
	running := false
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(io.Reader, string, ...string) ([]byte, error) {
		if running {
			return []byte(core.StatusUp), nil
		}
		return nil, nil
	}

	cases := []struct {
		http, https, dashboard int
		ssl, want              string
	}{
		{0, 0, 0, core.SSLNone, "between"},
		{free, 70000, 0, core.SSLSelfSigned, "between"},
		{busy, 0, 0, core.SSLNone, "in use"},
		{toolPort, 0, 0, core.SSLNone, "Portstool"},
		{free, free, 0, core.SSLSelfSigned, "differ"},
		{free, 0, free, core.SSLNone, "differ"},
		{free, 0, toolPort, core.SSLNone, "Portstool"},
		{free, 0, busy, core.SSLNone, "in use"},
	}
	for _, c := range cases {
		if err := CheckPorts("traefik", c.http, c.https, c.dashboard, c.ssl); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want a refusal with %q", c, err, c.want)
		}
	}
	// the port of an instance, stopped or not, is the instance's
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "name"), "alpha-a1b2c3")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "port"), otherFree)
	if err := CheckPorts("nginx", otherFree, 0, 0, core.SSLNone); err == nil || !strings.Contains(err.Error(), "alpha") {
		t.Errorf("the port of an instance: %v, want a refusal naming it", err)
	}
	if port, err := FreeDashboardPort(); err != nil || port == otherFree {
		t.Errorf("dashboard port %d, %v", port, err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "port"), 0)
	// no HTTPS, no check of its port
	if err := CheckPorts("nginx", free, 0, 0, core.SSLNone); err != nil {
		t.Errorf("http only: %v", err)
	}
	// the dashboard's port counts for Traefik only, and 0 asks for none
	if err := CheckPorts("nginx", free, 0, busy, core.SSLNone); err != nil {
		t.Errorf("a dashboard port with nginx: %v", err)
	}
	if err := CheckPorts("traefik", free, 0, 0, core.SSLNone); err != nil {
		t.Errorf("no dashboard port asked for: %v", err)
	}

	// a configured proxy: its ports are the tools' no-go, and its own while it runs
	if err := writeProxyCompose(core.ProxyCompanion.Dir(), "services: {}\n", ProxySettings{Type: "nginx", HTTPPort: busy, HTTPSPort: otherFree, SSL: core.SSLSelfSigned}); err != nil {
		if mkErr := core.MkdirAllDefault(core.ProxyCompanion.Dir()); mkErr != nil {
			t.Fatal(mkErr)
		}
		if err := writeProxyCompose(core.ProxyCompanion.Dir(), "services: {}\n", ProxySettings{Type: "nginx", HTTPPort: busy, HTTPSPort: otherFree, SSL: core.SSLSelfSigned}); err != nil {
			t.Fatal(err)
		}
	}
	if err := tool.CheckPort(otherFree); err == nil || !strings.Contains(err.Error(), "proxy") {
		t.Errorf("a tool was given the proxy's port: %v", err)
	}
	if err := CheckPorts("nginx", busy, otherFree, 0, core.SSLSelfSigned); err == nil {
		t.Error("the port in use was allowed while the proxy is stopped")
	}
	running = true
	if err := CheckPorts("nginx", busy, otherFree, 0, core.SSLSelfSigned); err != nil {
		t.Errorf("the ports the running proxy holds: %v", err)
	}
}

// A change of the proxy's type names the running instances it routes, and
// only those.
func TestInstancesToRestartAfterATypeChange(t *testing.T) {
	coretest.CoreTestFixture(t)
	orig := instanceStatus
	t.Cleanup(func() { instanceStatus = orig })
	states := map[string]string{"web": core.StatusUp, "off": core.StatusExited, "local": core.StatusUp}
	instanceStatus = func(name string) string { return states[name] }
	for name, addr := range map[string]string{"web": "http://eln.example.org", "off": "http://off.example.org", "local": "http://localhost:4100"} {
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-1")
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "accessAddress"), addr)
	}
	if err := core.MkdirAllDefault(core.ProxyCompanion.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := writeProxyCompose(core.ProxyCompanion.Dir(), "services: {}\n", ProxySettings{Type: "traefik", HTTPPort: 80, SSL: core.SSLNone}); err != nil {
		t.Fatal(err)
	}
	if got := InstancesToRestart("nginx"); len(got) != 1 || got[0] != "web" {
		t.Errorf("after nginx to traefik: %v, want [web]", got)
	}
	if got := InstancesToRestart(""); len(got) != 1 || got[0] != "web" {
		t.Errorf("Traefik where no proxy was: %v, want [web]", got)
	}
	if got := InstancesToRestart("traefik"); got != nil {
		t.Errorf("Traefik as before: %v, want none", got)
	}
	// nginx reaches a running instance over a network it joins
	if err := writeProxyCompose(core.ProxyCompanion.Dir(), "services: {}\n", ProxySettings{Type: "nginx", HTTPPort: 80, SSL: core.SSLNone}); err != nil {
		t.Fatal(err)
	}
	if got := InstancesToRestart(""); got != nil {
		t.Errorf("nginx where no proxy was: %v, want none", got)
	}
}

// Traefik's dashboard is on the default port, or the next free one that is
// no tool's; the tools keep clear of it, and it is stored and read back.
func TestTraefikDashboardPort(t *testing.T) {
	coretest.CoreTestFixture(t)
	stubDockerForProxyTest(t)
	if core.TraefikDashboardDefaultPort != core.DashboardPort+4 {
		t.Fatalf("default %d, want %d", core.TraefikDashboardDefaultPort, core.DashboardPort+4)
	}
	if got := TraefikDashboardPort(); got != core.TraefikDashboardDefaultPort {
		t.Errorf("without a proxy: %d", got)
	}
	// a tool sits on the default port, as when its own are taken
	tool := webtool.RegisterForTest(t, &webtool.Tool{
		Companion:   &core.Companion{Name: "dashtool", Folder: "dashtool", ComposeFile: core.ComposeFilename},
		Title:       "Dashtool",
		DefaultPort: core.TraefikDashboardDefaultPort,
		PortPattern: regexp.MustCompile(`"127\.0\.0\.1:(\d+):80"`),
	})
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: core.SSLNone}, nil); err != nil {
		t.Fatal(err)
	}
	port := TraefikDashboardPort()
	if port == core.TraefikDashboardDefaultPort || port >= core.TraefikDashboardDefaultPort+core.ToolPortTries {
		t.Errorf("the dashboard got %d, the port of a tool or out of range", port)
	}
	content, _ := os.ReadFile(core.ProxyCompanion.ComposePath())
	if !strings.Contains(string(content), fmt.Sprintf("\"127.0.0.1:%d:%d\"", port, core.TraefikInnerPort)) {
		t.Errorf("the compose file does not publish the dashboard on %d:\n%s", port, content)
	}
	if free, err := tool.FreePort(); err != nil || free == port {
		t.Errorf("a tool was offered the dashboard's port %d (%v)", free, err)
	}
	// configuring again keeps it; asking for another one moves it
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: core.SSLNone}, nil); err != nil || TraefikDashboardPort() != port {
		t.Errorf("kept %d, want %d (%v)", TraefikDashboardPort(), port, err)
	}
	moveTo := coretest.FreePorts(t, 1)[0]
	if err := ConfigureProxy(ProxySettings{DashboardPort: moveTo, Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: core.SSLNone}, nil); err != nil || TraefikDashboardPort() != moveTo {
		t.Errorf("moved to %d, want %d (%v)", TraefikDashboardPort(), moveTo, err)
	}
	// nginx has none
	forgetProxySettings(t) // a switch of the type goes through removing the proxy
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: core.SSLNone}, nil); err != nil {
		t.Fatal(err)
	}
	if settings, _ := ReadProxySettings(); settings.DashboardPort != 0 {
		t.Errorf("nginx stored the dashboard port %d", settings.DashboardPort)
	}
}
