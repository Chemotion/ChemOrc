package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

func proxyMenuLabels(t *testing.T) []string {
	t.Helper()
	var labels []string
	for _, it := range proxyMenuItems(proxyAdvancedRootCmd) {
		labels = append(labels, it.label)
	}
	return labels
}

// Until a proxy is configured the menu offers only the three set-ups.
func TestProxyMenuUnconfiguredOffersOnlySetup(t *testing.T) {
	defer testSetup(t)()
	_ = os.RemoveAll(core.ProxyCompanion.Dir().String())

	got := strings.Join(proxyMenuLabels(t), "|")
	want := "set up the reverse proxy with nginx|set up the reverse proxy with Traefik|set up the reverse proxy with Apache (choose it for the Shibboleth sign-in)"
	if got != want {
		t.Errorf("menu = %q, want %q", got, want)
	}
	items := proxyMenuItems(proxyAdvancedRootCmd)
	if a := strings.Join(items[2].args, " "); !strings.HasSuffix(a, "configure --type apache") {
		t.Errorf("Apache entry dispatches %q", a)
	}
}

// Once a proxy is configured the usual actions appear and the set-ups go.
func TestProxyMenuConfiguredOffersActions(t *testing.T) {
	defer testSetup(t)()
	if _, err := runEncCLI(t, "--quiet", "system", "plugins", "proxy", "configure", "--type=nginx", "--ssl-type=none"); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(proxyMenuLabels(t), "|")
	for _, want := range []string{"status - ", "start - ", "stop - ", "configure - "} {
		if !strings.Contains(got, want) {
			t.Errorf("menu %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "set up the reverse proxy") {
		t.Errorf("a configured proxy's menu still offers set-up: %q", got)
	}
}
