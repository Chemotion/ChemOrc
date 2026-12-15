package proxy

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// withOneProxiedInstance gives the generators one instance with a public
// host name.
func withOneProxiedInstance(t *testing.T) {
	t.Helper()
	emptyProxyConf(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "port"), 4000)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "http://eln.example.org:4000")
}

// With SSL on, a request for an unknown host name (or any, while no
// instance has a public host name) gets a 404 from a default HTTPS server
// that uses the certificate the instance servers use.
func TestNginxDefaultHTTPSServer(t *testing.T) {
	const marker = "listen 443 ssl default_server;"
	certs := map[string]string{
		"self-signed": "ssl_certificate /etc/nginx/ssl/cert.pem;",
		"custom":      "ssl_certificate /etc/nginx/ssl/cert.pem;",
		"letsencrypt": "ssl_certificate /etc/chemorc-certs/_default/fullchain.pem;",
	}
	for sslType, cert := range certs {
		emptyProxyConf(t)
		got := GenerateNginxConf(sslType, 80, 443)
		if strings.Count(got, marker) != 1 || !strings.Contains(got, cert) {
			t.Errorf("%s, no instances: want one default 443 server with %q in\n%s", sslType, cert, got)
		}
		if i := strings.Index(got, marker); !strings.Contains(got[i:], "return 404;") {
			t.Errorf("%s: default 443 server doesn't answer 404:\n%s", sslType, got)
		}
		withOneProxiedInstance(t)
		got = GenerateNginxConf(sslType, 80, 443)
		if strings.Count(got, marker) != 1 || strings.Index(got, marker) > strings.Index(got, "# Instance: ") {
			t.Errorf("%s, one instance: want one default 443 server before the instance:\n%s", sslType, got)
		}
	}
	for _, sslType := range []string{"none", ""} {
		emptyProxyConf(t)
		if got := GenerateNginxConf(sslType, 80, 443); strings.Contains(got, "443") {
			t.Errorf("%q: default 443 server without SSL:\n%s", sslType, got)
		}
	}
}

func TestApacheDefaultHTTPSVirtualHost(t *testing.T) {
	certs := map[string]string{
		"self-signed": "SSLCertificateFile /etc/apache2/ssl/cert.pem",
		"custom":      "SSLCertificateFile /etc/apache2/ssl/cert.pem",
		"letsencrypt": "SSLCertificateFile /etc/chemorc-certs/_default/fullchain.pem",
	}
	const marker = "<VirtualHost *:443>"
	for sslType, cert := range certs {
		for _, shib := range []bool{false, true} {
			emptyProxyConf(t)
			got := GenerateApacheConf(sslType, 443, shib)
			if strings.Count(got, marker) != 1 || !strings.Contains(got, cert) || !strings.Contains(got, "RewriteRule ^ - [R=404,L]") {
				t.Errorf("%s shib=%v, no instances: want one default vhost with %q answering 404 in\n%s", sslType, shib, cert, got)
			}
			withOneProxiedInstance(t)
			got = GenerateApacheConf(sslType, 443, shib)
			first := strings.Index(got, marker)
			end := first + strings.Index(got[first:], "</VirtualHost>")
			if strings.Count(got, marker) != 2 || first > strings.Index(got, "# Instance: ") || !strings.Contains(got[first:end], "R=404") {
				t.Errorf("%s shib=%v, one instance: the default vhost must come first:\n%s", sslType, shib, got)
			}
		}
	}
	emptyProxyConf(t)
	if got := GenerateApacheConf("none", 443, false); strings.Contains(got, ":443") {
		t.Errorf("default 443 vhost without SSL:\n%s", got)
	}
}

// Apache's first <VirtualHost *:80> is its default on :80: chemOrc's own,
// answering 404, must come before any instance's, or an unknown host name
// reaches the first instance. In certbot mode it serves the ACME challenge.
func TestApacheDefaultHTTPVirtualHost(t *testing.T) {
	for _, ssl := range []string{"", "self-signed", "letsencrypt"} {
		for _, withInstance := range []bool{false, true} {
			if withInstance {
				withOneProxiedInstance(t)
			} else {
				emptyProxyConf(t)
			}
			conf := GenerateApacheConf(ssl, 443, false)
			first := strings.Index(conf, "<VirtualHost *:80>")
			if first < 0 {
				t.Fatalf("ssl %q, instance %v: no :80 virtual host", ssl, withInstance)
			}
			block := conf[first : strings.Index(conf[first:], "</VirtualHost>")+first]
			if strings.Contains(block, "ServerName") || !strings.Contains(block, "R=404") {
				t.Errorf("ssl %q, instance %v: the first :80 vhost is not the 404 default:\n%s", ssl, withInstance, block)
			}
			if got := strings.Contains(block, "acme-challenge"); got != (ssl == "letsencrypt") {
				t.Errorf("ssl %q: ACME challenge in the default vhost = %v", ssl, got)
			}
		}
	}
}

// The httpd image has only the engine built in and chemOrc writes the whole
// httpd.conf: every directive the file uses needs its module loaded. Alias
// (certbot's challenge) was missing, so Apache did not start in certbot mode.
func TestApacheLoadsAliasForCertbot(t *testing.T) {
	withOneProxiedInstance(t)
	conf := GenerateApacheConf("letsencrypt", 443, false)
	if strings.Contains(conf, "Alias ") && !strings.Contains(conf, "LoadModule alias_module") {
		t.Errorf("the certbot config uses Alias without loading mod_alias")
	}
	for _, ssl := range []string{"", "self-signed"} {
		if c := GenerateApacheConf(ssl, 443, false); strings.Contains(c, "Alias ") && !strings.Contains(c, "LoadModule alias_module") {
			t.Errorf("ssl %q uses Alias without mod_alias", ssl)
		}
	}
}
