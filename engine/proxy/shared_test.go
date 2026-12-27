package proxy

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// stubInstanceStatus makes the instances' state what states says.
func stubInstanceStatus(t *testing.T, states map[string]string) {
	t.Helper()
	orig := instanceStatus
	t.Cleanup(func() { instanceStatus = orig })
	instanceStatus = func(name string) string { return states[name] }
}

// forgetProxySettings takes the proxy's compose file away, as removing the
// proxy does: a test that tries another type next starts from no proxy.
func forgetProxySettings(t *testing.T) {
	t.Helper()
	if err := os.Remove(core.ProxyCompanion.ComposePath()); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

// Only nginx is left for another type; every other change of the type is
// refused and names the way: removing the proxy.
func TestCheckTypeSwitch(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		ok       bool
	}{
		{"", "nginx", true}, {"", "traefik", true}, {"", "apache", true},
		{"nginx", "nginx", true}, {"traefik", "traefik", true}, {"apache", "apache", true},
		{"nginx", "traefik", true}, {"nginx", "apache", true},
		{"traefik", "nginx", false}, {"traefik", "apache", false}, {"apache", "nginx", false}, {"apache", "traefik", false},
	} {
		err := CheckTypeSwitch(tc.from, tc.to)
		if (err == nil) != tc.ok {
			t.Errorf("%s -> %s: %v, want ok=%t", tc.from, tc.to, err, tc.ok)
		}
		if err != nil && !strings.Contains(err.Error(), "system plugins proxy remove") {
			t.Errorf("%s -> %s: the way out isn't named: %v", tc.from, tc.to, err)
		}
	}
}

// configure refuses Traefik -> nginx and leaves Traefik's files as they were.
func TestConfigureRefusesUnsupportedSwitch(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	stubNetworkDocker(t, nil)
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(core.ProxyCompanion.ComposePath())
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err == nil {
		t.Fatal("traefik -> nginx was accepted")
	}
	if after, _ := os.ReadFile(core.ProxyCompanion.ComposePath()); string(after) != string(before) {
		t.Error("the refused switch changed the proxy's compose file")
	}
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 8080, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Errorf("configuring Traefik again was refused: %v", err)
	}
}

// A dry run refuses the switch a real run refuses.
func TestConfigureDryRunRefusesUnsupportedSwitch(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	stubNetworkDocker(t, nil)
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	var err error
	core.RunDry(func() {
		err = ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil)
	})
	if err == nil {
		t.Error("traefik -> apache was accepted in a dry run")
	}
}

// Traefik joins the shared network, declared external (chemOrc makes it,
// so the proxy's down never removes it under other containers); nginx and
// Apache have none.
func TestSharedNetworkOnlyWithTraefik(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"local": "http://localhost:4300"})
	fake := stubNetworkDocker(t, nil)
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	compose, _ := os.ReadFile(core.ProxyCompanion.ComposePath())
	for _, want := range []string{"      - " + sharedNetworkKey + "\n", "  " + sharedNetworkKey + ":\n    name: " + SharedNetworkName() + "\n    external: true\n"} {
		if !strings.Contains(string(compose), want) {
			t.Errorf("Traefik's compose file lacks %q:\n%s", want, compose)
		}
	}
	if creates := fake.ran("network create"); len(creates) != 1 || !strings.HasSuffix(creates[0], " "+SharedNetworkName()) {
		t.Errorf("network creates = %q, want the shared one", creates)
	}
	forgetProxySettings(t)
	for _, proxyType := range []string{"nginx", "apache"} {
		if err := ConfigureProxy(ProxySettings{Type: proxyType, HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
			t.Fatal(err)
		}
		if compose, _ := os.ReadFile(core.ProxyCompanion.ComposePath()); strings.Contains(string(compose), SharedNetworkName()) {
			t.Errorf("%s names the shared network:\n%s", proxyType, compose)
		}
	}
}

// OtherContainers names the containers that are not chemOrc's: by the label
// (an instance's eln and the proxy's own carry it too) and on the shared
// network (the proxy's own containers are on it as well).
func TestOtherContainers(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	stubNetworkDocker(t, nil)
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	labelled := "alpha-123-eln-1\talpha-123\nwiki-1\twiki\n" + ProxyProjectName() + "-pages\t" + ProxyProjectName() + "\n"
	onNetwork := ProxyProjectName() + "-traefik\ngrafana\nwiki-1\n"
	core.ExecCommand = func(_ io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case args[0] == "ps":
			return []byte(labelled), nil
		case args[0] == "network" && args[1] == "inspect":
			return []byte(onNetwork), nil
		}
		return nil, nil
	}
	names, err := OtherContainers()
	if err != nil || strings.Join(names, ",") != "grafana,wiki-1" {
		t.Errorf("OtherContainers = %q, %v; want grafana, wiki-1", names, err)
	}
	var others *OtherContainersError
	if err := CheckOtherContainers("stops", false); !errors.As(err, &others) || len(others.Names) != 2 {
		t.Errorf("CheckOtherContainers without force = %v", err)
	}
	if err := CheckOtherContainers("stops", true); err != nil {
		t.Errorf("CheckOtherContainers with force = %v", err)
	}
	// nobody else: nothing to confirm
	labelled, onNetwork = "alpha-123-eln-1\talpha-123\n", ProxyProjectName()+"-traefik\n"
	if err := CheckOtherContainers("stops", false); err != nil {
		t.Errorf("only chemOrc's containers: %v", err)
	}
}

// Without Traefik there is nobody to ask about.
func TestOtherContainersOnlyWithTraefik(t *testing.T) {
	coretest.CoreTestFixture(t)
	stubNetworkDocker(t, nil)
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	if names, err := OtherContainers(); names != nil || err != nil {
		t.Errorf("nginx: %q, %v", names, err)
	}
}

// Removing the proxy stops it, keeps its folder aside, and gives the
// instances their own address back; the running ones are named for a
// restart.
func TestRemoveProxy(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org", "beta": "https://b.example.org"})
	stubNetworkDocker(t, nil)
	stubInstanceStatus(t, map[string]string{"alpha": core.StatusUp})
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	alpha := core.WorkPath(core.InstancesWord, "alpha-123")
	if !strings.Contains(readProxyTestOrc(t, alpha), "traefik.enable=true") {
		t.Fatal("alpha isn't routed to begin with")
	}
	var composeCalls []string
	origDir := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = origDir })
	core.CallVirtualizerDir = func(dir string, args []string) error {
		composeCalls = append(composeCalls, strings.Join(args, " "))
		return nil
	}
	restart, err := RemoveProxy()
	if err != nil || strings.Join(restart, ",") != "alpha" {
		t.Fatalf("RemoveProxy = %q, %v; want alpha to restart", restart, err)
	}
	if ProxyConfigured() {
		t.Error("the proxy is still configured")
	}
	aside, _ := filepath.Glob(core.WorkDir + "/proxy" + core.RemovedFolderInfix + "*")
	if len(aside) != 1 {
		t.Errorf("the proxy's folder wasn't moved aside: %q", aside)
	}
	if orc := readProxyTestOrc(t, alpha); strings.Contains(orc, "traefik.") || strings.Contains(orc, core.ProxyNetworkKey) {
		t.Errorf("alpha keeps the proxy's routing:\n%s", orc)
	}
	if strings.Join(composeCalls, ";") != "compose down --remove-orphans" {
		t.Errorf("the proxy wasn't stopped as it should: %q", composeCalls)
	}
	if _, err := RemoveProxy(); err == nil {
		t.Error("removing again, with no proxy, succeeded")
	}
}

// The proxy that runs the Shibboleth sign-in stays until Shibboleth is off.
func TestRemoveProxyRefusesWithShibboleth(t *testing.T) {
	coretest.CoreTestFixture(t)
	stubNetworkDocker(t, nil)
	if err := os.MkdirAll(core.ProxyCompanion.Dir(), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "name: x\n" + proxySettingsKey + ":\n  type: apache\n  ssl: none\n  shibboleth: true\nservices: {}\n"
	if err := os.WriteFile(core.ProxyCompanion.ComposePath(), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveProxy(); !errors.Is(err, ErrProxyShibboleth) {
		t.Errorf("RemoveProxy with Shibboleth = %v", err)
	}
	if !ProxyConfigured() {
		t.Error("the proxy went anyway")
	}
}

// A proxy removed twice in the same second leaves two folders, not an error.
func TestRemoveProxyTwiceInOneSecondKeepsBothFolders(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	stubNetworkDocker(t, nil)
	stubInstanceStatus(t, map[string]string{})
	origDir := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = origDir })
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	for i := range 2 {
		if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
			t.Fatal(err)
		}
		// the same name for the first as for the second, whatever the clock says
		if _, err := RemoveProxy(); err != nil {
			t.Fatalf("removal %d: %v", i+1, err)
		}
	}
	aside, _ := filepath.Glob(core.WorkDir + "/proxy" + core.RemovedFolderInfix + "*")
	if len(aside) != 2 {
		t.Errorf("want both folders kept, got %q", aside)
	}
}
