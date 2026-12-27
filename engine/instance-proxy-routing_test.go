package engine

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// proxyRoutingFixture is the baseline with alpha at a public host name and
// chemOrc's nginx proxy configured.
func proxyRoutingFixture(t *testing.T) {
	t.Helper()
	coretest.StubDockerOK(t)
	coretest.ConfigBaselineFixture(t)
	instanceFolder(t, "alpha-a1b2c3")
	origLookup := core.LookupHost
	core.LookupHost = func(string) ([]string, error) { return []string{"192.0.2.1"}, nil }
	t.Cleanup(func() { core.LookupHost = origLookup })
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@example.org"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	if _, _, err := InstanceSetAddress("alpha", "http://alpha.example.org:4000"); err != nil {
		t.Fatal(err)
	}
}

func routedNames(t *testing.T) []string {
	t.Helper()
	instances, err := core.GetInstances()
	if err != nil {
		t.Fatal(err)
	}
	return proxy.RoutedInstances(instances)
}

// An instance kept out of the proxy is reached at its own port: its
// PUBLIC_URL is its own address and the proxy has no entry for it; routed
// again, both come back.
func TestInstanceSetProxyRoutingKeepsItOutAndBack(t *testing.T) {
	proxyRoutingFixture(t)
	if !slices.Contains(routedNames(t), "alpha") {
		t.Fatalf("alpha is not routed to begin with: %v", routedNames(t))
	}
	publicURL, err := InstanceSetProxyRouting("alpha", false)
	if err != nil {
		t.Fatal(err)
	}
	if publicURL != "http://alpha.example.org:4000" || overridePublicURL(t, "alpha-a1b2c3") != publicURL {
		t.Errorf("kept out: public URL %q, PUBLIC_URL %q", publicURL, overridePublicURL(t, "alpha-a1b2c3"))
	}
	if slices.Contains(routedNames(t), "alpha") {
		t.Error("the proxy still routes alpha")
	}
	nginx, _ := os.ReadFile(core.WorkPath("proxy", "nginx.conf"))
	if strings.Contains(string(nginx), "alpha.example.org") {
		t.Errorf("the proxy's files still name alpha:\n%s", nginx)
	}
	conf, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	if !strings.Contains(string(conf), core.NoProxyKey+": true") {
		t.Errorf("%s is not in chem_orc.yml:\n%s", core.NoProxyKey, conf)
	}

	if publicURL, err = InstanceSetProxyRouting("alpha", true); err != nil {
		t.Fatal(err)
	}
	if publicURL != "https://alpha.example.org" || overridePublicURL(t, "alpha-a1b2c3") != publicURL {
		t.Errorf("routed: public URL %q", publicURL)
	}
	if !slices.Contains(routedNames(t), "alpha") {
		t.Error("alpha is not routed again")
	}
	conf, _ = os.ReadFile(core.Conf.ConfigFileUsed())
	if strings.Contains(string(conf), core.NoProxyKey) {
		t.Errorf("routed is the default, yet %s stays in chem_orc.yml", core.NoProxyKey)
	}
}

// The PUBLIC_URL of an instance follows its no_proxy mark; absent, it is
// the proxy's as before.
func TestInstancePublicURLHonoursNoProxy(t *testing.T) {
	inst := core.Instance{AccessAddress: "http://eln.example.org:4000", NoProxy: true}
	if inst.PublicURL() != inst.AccessAddress {
		t.Errorf("kept out: %q", inst.PublicURL())
	}
	inst.NoProxy = false
	if inst.PublicURL() != core.ProxyPublicURL(inst.AccessAddress) {
		t.Errorf("routed: %q", inst.PublicURL())
	}
}

// A new instance made with NoProxy is marked, and its compose.orc.yml
// has its own address even with the proxy configured.
func TestInstanceCreateWithNoProxy(t *testing.T) {
	coretest.AllPortsFree(t)
	proxyRoutingFixture(t)
	compose := writeTestCompose(t)
	details := &NewInstance{GivenName: "gamma", Name: "gamma-x1y2z3", AccessAddress: "http://gamma.example.org:4321", Use: compose, NoProxy: new(true), DeferSetup: true}
	if err := InstanceCreate(details); err != nil {
		t.Fatal(err)
	}
	if !core.InstanceNoProxy("gamma") {
		t.Error("the new instance is not marked")
	}
	if got := overridePublicURL(t, "gamma-x1y2z3"); got != "http://gamma.example.org:4321" {
		t.Errorf("PUBLIC_URL = %q, want its own address", got)
	}
	if slices.Contains(routedNames(t), "gamma") {
		t.Error("the proxy routes the new instance")
	}
}

// writeTestCompose is a minimal compose file of the ELN for a creation.
func writeTestCompose(t *testing.T) string {
	t.Helper()
	path := core.WorkPath("routing-compose.yml")
	if err := os.WriteFile(path, []byte("services:\n  eln:\n    image: eln:4\n    ports:\n      - \"4000:4000\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
