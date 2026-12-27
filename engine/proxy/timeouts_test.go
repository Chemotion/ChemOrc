package proxy

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Each proxy gives the ELN five minutes to answer, and an upload the time it
// needs: the defaults of 60 s ended long exports, imports and uploads.
func TestProxyTimeouts(t *testing.T) {
	emptyProxyConf(t)
	for _, ssl := range []string{"none", "self-signed", "letsencrypt"} {
		if got := GenerateNginxConf(ssl, 80, 443); !strings.Contains(got, "\nproxy_read_timeout 300s;\n") {
			t.Errorf("nginx, %s: no answer timeout in\n%s", ssl, got)
		}
		for _, shibboleth := range []bool{false, true} {
			if got := GenerateApacheConf(ssl, 443, shibboleth); !strings.Contains(got, "\nProxyTimeout 300\n") {
				t.Errorf("Apache, %s, Shibboleth %v: no answer timeout in\n%s", ssl, shibboleth, got)
			}
		}
		got := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, ssl, "")
		for _, entrypoint := range []string{"web", "websecure"} {
			want := ssl != "none" || entrypoint == "web"
			if has := strings.Contains(got, `"--entrypoints.`+entrypoint+`.transport.respondingtimeouts.readtimeout=3600s"`); has != want {
				t.Errorf("Traefik, %s: upload timeout on %s is %v, want %v\n%s", ssl, entrypoint, has, want, got)
			}
		}
	}
}
