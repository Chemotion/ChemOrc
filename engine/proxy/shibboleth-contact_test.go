package proxy

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The address the Shibboleth error pages name is the site's own: it is
// written into shibboleth2.xml, and without one no address appears and the
// admin is told.
func TestShibbolethContact(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir, origCall := core.WorkDir, core.CallVirtualizerDir
	core.WorkDir = "."
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	t.Cleanup(func() { core.WorkDir, core.CallVirtualizerDir = origWorkDir, origCall })
	emptyProxyConf(t)
	stubIdpMetadata(t, testIdpMetadata("https://idp.example.org/idp/shibboleth"))
	configure := func(contact string) error {
		return ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: core.SSLSelfSigned, Shibboleth: true, IdpMetadata: "https://idp.example.org/metadata", ShibbolethContact: contact}, nil)
	}
	sp := func() string {
		b, err := os.ReadFile(core.JoinPath(core.ProxyCompanion.Dir(), "shibboleth2.xml"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	noContact := func() bool {
		settings, _ := ReadProxySettings()
		return strings.Contains(strings.Join(ProxyWarnings(settings), "\n"), "name no contact")
	}

	if err := configure(" support@example.org "); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sp(), `<Errors supportContact="support@example.org"/>`) || noContact() {
		t.Errorf("contact not applied (warned: %t):\n%s", noContact(), sp())
	}
	if err := configure(`x"/><evil a="@example.org`); err == nil {
		t.Error("a contact that is no email address was accepted")
	}
	if err := configure(""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sp(), "supportContact") || !noContact() {
		t.Errorf("an empty contact: warned %t, file:\n%s", noContact(), sp())
	}
}
