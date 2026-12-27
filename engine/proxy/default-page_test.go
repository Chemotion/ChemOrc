package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// emptyWorkFolder is a work folder without instances.
func emptyWorkFolder(t *testing.T) {
	t.Helper()
	origWorkDir, origConf := core.WorkDir, core.Conf
	core.WorkDir, core.Conf = t.TempDir(), core.NewSafeViper()
	t.Cleanup(func() { core.WorkDir, core.Conf = origWorkDir, origConf })
}

func TestDefaultPageSaysWhatToDo(t *testing.T) {
	page, err := defaultPage()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<title>" + core.ProxyDefaultPageTitle + "</title>", core.ProxyDefaultPageText, core.ProxyDefaultPageHint,
		`href="` + core.ProxyDocsFirstInstanceURL + `"`, `href="` + core.ProxyDocsReverseProxyURL + `"`} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the default page lacks %q", want)
		}
	}
	for _, bad := range []string{"src=", "@import", "url(", "<script", "http-equiv=\"refresh\""} {
		if strings.Contains(string(page), bad) {
			t.Errorf("the default page must be self-contained and still, it has %q", bad)
		}
	}
}

func TestSyncStatePagesWritesDefaultPage(t *testing.T) {
	emptyWorkFolder(t)
	syncStatePages()
	file := filepath.Join(core.ProxyCompanion.Dir(), core.ProxyPagesFolder, core.ProxyDefaultPageFolder, "state.html")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("no default page without instances: %v", err)
	}
	if !strings.Contains(string(data), core.ProxyDefaultPageText) {
		t.Error("the default page lacks its sentence")
	}
	// a second sync keeps it
	syncStatePages()
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the default page went with the clean-up: %v", err)
	}
}

func TestNginxDefaultServersAnswerWithPage(t *testing.T) {
	stateTestSetup(t)
	for _, ssl := range []string{"none", "self-signed", "letsencrypt"} {
		conf := GenerateNginxConf(ssl, 80, 443)
		for _, want := range []string{"listen 80 default_server;", "error_page 404 /.chemorc/state.html;",
			"alias " + statePagesMount + "/" + core.ProxyDefaultPageFolder + "/;", "return 404;"} {
			if !strings.Contains(conf, want) {
				t.Errorf("%s: nginx.conf lacks %q", ssl, want)
			}
		}
		if core.ProxyHTTPS(ssl) {
			https := conf[strings.Index(conf, "listen 443 ssl default_server;"):]
			https = https[:strings.Index(https, "\n}\n")]
			if !strings.Contains(https, "error_page 404 /.chemorc/state.html;") || strings.Contains(https, "\n    return 404;") {
				t.Errorf("%s: the default HTTPS server doesn't serve the page:\n%s", ssl, https)
			}
		}
		if ssl == "letsencrypt" && !strings.Contains(conf[:strings.Index(conf, "# Instance:")], "location /.well-known/acme-challenge/ {") {
			t.Error("the default server lost the ACME challenge")
		}
		// the instance's own server stays: its host name wins over the default
		if !strings.Contains(conf, "server_name eln.example.org;") && !strings.Contains(conf, "server_name ELN.example.org;") {
			t.Errorf("%s: the instance's server is gone", ssl)
		}
	}
	emptyWorkFolder(t)
	if conf := GenerateNginxConf("none", 80, 443); !strings.Contains(conf, "error_page 404 /.chemorc/state.html;") {
		t.Error("without instances the default server must serve the page too")
	}
}

func TestApacheDefaultVirtualHostsAnswerWithPage(t *testing.T) {
	stateTestSetup(t)
	for _, ssl := range []string{"none", "self-signed", "letsencrypt"} {
		conf := GenerateApacheConf(ssl, 443, false)
		first := conf[strings.Index(conf, "<VirtualHost *:80>"):]
		first = first[:strings.Index(first, "</VirtualHost>")]
		for _, want := range []string{"Alias /.chemorc/ " + statePagesMount + "/" + core.ProxyDefaultPageFolder + "/", "ErrorDocument 404 /.chemorc/state.html",
			"RewriteCond %{REQUEST_URI} !^/\\.chemorc/", "RewriteRule ^ - [R=404,L]"} {
			if !strings.Contains(first, want) {
				t.Errorf("%s: the default :80 host lacks %q", ssl, want)
			}
		}
		if ssl == "letsencrypt" && !strings.Contains(first, "acme-challenge") {
			t.Error("the default host lost the ACME challenge")
		}
		if core.ProxyHTTPS(ssl) {
			secure := conf[strings.Index(conf, "<VirtualHost *:443>"):]
			secure = secure[:strings.Index(secure, "</VirtualHost>")]
			if !strings.Contains(secure, "ErrorDocument 404 /.chemorc/state.html") {
				t.Errorf("%s: the default :443 host lacks the page", ssl)
			}
		}
		if strings.Index(conf, "# Instance:") < strings.Index(conf, "Default HTTP virtual host") {
			t.Errorf("%s: an instance's host comes before the default", ssl)
		}
	}
	emptyWorkFolder(t)
	if conf := GenerateApacheConf("none", 443, false); !strings.Contains(conf, "ErrorDocument 404 /.chemorc/state.html") {
		t.Error("without instances the default host must serve the page too")
	}
}

func TestTraefikCatchAllServesDefaultPage(t *testing.T) {
	stateTestSetup(t)
	for _, ssl := range []string{"none", "self-signed", "letsencrypt"} {
		compose := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, ssl, "a@example.org")
		for _, want := range []string{"  proxy-pages:\n", "traefik.http.routers.chemorc-default.rule=PathPrefix(`/`)",
			"traefik.http.routers.chemorc-default.priority=1", "traefik.http.routers.chemorc-default.service=chemorc-pages"} {
			if !strings.Contains(compose, want) {
				t.Errorf("%s: Traefik's compose file lacks %q", ssl, want)
			}
		}
		if core.ProxyHTTPS(ssl) {
			for _, want := range []string{"chemorc-default.entrypoints=websecure", "chemorc-default.tls=true"} {
				if !strings.Contains(compose, want) {
					t.Errorf("%s: the catch-all lacks %q", ssl, want)
				}
			}
			if strings.Contains(compose, "chemorc-default.tls.certresolver") {
				t.Error("the catch-all must not ask Let's Encrypt for a certificate")
			}
		} else if !strings.Contains(compose, "chemorc-default.entrypoints=web") {
			t.Error("the catch-all must be on the web entry point")
		}
		// the instance's state router ranks above the catch-all
		if !strings.Contains(compose, "inst1-state.priority=2") {
			t.Errorf("%s: the instance's state router must outrank the catch-all", ssl)
		}
	}
	conf := generateStatePagesConf()
	if i := strings.Index(conf, "default_server"); i < 0 || !strings.Contains(conf[i:], "error_page 404 /.chemorc/state.html;") {
		t.Errorf("the pages server's default server doesn't serve the page:\n%s", conf)
	}
	emptyWorkFolder(t)
	if compose := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, "none", ""); !strings.Contains(compose, "chemorc-default.rule") {
		t.Error("without instances Traefik must still catch every address")
	}
}
