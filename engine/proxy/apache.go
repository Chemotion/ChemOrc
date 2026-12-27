package proxy

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// GenerateApacheConf builds httpd's replacement main config (not a conf.d
// drop-in — the stock httpd:alpine config doesn't load mod_proxy/mod_proxy_http/
// mod_ssl/mod_headers, so this file must load them itself), then one
// <VirtualHost> block per instance, mirroring GenerateNginxConf's
// iterate-GetInstances-and-emit-one-block-per-instance shape. When shibboleth
// is true, each instance's vhost also gets a <Location /Shibboleth.sso/> block
// (matching the pattern from a real working Apache+Shibboleth config) using
// that instance's own ShibbolethAppID (falling back to its own name if unset).
func GenerateApacheConf(sslType string, httpsPort int, shibboleth bool) string {
	var sb strings.Builder
	sb.WriteString("# Managed by chemOrc - Apache httpd Reverse Proxy Configuration\n")
	sb.WriteString("ServerRoot \"/usr/local/apache2\"\n")
	sb.WriteString("Listen 80\n")
	sslEnabled := core.ProxyHTTPS(sslType)
	if sslEnabled {
		sb.WriteString("Listen 443\n")
	}
	sb.WriteString("\n")
	loadModules := []string{
		"mpm_event_module modules/mod_mpm_event.so",
		"authz_core_module modules/mod_authz_core.so",
		"unixd_module modules/mod_unixd.so",
		"log_config_module modules/mod_log_config.so",
		"mime_module modules/mod_mime.so",
		"dir_module modules/mod_dir.so",
		"alias_module modules/mod_alias.so",
		"headers_module modules/mod_headers.so",
		"proxy_module modules/mod_proxy.so",
		"proxy_http_module modules/mod_proxy_http.so",
		"rewrite_module modules/mod_rewrite.so",
	}
	if shibboleth {
		// The Debian apache2 build this image uses (see payload/proxy/apache-shib/)
		// compiles unixd and log_config statically into the httpd binary
		// (confirmed via `apache2 -l`) rather than shipping them as loadable
		// modules/*.so files the way the stock httpd:alpine image does -
		// LoadModule-ing either one here fails to start ("Module ... is
		// built-in and can't be loaded"). Both are already active without a
		// LoadModule line, so just skip them for this image.
		loadModules = slices.DeleteFunc(loadModules, func(m string) bool {
			return strings.HasPrefix(m, "unixd_module") || strings.HasPrefix(m, "log_config_module")
		})
	}
	for _, mod := range loadModules {
		sb.WriteString(fmt.Sprintf("LoadModule %s\n", mod))
	}
	if sslEnabled {
		sb.WriteString("LoadModule ssl_module modules/mod_ssl.so\n")
	}
	if shibboleth {
		sb.WriteString("LoadModule mime_magic_module modules/mod_mime_magic.so\n")
		// AuthType, on the ELN's Shibboleth callback (see below).
		sb.WriteString("LoadModule authn_core_module modules/mod_authn_core.so\n")
		// Debian's libapache2-mod-shib package (this image's only consumer of
		// this branch) registers its module struct under the literal name
		// "mod_shib", not the "shib_module" convention every other module
		// here follows (see its /etc/apache2/mods-available/shib.load).
		sb.WriteString("LoadModule mod_shib modules/mod_shib.so\n")
	}
	sb.WriteString("\n")
	sb.WriteString("TypesConfig /usr/local/apache2/conf/mime.types\n")
	sb.WriteString("LogFormat \"%h %l %u %t \\\"%r\\\" %>s %b \\\"%{Referer}i\\\" \\\"%{User-Agent}i\\\"\" combined\n\n")

	sb.WriteString(fmt.Sprintf("ProxyTimeout %d\n\n", int(core.ProxyAnswerTimeout.Seconds())))

	if sslEnabled {
		// The TLS policy at server level: mod_ssl merges SSLProtocol and
		// SSLOpenSSLConfCmd into every <VirtualHost *:443>. Written out,
		// not left to the image (`all -SSLv3` allowed TLS 1.0/1.1). Both
		// images (httpd:alpine, Debian trixie for Shibboleth) run OpenSSL
		// 3.5, whose Groups command knows the hybrid post-quantum group.
		sb.WriteString("# TLS policy (chemOrc, see docs/reference/security.md)\n")
		sb.WriteString(fmt.Sprintf("SSLProtocol %s\n", core.ApacheTLSProtocols()))
		sb.WriteString(fmt.Sprintf("SSLOpenSSLConfCmd Groups %s\n\n", core.TLSGroupList()))
	}

	if shibboleth {
		sb.WriteString("ShibCompatValidUser Off\n\n")
	}

	instances, err := core.GetInstances()
	if err != nil {
		instances = map[string]core.Instance{}
	}
	proxied := proxiedInstances(instances)
	// The first <VirtualHost *:80> is Apache's default on :80. Without this
	// one, a request for a host name no instance has reached the first
	// instance's vhost (or, with none, Apache's own "It works!" page). It
	// answers 404, as nginx's default server does, and serves the ACME
	// challenge for certbot as nginx's does.
	sb.WriteString("# Default HTTP virtual host: unknown host names get 404\n")
	sb.WriteString("<VirtualHost *:80>\n")
	sb.WriteString("    ErrorLog /usr/local/apache2/logs/error.log\n")
	sb.WriteString("    CustomLog /usr/local/apache2/logs/access.log combined\n")
	if sslType == core.SSLLetsEncrypt {
		sb.WriteString("    Alias /.well-known/acme-challenge/ /var/www/certbot/.well-known/acme-challenge/\n")
	}
	sb.WriteString(apacheDefaultPage())
	sb.WriteString("    RewriteEngine On\n")
	if sslType == core.SSLLetsEncrypt {
		sb.WriteString("    RewriteCond %{REQUEST_URI} !^/\\.well-known/acme-challenge/\n")
	}
	sb.WriteString("    RewriteCond %{REQUEST_URI} !^/\\.chemorc/\n")
	sb.WriteString("    RewriteRule ^ - [R=404,L]\n")
	sb.WriteString("</VirtualHost>\n\n")
	if sslEnabled {
		// The first <VirtualHost *:443> is Apache's default for requests no
		// ServerName matches (and for all of them while no instance has a
		// public host name); without one, :443 had no TLS vhost to answer
		// with. It answers 404, with the certificate the instance vhosts
		// use; with Let's Encrypt, where each host has its own, with a
		// self-signed one.
		certFile, keyFile := "/etc/apache2/ssl/cert.pem", "/etc/apache2/ssl/key.pem"
		if sslType == core.SSLLetsEncrypt {
			certFile, keyFile = servedCertFiles(servedDefault)
		}
		sb.WriteString("# Default HTTPS virtual host: unknown host names get 404\n")
		sb.WriteString("<VirtualHost *:443>\n")
		sb.WriteString("    SSLEngine on\n")
		sb.WriteString(fmt.Sprintf("    SSLCertificateFile %s\n", certFile))
		sb.WriteString(fmt.Sprintf("    SSLCertificateKeyFile %s\n", keyFile))
		sb.WriteString("    ErrorLog /usr/local/apache2/logs/error.log\n")
		sb.WriteString("    CustomLog /usr/local/apache2/logs/access.log combined\n")
		sb.WriteString(apacheDefaultPage())
		sb.WriteString("    RewriteEngine On\n")
		sb.WriteString("    RewriteCond %{REQUEST_URI} !^/\\.chemorc/\n")
		sb.WriteString("    RewriteRule ^ - [R=404,L]\n")
		sb.WriteString("</VirtualHost>\n\n")
	}
	if len(proxied) == 0 {
		sb.WriteString("# No instances with a public host name in chem_orc.yml\n")
		return sb.String()
	}

	for _, inst := range proxied {
		name := inst.Name
		host := core.GetHost(inst.AccessAddress)
		appID := inst.ShibbolethAppID
		if appID == "" {
			appID = name
		}

		sb.WriteString(fmt.Sprintf("# Instance: %s\n", name))
		// The redirects use SERVER_NAME, not HTTP_HOST: the latter carries
		// the HTTP port when it isn't 80, which the HTTPS URL must not.
		switch sslType {
		case core.SSLSelfSigned, core.SSLCustom:
			sb.WriteString("<VirtualHost *:80>\n")
			sb.WriteString(fmt.Sprintf("    ServerName %s\n", host))
			sb.WriteString("    RewriteEngine On\n")
			sb.WriteString(fmt.Sprintf("    RewriteRule ^/?(.*) https://%%{SERVER_NAME}%s/$1 [R,L]\n", httpsPortSuffix(httpsPort)))
			sb.WriteString("</VirtualHost>\n\n")

			sb.WriteString("<VirtualHost *:443>\n")
			sb.WriteString(fmt.Sprintf("    ServerName %s\n", host))
			sb.WriteString("    SSLEngine on\n")
			sb.WriteString("    SSLCertificateFile /etc/apache2/ssl/cert.pem\n")
			sb.WriteString("    SSLCertificateKeyFile /etc/apache2/ssl/key.pem\n")
		case core.SSLLetsEncrypt:
			sb.WriteString("<VirtualHost *:80>\n")
			sb.WriteString(fmt.Sprintf("    ServerName %s\n", host))
			sb.WriteString("    Alias /.well-known/acme-challenge/ /var/www/certbot/.well-known/acme-challenge/\n")
			sb.WriteString("    RewriteEngine On\n")
			sb.WriteString("    RewriteCond %{REQUEST_URI} !^/\\.well-known/acme-challenge/\n")
			sb.WriteString(fmt.Sprintf("    RewriteRule ^/?(.*) https://%%{SERVER_NAME}%s/$1 [R,L]\n", httpsPortSuffix(httpsPort)))
			sb.WriteString("</VirtualHost>\n\n")

			sb.WriteString("<VirtualHost *:443>\n")
			sb.WriteString(fmt.Sprintf("    ServerName %s\n", host))
			sb.WriteString("    SSLEngine on\n")
			certFile, keyFile := servedCertFiles(servedHost(inst.AccessAddress))
			sb.WriteString(fmt.Sprintf("    SSLCertificateFile %s\n", certFile))
			sb.WriteString(fmt.Sprintf("    SSLCertificateKeyFile %s\n", keyFile))
		default:
			sb.WriteString("<VirtualHost *:80>\n")
			sb.WriteString(fmt.Sprintf("    ServerName %s\n", host))
		}

		sb.WriteString("    ErrorLog /usr/local/apache2/logs/error.log\n")
		sb.WriteString("    CustomLog /usr/local/apache2/logs/access.log combined\n")
		// Tell the ELN how the browser reached it (as nginx's X-Forwarded-Proto
		// $scheme does): without it the ELN takes HTTPS requests for HTTP and
		// redirects to http://host:<https port>/ after a sign-in.
		forwardedProto := "http"
		if core.ProxyHTTPS(sslType) {
			forwardedProto = "https"
		}
		sb.WriteString(fmt.Sprintf("    RequestHeader set X-Forwarded-Proto %q\n", forwardedProto))
		// The ELN gets the browser's Host (as nginx's `Host $host`), not
		// the proxy's target, and builds its links and the Shibboleth
		// callback from it. mod_proxy adds X-Forwarded-For, -Host and
		// -Server itself (ProxyAddHeaders is on by default). The
		// /Shibboleth.sso handler is Apache's own, so it isn't affected.
		sb.WriteString("    ProxyPreserveHost On\n")
		sb.WriteString(fmt.Sprintf("    Header set Content-Security-Policy \"%s\"\n\n", core.ProxyContentSecurityPolicy))

		// eln on the instance's own network with the proxy, at the port it
		// listens on in its container. disablereuse=On: Apache looks the
		// name up for each connection instead of keeping the first address,
		// which a restarted eln may no longer have. retry=0: it asks the ELN
		// again for each request, not only 60 s after it was gone.
		target := fmt.Sprintf("http://%s:%d/", elnProxyAlias(inst.Instance.Name), core.ElnContainerPort)
		sb.WriteString("    <Location \"/\">\n")
		sb.WriteString(fmt.Sprintf("        ProxyPass %q disablereuse=On retry=0\n", target))
		sb.WriteString(fmt.Sprintf("        ProxyPassReverse %q\n", target))
		sb.WriteString("    </Location>\n")

		// What Apache answers itself while it can't reach the ELN: 500 or 502
		// when the name is unknown (it is off), 503 when nothing listens yet.
		// The ELN's own errors pass as they are (ProxyErrorOverride is off).
		pages := statePagesMount + "/" + pageFolder(host) + "/"
		sb.WriteString(fmt.Sprintf("    Alias %s %s\n", statePagesPath, pages))
		for _, choice := range []struct{ test, file string }{{"=~", "state.html"}, {"!~", "state.json"}} {
			sb.WriteString(fmt.Sprintf("    <If \"%%{HTTP_ACCEPT} %s m#text/html#\">\n", choice.test))
			for _, status := range []int{500, 502, 503} {
				sb.WriteString(fmt.Sprintf("        ErrorDocument %d %s%s\n", status, statePagesPath, choice.file))
			}
			sb.WriteString("    </If>\n")
		}
		sb.WriteString("    <Location " + statePagesPath + ">\n")
		sb.WriteString("        ProxyPass !\n")
		sb.WriteString(fmt.Sprintf("        Header always set Retry-After %d\n", int(core.StatePageReload.Seconds())))
		sb.WriteString("        Header always set Cache-Control no-store\n")
		sb.WriteString("    </Location>\n")

		// After "/": Apache merges <Location> sections in file order, so
		// this one's `ProxyPass !` must come later to keep the handler
		// paths from being proxied to the ELN.
		if shibboleth {
			sb.WriteString("\n" + shibbolethLocations(appID, "    "))
		} else {
			// The ELN signs in whoever the headers name there: see
			// core.ElnShibbolethCallbackPath.
			sb.WriteString(fmt.Sprintf("\n    <Location %s>\n", core.ElnShibbolethCallbackPath))
			sb.WriteString("        Require all denied\n")
			sb.WriteString("    </Location>\n")
		}
		sb.WriteString("</VirtualHost>\n\n")
	}

	return sb.String()
}

// apacheDefaultPage makes a default virtual host answer 404 with the default
// page.
func apacheDefaultPage() string {
	return fmt.Sprintf("    Alias %s %s/%s/\n    ErrorDocument 404 %sstate.html\n",
		statePagesPath, statePagesMount, core.ProxyDefaultPageFolder, statePagesPath)
}

// GenerateApacheCompose mirrors generateNginxCompose's shape. When shibboleth
// is true, the apache service is built from a generated Dockerfile
// (proxy/apache-shib/) instead of a plain upstream image, since Shibboleth
// support requires packages/a daemon no stock Apache image ships.
func GenerateApacheCompose(httpPort, httpsPort int, sslType, sslEmail string, shibboleth bool, idpMetadata string) string {
	var sb strings.Builder
	sb.WriteString(proxyComposeHeader(sslType, httpPort, httpsPort))
	sb.WriteString("  apache:\n")
	if shibboleth {
		sb.WriteString("    build:\n")
		sb.WriteString("      context: ./apache-shib\n")
		sb.WriteString("      args:\n")
		sb.WriteString("        BASE_IMAGE: " + core.ImageShibbolethBase + "\n")
	} else {
		sb.WriteString("    image: " + core.ImageHttpd + "\n")
	}
	sb.WriteString("    container_name: " + proxyContainerName("apache") + "\n")
	sb.WriteString("    restart: always\n")
	sb.WriteString("    labels:\n")
	sb.WriteString("      - " + core.ComponentLabel + "=" + core.ProxyCompanion.Component + "\n")
	sb.WriteString(managedLabelLines())
	sb.WriteString("    ports:\n")
	sb.WriteString(fmt.Sprintf("      - \"%d:80\"\n", httpPort))
	sslEnabled := core.ProxyHTTPS(sslType)
	if sslEnabled {
		sb.WriteString(fmt.Sprintf("      - \"%d:443\"\n", httpsPort))
	}
	sb.WriteString("    volumes:\n")
	sb.WriteString("      - ./httpd.conf:/usr/local/apache2/conf/httpd.conf:ro\n")
	sb.WriteString(statePagesVolume())
	switch sslType {
	case core.SSLSelfSigned, core.SSLCustom:
		sb.WriteString("      - ./ssl:/etc/apache2/ssl:ro\n")
	case core.SSLLetsEncrypt:
		sb.WriteString("      - ./certbot/served:" + servedCertsMount + ":ro\n")
		sb.WriteString("      - ./certbot/www:/var/www/certbot:ro\n")
	}
	sb.WriteString("      - ./logs:/usr/local/apache2/logs\n")
	if shibboleth {
		sb.WriteString("      - ./shibboleth2.xml:/etc/shibboleth/shibboleth2.xml:ro\n")
		sb.WriteString("      - ./attribute-map.xml:/etc/shibboleth/attribute-map.xml:ro\n")
		sb.WriteString("      - ./sp-cert.pem:/etc/shibboleth/sp-cert.pem:ro\n")
		sb.WriteString("      - ./sp-key.pem:/etc/shibboleth/sp-key.pem:ro\n")
		if idpMetadata != "" && !strings.HasPrefix(idpMetadata, "http://") && !strings.HasPrefix(idpMetadata, "https://") {
			// the long form, quoted: a path may hold spaces, a colon or a #
			sb.WriteString("      - type: bind\n")
			sb.WriteString("        source: '" + strings.ReplaceAll(idpMetadata, "'", "''") + "'\n")
			sb.WriteString("        target: /etc/shibboleth/idp-metadata.xml\n")
			sb.WriteString("        read_only: true\n")
		}
	}
	sb.WriteString(proxyServiceNetworks(false))

	if sslType == core.SSLLetsEncrypt {
		// Apache's documented graceful-restart signal is USR1 (unlike
		// nginx's HUP) — verified against httpd's own signal-handling docs.
		sb.WriteString(certbotService(sslEmail, "apache", "USR1"))
	}

	if block := proxyNetworksBlock(false); block != "" {
		sb.WriteString("\n" + block)
	}
	return sb.String()
}

// writeApacheFiles writes what Apache needs, with Shibboleth when settings
// have it on (see writeProxyFiles).
func writeApacheFiles(proxyDir string, settings ProxySettings) error {
	if err := ensureProxyCertificate(proxyDir, settings.SSL, "Apache"); err != nil {
		return err
	}

	if settings.Shibboleth {
		if err := writeShibbolethFiles(proxyDir, settings); err != nil {
			return err
		}
	} else {
		_ = os.RemoveAll(filepath.Join(proxyDir, "apache-shib"))
		_ = os.Remove(filepath.Join(proxyDir, "shibboleth2.xml"))
	}

	httpdConfContent := GenerateApacheConf(settings.SSL, settings.HTTPSPort, settings.Shibboleth)
	if err := os.WriteFile(filepath.Join(proxyDir, "httpd.conf"), []byte(httpdConfContent), 0644); err != nil {
		return err
	}

	composeContent := GenerateApacheCompose(settings.HTTPPort, settings.HTTPSPort, settings.SSL, settings.SSLEmail, settings.Shibboleth, settings.IdpMetadata)
	return writeProxyCompose(proxyDir, composeContent, settings)
}
