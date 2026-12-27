package engine

import (
	"io"
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// setupProxyRefreshTest: an empty work folder with a fresh Conf, Docker
// stubbed (the proxy reported running) and compose calls recorded.
func setupProxyRefreshTest(t *testing.T) *[]string {
	t.Helper()
	t.Chdir(t.TempDir())
	origWorkDir, origConf := core.WorkDir, core.Conf
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	origExec, origVirt := core.ExecCommand, core.CallVirtualizerDir
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), " ps ") {
			return []byte("Up 2 minutes\n"), nil
		}
		return nil, nil
	}
	var calls []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		calls = append(calls, strings.Join(args, " "))
		return nil
	}
	t.Cleanup(func() {
		core.WorkDir, core.Conf = origWorkDir, origConf
		core.ExecCommand, core.CallVirtualizerDir = origExec, origVirt
	})
	return &calls
}

// addProxyTestInstance adds an instance to Conf and makes its folder, with
// a compose.yml.
func addProxyTestInstance(t *testing.T, name string, port int, address string) {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-1234")
	core.Conf.Set(core.JoinKey(core.InstancesWord, name, "port"), port)
	core.Conf.Set(core.JoinKey(core.InstancesWord, name, "accessAddress"), address)
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, name+"-1234")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte("services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n")); err != nil {
		t.Fatal(err)
	}
}

// routedByTraefik reports whether the instance folder's compose.orc.yml
// routes it through Traefik.
func routedByTraefik(t *testing.T, folder string) bool {
	t.Helper()
	orc := readProxyTestFile(t, core.InstancesWord, folder, core.OrcComposeFilename)
	return strings.Contains(orc, "traefik.enable=true") && strings.Contains(orc, "external: true")
}

func readProxyTestFile(t *testing.T, parts ...string) string {
	t.Helper()
	data, err := os.ReadFile(core.WorkPath(parts...))
	if err != nil {
		return ""
	}
	return string(data)
}

func TestProxySettingsAreStored(t *testing.T) {
	setupProxyRefreshTest(t)
	if _, ok := proxy.ReadProxySettings(); ok {
		t.Fatal("ReadProxySettings reported settings before the proxy was configured")
	}
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 8080, HTTPSPort: 8443, SSL: "letsencrypt", SSLEmail: " admin@example.org "}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	got, ok := proxy.ReadProxySettings()
	want := proxy.ProxySettings{Type: "nginx", HTTPPort: 8080, HTTPSPort: 8443, SSL: "letsencrypt", SSLEmail: "admin@example.org"}
	if !ok || got != want {
		t.Errorf("ReadProxySettings = %+v, %t; want %+v", got, ok, want)
	}
	// Unused values the CLI passes along by default are not stored.
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none", SSLEmail: "info@example.org"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	got, _ = proxy.ReadProxySettings()
	// Traefik's dashboard has a port of its own, from the default on
	if got.DashboardPort < core.TraefikDashboardDefaultPort || got.DashboardPort >= core.TraefikDashboardDefaultPort+core.ToolPortTries {
		t.Errorf("dashboard port %d, want one from %d", got.DashboardPort, core.TraefikDashboardDefaultPort)
	}
	if want := (proxy.ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none", DashboardPort: got.DashboardPort}); got != want {
		t.Errorf("ReadProxySettings = %+v; want %+v", got, want)
	}
	if kind, err := proxy.DetectProxyType(); err != nil || kind != "traefik" {
		t.Errorf("DetectProxyType = %q, %v after the settings were added; want traefik", kind, err)
	}
}

// TestRefreshProxyFollowsInstances: an instance added, readdressed or
// removed after `proxy configure` is routed (or no longer) without
// configuring again, and a running proxy is restarted only when its
// configuration changed.
func TestRefreshProxyFollowsInstances(t *testing.T) {
	calls := setupProxyRefreshTest(t)
	addProxyTestInstance(t, "alpha", 4000, "http://alpha.example.org:4000")
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}

	proxy.RefreshProxy()
	if len(*calls) != 0 {
		t.Errorf("RefreshProxy with nothing changed ran %q; want nothing", *calls)
	}

	addProxyTestInstance(t, "beta", 4100, "http://beta.example.org:4100")
	proxy.RefreshProxy()
	if conf := readProxyTestFile(t, "proxy", "nginx.conf"); !strings.Contains(conf, "server_name beta.example.org;") || !strings.Contains(conf, "set $eln http://beta-1234-eln:4000;") {
		t.Errorf("the new instance is not routed after RefreshProxy:\n%s", conf)
	}
	if want := []string{"compose up -d --remove-orphans", "compose restart nginx"}; strings.Join(*calls, "|") != strings.Join(want, "|") {
		t.Errorf("RefreshProxy ran %q; want %q", *calls, want)
	}

	*calls = nil
	core.Conf.Set(core.JoinKey(core.InstancesWord, "beta", "accessAddress"), "http://localhost:4100")
	proxy.RefreshProxy()
	if conf := readProxyTestFile(t, "proxy", "nginx.conf"); strings.Contains(conf, "4100") {
		t.Errorf("an instance moved to localhost is still routed:\n%s", conf)
	}
	if len(*calls) != 2 {
		t.Errorf("RefreshProxy ran %q after a change; want up and restart", *calls)
	}
}

func TestRefreshProxyWithoutProxyDoesNothing(t *testing.T) {
	calls := setupProxyRefreshTest(t)
	addProxyTestInstance(t, "alpha", 4000, "http://alpha.example.org:4000")
	proxy.RefreshProxy()
	if _, err := os.Stat(core.WorkPath("proxy")); !os.IsNotExist(err) {
		t.Errorf("RefreshProxy made the proxy folder without a configured proxy (%v)", err)
	}
	if len(*calls) != 0 {
		t.Errorf("RefreshProxy ran %q without a configured proxy", *calls)
	}
}

// TestTraefikRoutingFollowsInstances: Traefik routes public instances by
// the labels and the proxy network in their compose.orc.yml; localhost
// ones get none, an instance started later gets its own at start (the
// writer of compose.orc.yml asks the proxy), and switching to nginx
// removes them. The admin's compose.override.yml is never touched.
func TestTraefikRoutingFollowsInstances(t *testing.T) {
	setupProxyRefreshTest(t)
	addProxyTestInstance(t, "alpha", 4000, "http://alpha.example.org:4000")
	addProxyTestInstance(t, "local", 4100, "http://localhost:4100")
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	admin := readProxyTestFile(t, core.InstancesWord, "alpha-1234", core.AdminComposeFilename)
	if orc := readProxyTestFile(t, core.InstancesWord, "alpha-1234", core.OrcComposeFilename); !routedByTraefik(t, "alpha-1234") || !strings.Contains(orc, "Host(`alpha.example.org`)") {
		t.Errorf("public instance's compose.orc.yml = %q; want a Host rule for alpha.example.org", orc)
	}
	if routedByTraefik(t, "local-1234") {
		t.Error("the localhost instance got Traefik's routing")
	}

	addProxyTestInstance(t, "gamma", 4200, "http://gamma.example.org:4200")
	if err := compose.WriteOverrideCompose("gamma", compose.OrcInput{Name: "gamma-1234"}); err != nil {
		t.Fatal(err)
	}
	if orc := readProxyTestFile(t, core.InstancesWord, "gamma-1234", core.OrcComposeFilename); !strings.Contains(orc, "Host(`gamma.example.org`)") {
		t.Errorf("an instance added after configure got %q at start; want its Host rule", orc)
	}

	_ = os.Remove(core.ProxyCompanion.ComposePath()) // a switch of the type goes through removing the proxy
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	for _, folder := range []string{"alpha-1234", "gamma-1234"} {
		if routedByTraefik(t, folder) {
			t.Errorf("%s kept its Traefik routing after switching to nginx", folder)
		}
	}
	if after := readProxyTestFile(t, core.InstancesWord, "alpha-1234", core.AdminComposeFilename); after != admin || admin != core.AdminComposeContent {
		t.Errorf("the admin's file changed:\n%s", after)
	}
}

// TestHTTPSRedirectKeepsThePort: on an HTTPS port other than 443 the
// HTTP→HTTPS redirect must name it (it sent visitors to 443 before), and
// Apache's must not reuse the HTTP port from the Host header.
func TestHTTPSRedirectKeepsThePort(t *testing.T) {
	setupProxyRefreshTest(t)
	addProxyTestInstance(t, "alpha", 4000, "http://alpha.example.org:4000")
	for _, tc := range []struct {
		port      int
		nginx     string
		apache    string
		wrongPart string
	}{
		{8443, "return 301 https://$host:8443$request_uri;", "RewriteRule ^/?(.*) https://%{SERVER_NAME}:8443/$1 [R,L]", "HTTP_HOST"},
		{443, "return 301 https://$host$request_uri;", "RewriteRule ^/?(.*) https://%{SERVER_NAME}/$1 [R,L]", "HTTP_HOST"},
	} {
		for _, ssl := range []string{"self-signed", "letsencrypt"} {
			if nginx := proxy.GenerateNginxConf(ssl, 80, tc.port); strings.Count(nginx, tc.nginx) != 1 {
				t.Errorf("nginx %s, https port %d: want one %q in:\n%s", ssl, tc.port, tc.nginx, nginx)
			}
			apache := proxy.GenerateApacheConf(ssl, tc.port, false)
			if strings.Count(apache, tc.apache) != 1 || strings.Contains(apache, tc.wrongPart) {
				t.Errorf("apache %s, https port %d: want one %q and no %s in:\n%s", ssl, tc.port, tc.apache, tc.wrongPart, apache)
			}
		}
	}
}

// TestTraefikRedirectsToHTTPS: with SSL, Traefik's plain-HTTP entrypoint
// redirects to the HTTPS one (it served nothing there before); without
// SSL there is nothing to redirect to.
func TestTraefikRedirectsToHTTPS(t *testing.T) {
	setupProxyRefreshTest(t)
	const redirect = `"--entrypoints.web.http.redirections.entrypoint.to=websecure"`
	for ssl, want := range map[string]bool{"none": false, "self-signed": true, "letsencrypt": true, "custom": true} {
		compose := proxy.GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 8088, 8443, ssl, "")
		if got := strings.Contains(compose, redirect) && strings.Contains(compose, `"--entrypoints.web.http.redirections.entrypoint.scheme=https"`); got != want {
			t.Errorf("ssl %s: redirect present = %t, want %t:\n%s", ssl, got, want, compose)
		}
	}
}

// TestProxySameHostRoutesOne: two instances with one host name can't both
// be routed; the first by name is, the other is named in a warning, for
// nginx (it got two server blocks) and Traefik (two competing routers).
func TestProxySameHostRoutesOne(t *testing.T) {
	setupProxyRefreshTest(t)
	addProxyTestInstance(t, "alpha", 4000, "http://eln.example.org:4000")
	addProxyTestInstance(t, "beta", 4100, "http://ELN.example.org:4100")
	instances, err := core.GetInstances()
	if err != nil {
		t.Fatal(err)
	}
	conflicts := proxy.ProxyHostConflicts(instances)
	if len(conflicts) != 1 || !strings.HasPrefix(conflicts[0], "beta has the same host name (eln.example.org) as alpha") {
		t.Errorf("proxyHostConflicts = %q", conflicts)
	}
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	conf := readProxyTestFile(t, "proxy", "nginx.conf")
	if strings.Count(conf, "server_name ") != 2 || strings.Contains(conf, ":4100;") {
		t.Errorf("want the default server and alpha's only:\n%s", conf)
	}
	if err := proxy.ConfigureProxy(proxy.ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "none"}, nil); err != nil {
		t.Fatalf("ConfigureProxy: %v", err)
	}
	if !routedByTraefik(t, "alpha-1234") || routedByTraefik(t, "beta-1234") {
		t.Error("want Traefik's routing for alpha only")
	}
}
