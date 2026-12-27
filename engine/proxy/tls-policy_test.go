package proxy

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// Golden tests of the TLS policy each proxy type is given explicitly:
// TLS 1.2 and 1.3 only, key exchange X25519MLKEM768 (hybrid
// post-quantum), X25519, secp256r1, secp384r1. Explicit so that an image update can't
// quietly change it.

// emptyProxyConf gives the generators a configuration without instances.
func emptyProxyConf(t *testing.T) {
	t.Helper()
	orig := core.Conf
	core.Conf = core.NewSafeViper()
	t.Cleanup(func() { core.Conf = orig })
}

func TestNginxTLSPolicyGolden(t *testing.T) {
	emptyProxyConf(t)
	want := "# Managed by chemOrc - Nginx Reverse Proxy Configuration\n" +
		"resolver 127.0.0.11 valid=10s;\n" +
		"client_max_body_size 1g;\n" +
		"proxy_read_timeout 300s;\n\n" +
		"map $http_accept $eln_state {\n    default state.json;\n    \"~text/html\" state.html;\n}\n\n" +
		"# TLS policy (chemOrc, see docs/reference/security.md)\n" +
		"ssl_protocols TLSv1.2 TLSv1.3;\n" +
		"ssl_ecdh_curve X25519MLKEM768:X25519:secp256r1:secp384r1;\n\n" +
		"server {\n" +
		"    listen 80 default_server;\n" +
		"    server_name _;\n" +
		"    location / {\n" +
		"        return 404;\n" +
		"    }\n" +
		"    error_page 404 /.chemorc/state.html;\n" +
		"    location /.chemorc/ {\n" +
		"        internal;\n" +
		"        alias /usr/share/chemorc-pages/_default/;\n" +
		"        add_header Cache-Control no-store always;\n" +
		"    }\n" +
		"}\n\n" +
		"# Default HTTPS server: unknown host names get 404 and the default page\n" +
		"server {\n" +
		"    listen 443 ssl default_server;\n" +
		"    server_name _;\n" +
		"    ssl_certificate /etc/nginx/ssl/cert.pem;\n" +
		"    ssl_certificate_key /etc/nginx/ssl/key.pem;\n" +
		"    location / {\n" +
		"        return 404;\n" +
		"    }\n" +
		"    error_page 404 /.chemorc/state.html;\n" +
		"    location /.chemorc/ {\n" +
		"        internal;\n" +
		"        alias /usr/share/chemorc-pages/_default/;\n" +
		"        add_header Cache-Control no-store always;\n" +
		"    }\n" +
		"}\n\n" +
		"# No instances with a public host name in chem_orc.yml\n"
	for _, sslType := range []string{"self-signed", "custom"} {
		if got := GenerateNginxConf(sslType, 80, 443); got != want {
			t.Errorf("%s: nginx.conf\n%s\nwant\n%s", sslType, got, want)
		}
	}
	if got := GenerateNginxConf("letsencrypt", 80, 443); !strings.Contains(got, "ssl_protocols TLSv1.2 TLSv1.3;\nssl_ecdh_curve X25519MLKEM768:X25519:secp256r1:secp384r1;\n") {
		t.Errorf("certbot: no TLS policy in\n%s", got)
	}
	if got := GenerateNginxConf("none", 80, 443); strings.Contains(got, "ssl_") {
		t.Errorf("none: TLS settings without TLS:\n%s", got)
	}
}

// traefikTLSOptions is the TLS policy of Traefik's dynamic file: the
// "default" options apply to every router, the Docker provider's too.
const traefikTLSOptions = "# Managed by chemOrc - Traefik dynamic configuration: TLS (see docs/reference/security.md)\n" +
	"tls:\n" +
	"  options:\n" +
	"    default:\n" +
	"      minVersion: VersionTLS12\n" +
	"      curvePreferences:\n" +
	"        - X25519MLKEM768\n" +
	"        - X25519\n" +
	"        - secp256r1\n" +
	"        - secp384r1\n"

func TestTraefikTLSPolicyGolden(t *testing.T) {
	for _, tc := range []struct{ sslType, want string }{
		{"letsencrypt", traefikTLSOptions},
		{"self-signed", traefikTLSOptions +
			"  stores:\n" +
			"    default:\n" +
			"      defaultCertificate:\n" +
			"        certFile: /ssl/cert.pem\n" +
			"        keyFile: /ssl/key.pem\n"},
		{"custom", traefikTLSOptions +
			"  certificates:\n" +
			"    - certFile: /ssl/cert.pem\n" +
			"      keyFile: /ssl/key.pem\n"},
		{"none", ""},
	} {
		if got := GenerateTraefikDynamicConf(tc.sslType); got != tc.want {
			t.Errorf("%s: dynamic.yml\n%s\nwant\n%s", tc.sslType, got, tc.want)
		}
	}
	// Every HTTPS type reads the file: the options must reach all of them.
	for _, sslType := range []string{"self-signed", "custom", "letsencrypt"} {
		compose := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, sslType, "")
		for _, line := range []string{`"--providers.file.directory=/etc/traefik"`, "./traefik_dynamic:/etc/traefik:ro"} {
			if !strings.Contains(compose, line) {
				t.Errorf("%s: no %s in\n%s", sslType, line, compose)
			}
		}
	}
	if compose := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, "none", ""); strings.Contains(compose, "providers.file") {
		t.Errorf("none: a file provider without TLS:\n%s", compose)
	}
}

// apacheTLSBlock is the TLS policy httpd.conf carries at server level,
// where mod_ssl merges it into every <VirtualHost *:443>.
const apacheTLSBlock = "\n# TLS policy (chemOrc, see docs/reference/security.md)\n" +
	"SSLProtocol -all +TLSv1.2 +TLSv1.3\n" +
	"SSLOpenSSLConfCmd Groups X25519MLKEM768:X25519:secp256r1:secp384r1\n\n"

// TestApacheTLSPolicyGolden covers both images: httpd:alpine and the
// Debian-based Apache+Shibboleth one (both OpenSSL 3.5).
func TestApacheTLSPolicyGolden(t *testing.T) {
	emptyProxyConf(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-name")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "accessAddress"), "https://eln.example.org")
	for _, shibboleth := range []bool{false, true} {
		for _, sslType := range []string{"self-signed", "custom", "letsencrypt"} {
			got := GenerateApacheConf(sslType, 443, shibboleth)
			if strings.Count(got, apacheTLSBlock) != 1 {
				t.Errorf("shibboleth=%t %s: want the TLS policy once in\n%s", shibboleth, sslType, got)
			}
			if !strings.Contains(got, "<VirtualHost *:443>") || strings.Index(got, apacheTLSBlock) > strings.Index(got, "<VirtualHost") {
				t.Errorf("shibboleth=%t %s: the TLS policy must come before the first VirtualHost", shibboleth, sslType)
			}
			if strings.Count(got, "SSLProtocol") != 1 {
				t.Errorf("shibboleth=%t %s: another SSLProtocol line in\n%s", shibboleth, sslType, got)
			}
		}
		if got := GenerateApacheConf("none", 443, shibboleth); strings.Contains(got, "SSLProtocol") || strings.Contains(got, "SSLOpenSSLConfCmd") {
			t.Errorf("shibboleth=%t none: TLS settings without TLS:\n%s", shibboleth, got)
		}
	}
}
