package proxy

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// The ELN believes the headers it gets at its Shibboleth address. A proxy
// that does no Shibboleth refuses the address: otherwise anybody could sign in
// as anybody once Shibboleth is on in the ELN.
func TestProxiesWithoutShibbolethRefuseItsAddress(t *testing.T) {
	origConf := core.Conf
	t.Cleanup(func() { core.Conf = origConf })
	core.Conf = core.NewSafeViper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "https://eln.example.org")
	const path = "/users/auth/shibboleth/callback"
	for _, ssl := range core.ProxySSLTypes {
		if got := GenerateNginxConf(ssl, 80, 443); !strings.Contains(got, "    location ^~ "+path+" {\n        return 403;\n") {
			t.Errorf("nginx %s passes it on:\n%s", ssl, got)
		}
		refused := "    <Location " + path + ">\n        Require all denied\n    </Location>\n"
		got := GenerateApacheConf(ssl, 443, false)
		if !strings.Contains(got, refused) || strings.Index(got, refused) < strings.Index(got, `<Location "/">`) {
			t.Errorf("Apache %s passes it on:\n%s", ssl, got)
		}
		if got := GenerateApacheConf(ssl, 443, true); strings.Contains(got, "Require all denied") || !strings.Contains(got, "Require shib-session") {
			t.Errorf("Apache with Shibboleth, %s:\n%s", ssl, got)
		}
		entry := "web"
		if core.ProxyHTTPS(ssl) {
			entry = "websecure"
		}
		labels := "\n" + strings.Join(traefikLabels("inst1", "eln.example.org", ssl, "net"), "\n") + "\n"
		for _, want := range []string{
			"routers.inst1-no-shibboleth.rule=Host(`eln.example.org`) && PathPrefix(`" + path + "`)",
			"routers.inst1-no-shibboleth.middlewares=inst1-no-shibboleth",
			"routers.inst1-no-shibboleth.service=inst1",
			"routers.inst1-no-shibboleth.entrypoints=" + entry,
			"middlewares.inst1-no-shibboleth.ipallowlist.sourcerange=255.255.255.255/32",
		} {
			if !strings.Contains(labels, "\ntraefik.http."+want+"\n") {
				t.Errorf("Traefik %s lacks %s:%s", ssl, want, labels)
			}
		}
	}
}
