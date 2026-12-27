package proxy

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// fakeNetworkDocker stands in for `docker network ...` (no real network is
// made): it keeps a set of networks with the number of containers on each,
// answers inspect, ls, create and rm from it, and records every call.
type fakeNetworkDocker struct {
	networks map[string]int    // name -> containers attached
	running  map[string]string // instance folder -> id of its running eln
	joined   map[string]bool   // "<network> <id>" of running elns
	calls    []string
}

func stubNetworkDocker(t *testing.T, existing map[string]int) *fakeNetworkDocker {
	t.Helper()
	fake := &fakeNetworkDocker{networks: map[string]int{}, running: map[string]string{}, joined: map[string]bool{}}
	maps.Copy(fake.networks, existing)
	orig := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = orig })
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		fake.calls = append(fake.calls, strings.Join(args, " "))
		if len(args) > 0 && args[0] == "ps" {
			var project, network string
			for _, arg := range args {
				if v, ok := strings.CutPrefix(arg, "label=com.docker.compose.project="); ok {
					project = v
				}
				if v, ok := strings.CutPrefix(arg, "network="); ok {
					network = v
				}
			}
			id, ok := fake.running[project]
			if !ok || (network != "" && !fake.joined[network+" "+id]) {
				return nil, nil
			}
			return []byte(id + "\n"), nil
		}
		if len(args) < 2 || args[0] != "network" {
			return nil, nil
		}
		if args[1] == "connect" {
			fake.joined[args[len(args)-2]+" "+args[len(args)-1]] = true
			return nil, nil
		}
		target := args[len(args)-1]
		switch args[1] {
		case "inspect":
			n, ok := fake.networks[target]
			if !ok {
				return []byte("Error: No such network: " + target), coretest.ErrStubFailed
			}
			return []byte(fmt.Sprintf("%d\n", n)), nil
		case "ls":
			var names []string
			for name := range fake.networks {
				names = append(names, name)
			}
			slices.Sort(names)
			return []byte(strings.Join(names, "\n") + "\n"), nil
		case "create":
			fake.networks[target] = 0
		case "rm":
			if fake.networks[target] > 0 {
				return []byte("has active endpoints"), coretest.ErrStubFailed
			}
			delete(fake.networks, target)
		}
		return nil, nil
	}
	return fake
}

func (f *fakeNetworkDocker) ran(prefix string) []string {
	var out []string
	for _, c := range f.calls {
		if strings.HasPrefix(c, prefix) {
			out = append(out, c)
		}
	}
	return out
}

// readProxyFile is a file of the proxy's folder, "" when missing.
func readProxyFile(t *testing.T, name string) string {
	t.Helper()
	data, _ := os.ReadFile(core.WorkPath("proxy", name))
	return string(data)
}

// setProxyTestInstances sets up instances (name -> access address) with a
// compose.yml each; an instance's folder is <name>-123.
func setProxyTestInstances(t *testing.T, instances map[string]string) {
	t.Helper()
	for name, addr := range instances {
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-123")
		core.Conf.Set(core.JoinKey(core.InstancesWord, name, "accessAddress"), addr)
		writeProxyTestCompose(t, core.WorkPath(core.InstancesWord, name+"-123"))
	}
}

// Every instance the proxy routes gets a network of its own, shared only
// with the proxy: named after the work folder's proxy and the instance,
// created when missing, joined by eln (under an alias the proxy targets)
// and by the proxy, for nginx, Apache and Traefik alike. nginx and Apache
// reach eln over it at its container port; nothing goes through the host
// (host.docker.internal) any more.
func TestProxyNetworkPerInstance(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org", "beta": "https://b.example.org", "local": "http://localhost:4300"})
	alphaNet, betaNet := ProxyProjectName()+"-alpha-123", ProxyProjectName()+"-beta-123"
	for _, proxyType := range []string{"nginx", "apache", "traefik"} {
		t.Run(proxyType, func(t *testing.T) {
			fake := stubNetworkDocker(t, nil)
			forgetProxySettings(t) // a switch of the type goes through removing the proxy
			if err := ConfigureProxy(ProxySettings{Type: proxyType, HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
				t.Fatal(err)
			}
			for _, net := range []string{alphaNet, betaNet} {
				if _, ok := fake.networks[net]; !ok {
					t.Errorf("network %s was not created; calls: %q", net, fake.calls)
				}
			}
			// Traefik also has the network containers of your own use
			want, shared := 2, ""
			if proxyType == "traefik" {
				want, shared = 3, "      - "+sharedNetworkKey+"\n"
			}
			if len(fake.networks) != want {
				t.Errorf("networks = %v, want only the two routed instances' (and Traefik's shared one)", fake.networks)
			}
			for _, create := range fake.ran("network create") {
				for _, label := range []string{"net.chemotion.orc.component=proxy", "net.chemotion.orc.managed=true", traefikProxyLabel + "=" + ProxyProjectName()} {
					if !strings.Contains(create, "--label "+label) {
						t.Errorf("%q lacks the label %s", create, label)
					}
				}
			}
			compose := readProxyFile(t, core.ComposeFilename)
			for _, want := range []string{
				"    networks:\n      - default\n" + shared + "      - alpha-123\n      - beta-123\n",
				"  alpha-123:\n    name: " + alphaNet + "\n    external: true\n  beta-123:\n    name: " + betaNet + "\n    external: true\n",
			} {
				if !strings.Contains(compose, want) {
					t.Errorf("the proxy's compose file lacks\n%s\ngot:\n%s", want, compose)
				}
			}
			if strings.Contains(compose, "host.docker.internal") || strings.Contains(compose, "host-gateway") || strings.Contains(compose, "local-123") {
				t.Errorf("the proxy's compose file:\n%s", compose)
			}
			for _, inst := range []string{"alpha-123", "beta-123"} {
				orc := readProxyTestOrc(t, core.WorkPath(core.InstancesWord, inst))
				for _, want := range []string{
					"      " + core.ProxyNetworkKey + ":\n        aliases:\n          - " + inst + "-eln\n",
					"  " + core.ProxyNetworkKey + ":\n    name: " + ProxyProjectName() + "-" + inst + "\n    external: true\n",
				} {
					if !strings.Contains(orc, want) {
						t.Errorf("%s's compose.orc.yml lacks\n%s\ngot:\n%s", inst, want, orc)
					}
				}
				if got := strings.Contains(orc, "traefik."); got != (proxyType == "traefik") {
					t.Errorf("%s: Traefik labels = %t for %s", inst, got, proxyType)
				}
			}
			if orc := readProxyTestOrc(t, core.WorkPath(core.InstancesWord, "local-123")); strings.Contains(orc, core.ProxyNetworkKey) {
				t.Errorf("the localhost instance joined a proxy network:\n%s", orc)
			}
			switch proxyType {
			case "nginx":
				conf := readProxyFile(t, "nginx.conf")
				for _, want := range []string{"resolver 127.0.0.11 valid=10s;", "set $eln http://alpha-123-eln:4000;", "set $eln http://beta-123-eln:4000;", "proxy_pass $eln;"} {
					if !strings.Contains(conf, want) {
						t.Errorf("nginx.conf lacks %q:\n%s", want, conf)
					}
				}
				if strings.Contains(conf, "host.docker.internal") {
					t.Errorf("nginx.conf still goes through the host:\n%s", conf)
				}
			case "apache":
				conf := readProxyFile(t, "httpd.conf")
				for _, want := range []string{`ProxyPass "http://alpha-123-eln:4000/" disablereuse=On`, `ProxyPassReverse "http://alpha-123-eln:4000/"`, `ProxyPass "http://beta-123-eln:4000/" disablereuse=On`} {
					if !strings.Contains(conf, want) {
						t.Errorf("httpd.conf lacks %q:\n%s", want, conf)
					}
				}
				if strings.Contains(conf, "host.docker.internal") {
					t.Errorf("httpd.conf still goes through the host:\n%s", conf)
				}
			case "traefik":
				if strings.Contains(compose, "--providers.docker.network") {
					t.Errorf("one network for all instances is still named:\n%s", compose)
				}
				orc := readProxyTestOrc(t, core.WorkPath(core.InstancesWord, "alpha-123"))
				if !strings.Contains(orc, "traefik.docker.network="+alphaNet) {
					t.Errorf("Traefik isn't told which network reaches alpha:\n%s", orc)
				}
			}
		})
	}
}

// Without routed instances the proxy joins no instance network and its
// compose file declares none.
func TestProxyComposeWithoutRoutedInstances(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"local": "http://localhost:4300"})
	stubNetworkDocker(t, nil)
	for _, proxyType := range []string{"nginx", "apache", "traefik"} {
		forgetProxySettings(t) // a switch of the type goes through removing the proxy
		if err := ConfigureProxy(ProxySettings{Type: proxyType, HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
			t.Fatal(err)
		}
		compose := readProxyFile(t, core.ComposeFilename)
		// Traefik: only the network containers of your own use
		if proxyType == "traefik" {
			compose = strings.ReplaceAll(compose, "    networks:\n      - default\n      - "+sharedNetworkKey+"\n", "")
			compose = strings.ReplaceAll(compose, "networks:\n  "+sharedNetworkKey+":\n    name: "+SharedNetworkName()+"\n    external: true\n", "")
		}
		if strings.Contains(compose, "networks:") {
			t.Errorf("%s: networks without routed instances:\n%s", proxyType, compose)
		}
	}
}

// A refresh takes away the networks of this work folder's proxy that no
// routed instance uses any more (an instance removed or moved to
// localhost), once nothing is attached to them; another work folder's networks are not
// touched.
func TestRefreshProxyRemovesUnusedNetworks(t *testing.T) {
	coretest.CoreTestFixture(t)
	seed, _, _ := core.NewInstallationKey() // the proxy's name carries the installation's id
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org", "beta": "https://b.example.org"})
	alphaNet, betaNet := ProxyProjectName()+"-alpha-123", ProxyProjectName()+"-beta-123"
	foreign := core.ProxyProjectPrefix + "-ffffffff-other-1"
	fake := stubNetworkDocker(t, map[string]int{foreign: 0})
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}

	fake.networks[betaNet] = 1 // beta's eln is still running on it
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), "http://localhost:4100")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "beta", "accessAddress"), "http://localhost:4200")
	RefreshProxy()
	if _, ok := fake.networks[alphaNet]; ok {
		t.Errorf("alpha's network stayed; calls %q", fake.calls)
	}
	if _, ok := fake.networks[betaNet]; !ok {
		t.Error("beta's network, still in use, was removed")
	}
	if _, ok := fake.networks[foreign]; !ok {
		t.Error("another work folder's network was removed")
	}
	if rms := fake.ran("network rm " + betaNet); len(rms) != 0 {
		t.Errorf("tried to remove a network in use: %q", rms)
	}
	// once beta is off it, the next refresh takes it away
	fake.networks[betaNet] = 0
	RefreshProxy()
	if _, ok := fake.networks[betaNet]; ok {
		t.Error("beta's network stayed after it was free")
	}
}

// Writing an instance's compose.orc.yml makes sure its network with the
// proxy exists, so a new instance's first `compose up` finds it before the
// proxy is refreshed; under --dry-run nothing is created.
func TestRouteCreatesTheInstanceNetwork(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	fake := stubNetworkDocker(t, nil)
	if err := os.MkdirAll(core.WorkPath("proxy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.WorkPath("proxy", core.ComposeFilename), []byte(proxySettingsKey+":\n  type: nginx\n  ssl: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	route, err := proxyRouteFor("alpha")
	if err != nil || route == nil {
		t.Fatalf("route %v, %v", route, err)
	}
	if _, ok := fake.networks[route.NetworkName]; !ok || route.NetworkName != ProxyProjectName()+"-alpha-123" || route.Alias != "alpha-123-eln" || len(route.Labels) != 0 {
		t.Errorf("route %+v; networks %v", route, fake.networks)
	}

	delete(fake.networks, route.NetworkName)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if _, err := proxyRouteFor("alpha"); err != nil {
		t.Fatal(err)
	}
	if creates := fake.ran("network create"); len(creates) != 1 {
		t.Errorf("created under --dry-run: %q", creates)
	}
}

// The admin's compose.override.yml is merged after compose.orc.yml, so
// `networks: !override` (or !reset) there, at the top level or on eln,
// would wipe the network chemOrc adds for the proxy. Every proxy type
// refuses to be configured then, naming the file and the line, and such an
// instance gets no routing in its compose.orc.yml; without the tag the
// proxy is configured.
func TestConfigureProxyRefusesTaggedAdminNetworks(t *testing.T) {
	coretest.CoreTestFixture(t)
	stubNetworkDocker(t, nil)
	setProxyTestInstances(t, map[string]string{"web": "https://eln.example.org"})
	dir := core.WorkPath(core.InstancesWord, "web-123")
	admin := core.JoinPath(dir, core.AdminComposeFilename)
	for tagged, line := range map[string]string{
		"# mine\nservices: {}\nnetworks: !override\n  chemotion:\n":                       "line 3",
		"services:\n  eln:\n    networks: !reset []\nnetworks:\n  chemotion:\n":           "line 3",
		"services:\n  db: {}\n  eln:\n    image: x\n    networks: !override\n      - a\n": "line 5",
	} {
		if err := os.WriteFile(admin, []byte(tagged), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, proxyType := range []string{"nginx", "apache", "traefik"} {
			forgetProxySettings(t) // a switch of the type goes through removing the proxy
			err := ConfigureProxy(ProxySettings{Type: proxyType, HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil)
			if err == nil || !strings.Contains(err.Error(), admin) || !strings.Contains(err.Error(), line) || !strings.Contains(err.Error(), core.ProxyNetworkKey) {
				t.Errorf("%s with\n%s: err = %v", proxyType, tagged, err)
			}
		}
		if _, errStat := os.Stat(core.WorkPath("proxy", core.ComposeFilename)); !os.IsNotExist(errStat) {
			t.Fatal("the proxy was configured anyway")
		}
	}
	// a proxy configured before the admin tagged the networks routes nothing
	if err := os.WriteFile(admin, []byte("services:\n  db: {}\n  eln:\n    image: x\n    networks: !override\n      - a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(core.WorkPath("proxy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.WorkPath("proxy", core.ComposeFilename), []byte(proxySettingsKey+":\n  type: nginx\n  ssl: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if route, err := proxyRouteFor("web"); route != nil || err == nil || !strings.Contains(err.Error(), "line 5") {
		t.Errorf("route %v, %v", route, err)
	}
	syncProxyRouting()
	if orc := readProxyTestOrc(t, dir); strings.Contains(orc, core.ProxyNetworkKey) {
		t.Errorf("routed anyway:\n%s", orc)
	}
	// without the tag, every proxy is configured
	if err := os.WriteFile(admin, []byte("services: {}\nnetworks:\n  chemotion:\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, proxyType := range []string{"nginx", "apache", "traefik"} {
		forgetProxySettings(t) // a switch of the type goes through removing the proxy
		if err := ConfigureProxy(ProxySettings{Type: proxyType, HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
			t.Errorf("%s untagged: %v", proxyType, err)
		}
	}
}

// A routed instance that was already running (before it was routed, or
// before this chemOrc) is joined to its network with the proxy at once,
// under its alias, so the proxy reaches it without a restart; one already
// on it, or not running, is left alone.
func TestProxyConnectsRunningInstances(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org", "beta": "https://b.example.org", "gamma": "https://c.example.org"})
	fake := stubNetworkDocker(t, nil)
	alphaNet, betaNet := ProxyProjectName()+"-alpha-123", ProxyProjectName()+"-beta-123"
	fake.running["alpha-123"] = "aaa"
	fake.running["beta-123"] = "bbb"
	fake.joined[betaNet+" bbb"] = true
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatal(err)
	}
	connects := fake.ran("network connect")
	if want := "network connect --alias alpha-123-eln " + alphaNet + " aaa"; len(connects) != 1 || connects[0] != want {
		t.Errorf("connects = %q, want only %q", connects, want)
	}
}

// The alias of eln on its proxy network is a valid host name for nginx and
// Apache: an underscore in the instance's folder name becomes a hyphen.
func TestElnProxyAlias(t *testing.T) {
	if got := elnProxyAlias("my_lab-1a2b3c4d"); got != "my-lab-1a2b3c4d-eln" {
		t.Errorf("elnProxyAlias = %q", got)
	}
}

// Without an installation key the networks of this work folder can't be told
// from those of another: none is removed.
func TestPruneProxyNetworksNeedsTheInstallation(t *testing.T) {
	coretest.CoreTestFixture(t)
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	if core.InstallationID() != "" {
		t.Fatal("the fixture has an installation key")
	}
	foreign := core.ProxyProjectPrefix + "-ffffffff-other-1"
	fake := stubNetworkDocker(t, map[string]int{foreign: 0})
	pruneProxyNetworks()
	if _, ok := fake.networks[foreign]; !ok {
		t.Error("another work folder's network was removed")
	}
}

// Without a proxy no instance is routed, so its proxy network goes once
// nothing is attached; the network other containers use Traefik on stays,
// since containers that are stopped now still name it.
func TestPruneWithoutAProxy(t *testing.T) {
	coretest.CoreTestFixture(t)
	seed, _, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	alphaNet, shared := ProxyProjectName()+"-alpha-123", SharedNetworkName()
	fake := stubNetworkDocker(t, map[string]int{alphaNet: 0, shared: 0})
	if ProxyConfigured() {
		t.Fatal("the fixture has a proxy")
	}
	pruneProxyNetworks()
	if _, ok := fake.networks[alphaNet]; ok {
		t.Errorf("the network of an instance no proxy routes stayed; calls %q", fake.calls)
	}
	if _, ok := fake.networks[shared]; !ok {
		t.Errorf("the shared network was removed; calls %q", fake.calls)
	}
}

// A restart takes an instance off its network with a proxy that is gone; the
// network goes with it. An instance that the proxy routes keeps its own.
func TestLeftProxyNetwork(t *testing.T) {
	coretest.CoreTestFixture(t)
	seed, _, _ := core.NewInstallationKey()
	if err := core.SetInstallation(seed, nil); err != nil {
		t.Fatal(err)
	}
	setProxyTestInstances(t, map[string]string{"alpha": "https://a.example.org"})
	alphaNet := ProxyProjectName() + "-alpha-123"
	fake := stubNetworkDocker(t, map[string]int{alphaNet: 0})
	core.RunDry(func() { LeftProxyNetwork("alpha") })
	if _, ok := fake.networks[alphaNet]; !ok {
		t.Fatalf("a dry run removed the network; calls %q", fake.calls)
	}
	if err := core.MkdirAllDefault(core.ProxyCompanion.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := writeProxyCompose(core.ProxyCompanion.Dir(), "services: {}\n", ProxySettings{Type: "nginx", HTTPPort: 80, SSL: core.SSLNone}); err != nil {
		t.Fatal(err)
	}
	fake.calls = nil
	LeftProxyNetwork("alpha")
	if len(fake.calls) != 0 {
		t.Errorf("a routed instance: calls %q, want none", fake.calls)
	}
	if err := os.RemoveAll(core.ProxyCompanion.Dir()); err != nil {
		t.Fatal(err)
	}
	LeftProxyNetwork("alpha")
	if _, ok := fake.networks[alphaNet]; ok {
		t.Errorf("the network stayed although the proxy is gone; calls %q", fake.calls)
	}
}

func TestNetworkKeyNeverRepeatsAFixedKey(t *testing.T) {
	for _, folder := range []string{"default", sharedNetworkKey} {
		if networkKey(folder) == folder {
			t.Errorf("an instance called %q would repeat a network key of the proxy's compose file", folder)
		}
	}
	if networkKey("lab1") != "lab1" {
		t.Errorf("an ordinary folder must keep its own key")
	}
}
