package cli

import (
	"slices"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// What a configure doesn't name stays as it was set up.
func TestProxyConfigureKeepsWhatIsNotGiven(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	run := func(args ...string) proxy.ProxySettings {
		t.Helper()
		captureOutput(func() {
			rootCmd.SetArgs(append([]string{"--quiet", "system", "plugins", "proxy", "configure"}, args...))
			if err := rootCmd.Execute(); err != nil {
				t.Fatalf("%v: %v", args, err)
			}
		})
		settings, ok := proxy.ReadProxySettings()
		if !ok {
			t.Fatal("no settings stored")
		}
		return settings
	}
	run("--type=nginx", "--http-port=28081", "--https-port=28444", "--ssl-type=self-signed")
	want := proxy.ProxySettings{Type: "nginx", HTTPPort: 28081, HTTPSPort: 28444, SSL: "self-signed"}
	if got := run(); got != want {
		t.Errorf("nothing given: %+v, want %+v", got, want)
	}
	want.HTTPPort = 28082
	if got := run("--http-port=28082"); got != want {
		t.Errorf("one port given: %+v, want %+v", got, want)
	}
	want.Type = "traefik"
	// Traefik's dashboard gets a port of its own, the first free one from the default
	got := run("--type=traefik")
	if got.DashboardPort < core.TraefikDashboardDefaultPort || got.DashboardPort >= core.TraefikDashboardDefaultPort+core.ToolPortTries {
		t.Errorf("dashboard port %d, want one from %d", got.DashboardPort, core.TraefikDashboardDefaultPort)
	}
	want.DashboardPort = got.DashboardPort
	if got != want {
		t.Errorf("the type given: %+v, want %+v", got, want)
	}
}

func TestCurrentFirst(t *testing.T) {
	choices := []string{"none - a", "self-signed - b", "custom - c"}
	if got := currentFirst(choices, "custom"); !slices.Equal(got, []string{"custom - c", "none - a", "self-signed - b"}) {
		t.Errorf("%v", got)
	}
	if got := currentFirst(choices, ""); !slices.Equal(got, choices) {
		t.Errorf("%v", got)
	}
}

// The menu of types offers what the proxy may change to, nothing the type
// check would refuse.
func TestProxyConfigureMenuOffersAllowedTypes(t *testing.T) {
	defer testSetup(t)()
	if _, err := runEncCLI(t, "--quiet", "system", "plugins", "proxy", "configure", "--type=traefik", "--ssl-type=none"); err != nil {
		t.Fatal(err)
	}
	var offered []string
	orig := prompter
	defer func() { prompter = orig }()
	prompter = stubPrompter{
		selectFn: func(options []string) string {
			if slices.Contains(options, "traefik") {
				offered = slices.Clone(options)
			}
			return options[0]
		},
		stringFn: func() string { return "" },
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	if _, err := runEncCLI(t, "system", "plugins", "proxy", "configure", "--dry-run"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(offered, []string{"traefik"}) {
		t.Errorf("a Traefik proxy was offered %v, want only traefik", offered)
	}
}
