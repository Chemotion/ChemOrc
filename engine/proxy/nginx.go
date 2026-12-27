package proxy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// GenerateNginxConf writes nginx.conf. httpsPort is the published HTTPS port, which the
// HTTP→HTTPS redirect must name when it isn't 443.
func GenerateNginxConf(sslType string, httpPort, httpsPort int) string {
	// $host has no port, and the ELN builds its redirects from the Host it
	// is given: a port of its own has to be added. The browser's whole Host
	// ($http_host) would let a client choose the host of those redirects.
	publicPort := ""
	if core.ProxyHTTPS(sslType) {
		publicPort = httpsPortSuffix(httpsPort)
	} else if httpPort > 0 && httpPort != 80 {
		publicPort = fmt.Sprintf(":%d", httpPort)
	}
	var sb strings.Builder
	sb.WriteString("# Managed by chemOrc - Nginx Reverse Proxy Configuration\n")
	// Docker's DNS. nginx looks each instance's eln up per request (see
	// proxy_pass below), and again 10 s later at most: a restarted eln may
	// have another address on its network.
	sb.WriteString("resolver 127.0.0.11 valid=10s;\n")
	// nginx refuses request bodies over 1 MiB by default (413): every ELN
	// upload above that failed through this proxy.
	sb.WriteString(fmt.Sprintf("client_max_body_size %s;\n", core.ProxyMaxBodySize))
	sb.WriteString(fmt.Sprintf("proxy_read_timeout %ds;\n\n", int(core.ProxyAnswerTimeout.Seconds())))
	sb.WriteString(nginxStateMap())
	if core.ProxyHTTPS(sslType) {
		// The TLS policy, for every server below (http level). Written
		// out, not left to the image's defaults: an image update must not
		// change it quietly. nginx 1.30 with OpenSSL 3.5 knows the hybrid
		// post-quantum group; ssl_ecdh_curve takes OpenSSL's group list.
		sb.WriteString("# TLS policy (chemOrc, see docs/reference/security.md)\n")
		sb.WriteString(fmt.Sprintf("ssl_protocols %s;\n", core.NginxTLSProtocols()))
		sb.WriteString(fmt.Sprintf("ssl_ecdh_curve %s;\n\n", core.TLSGroupList()))
	}

	sb.WriteString("server {\n")
	sb.WriteString("    listen 80 default_server;\n")
	sb.WriteString("    server_name _;\n")
	if sslType == core.SSLLetsEncrypt {
		sb.WriteString("    location /.well-known/acme-challenge/ {\n")
		sb.WriteString("        root /var/www/certbot;\n")
		sb.WriteString("    }\n")
	}
	// in a location: a return at server level runs before any location
	// is matched, so the ACME challenge above was never served
	sb.WriteString("    location / {\n")
	sb.WriteString("        return 404;\n")
	sb.WriteString("    }\n")
	sb.WriteString(nginxDefaultPage())
	sb.WriteString("}\n\n")

	instances, err := core.GetInstances()
	if err != nil {
		instances = map[string]core.Instance{}
	}
	if core.ProxyHTTPS(sslType) {
		// A request for a host no instance serves (or any request while no
		// instance has a public host name) needs an HTTPS server too:
		// without one nginx drops the connection on :443. It answers 404,
		// as the default server on :80 does, with the certificate the
		// instance servers use; with Let's Encrypt, where each host has its
		// own, with a self-signed one, not ssl_reject_handshake.
		certFile, keyFile := "/etc/nginx/ssl/cert.pem", "/etc/nginx/ssl/key.pem"
		if sslType == core.SSLLetsEncrypt {
			certFile, keyFile = servedCertFiles(servedDefault)
		}
		sb.WriteString("# Default HTTPS server: unknown host names get 404 and the default page\n")
		sb.WriteString("server {\n")
		sb.WriteString("    listen 443 ssl default_server;\n")
		sb.WriteString("    server_name _;\n")
		sb.WriteString(fmt.Sprintf("    ssl_certificate %s;\n", certFile))
		sb.WriteString(fmt.Sprintf("    ssl_certificate_key %s;\n", keyFile))
		sb.WriteString("    location / {\n")
		sb.WriteString("        return 404;\n")
		sb.WriteString("    }\n")
		sb.WriteString(nginxDefaultPage())
		sb.WriteString("}\n\n")
	}
	if proxied := proxiedInstances(instances); len(proxied) > 0 {
		for _, inst := range proxied {
			host := core.GetHost(inst.AccessAddress)

			sb.WriteString(fmt.Sprintf("# Instance: %s\n", inst.Name))
			switch sslType {
			case core.SSLSelfSigned, core.SSLCustom:
				sb.WriteString("server {\n")
				sb.WriteString("    listen 80;\n")
				sb.WriteString(fmt.Sprintf("    server_name %s;\n", host))
				sb.WriteString(fmt.Sprintf("    return 301 https://$host%s$request_uri;\n", httpsPortSuffix(httpsPort)))
				sb.WriteString("}\n\n")

				sb.WriteString("server {\n")
				sb.WriteString("    listen 443 ssl;\n")
				sb.WriteString(fmt.Sprintf("    server_name %s;\n", host))
				sb.WriteString("    ssl_certificate /etc/nginx/ssl/cert.pem;\n")
				sb.WriteString("    ssl_certificate_key /etc/nginx/ssl/key.pem;\n")
			case core.SSLLetsEncrypt:
				sb.WriteString("server {\n")
				sb.WriteString("    listen 80;\n")
				sb.WriteString(fmt.Sprintf("    server_name %s;\n", host))
				sb.WriteString("    location /.well-known/acme-challenge/ {\n")
				sb.WriteString("        root /var/www/certbot;\n")
				sb.WriteString("    }\n")
				sb.WriteString("    location / {\n")
				sb.WriteString(fmt.Sprintf("        return 301 https://$host%s$request_uri;\n", httpsPortSuffix(httpsPort)))
				sb.WriteString("    }\n")
				sb.WriteString("}\n\n")

				sb.WriteString("server {\n")
				sb.WriteString("    listen 443 ssl;\n")
				sb.WriteString(fmt.Sprintf("    server_name %s;\n", host))
				certFile, keyFile := servedCertFiles(servedHost(inst.AccessAddress))
				sb.WriteString(fmt.Sprintf("    ssl_certificate %s;\n", certFile))
				sb.WriteString(fmt.Sprintf("    ssl_certificate_key %s;\n", keyFile))
			default:
				sb.WriteString("server {\n")
				sb.WriteString("    listen 80;\n")
				sb.WriteString(fmt.Sprintf("    server_name %s;\n", host))
			}

			sb.WriteString("\n")
			sb.WriteString(fmt.Sprintf("    add_header Content-Security-Policy \"%s\" ;\n\n", core.ProxyContentSecurityPolicy))
			// The ELN signs in whoever the headers name there: see
			// core.ElnShibbolethCallbackPath.
			sb.WriteString("    location ^~ " + core.ElnShibbolethCallbackPath + " {\n")
			sb.WriteString("        return 403;\n")
			sb.WriteString("    }\n")
			sb.WriteString("    location / {\n")
			// eln on the instance's own network with the proxy, at the
			// port it listens on in its container. Through a variable, so
			// nginx resolves the name per request: a plain name must
			// resolve when nginx starts, so nginx wouldn't start while any
			// routed instance is down.
			sb.WriteString(fmt.Sprintf("        set $eln http://%s:%d;\n", elnProxyAlias(inst.Instance.Name), core.ElnContainerPort))
			sb.WriteString("        proxy_pass $eln;\n")
			sb.WriteString("        proxy_set_header Host $host" + publicPort + ";\n")
			sb.WriteString("        proxy_set_header X-Real-IP $remote_addr;\n")
			sb.WriteString("        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;\n")
			sb.WriteString("        proxy_set_header X-Forwarded-Proto $scheme;\n")
			sb.WriteString("    }\n")
			// 502 is nginx's own answer for an ELN it can't reach; what the
			// ELN answers itself passes as it is.
			sb.WriteString("    error_page 502 =503 " + statePagesPath + "$eln_state;\n")
			sb.WriteString(nginxStateLocation(host))
			sb.WriteString("}\n\n")
		}
	} else {
		sb.WriteString("# No instances with a public host name in chem_orc.yml\n")
	}

	return sb.String()
}

func generateNginxCompose(httpPort, httpsPort int, sslType string, sslEmail string) string {
	var sb strings.Builder
	// No top-level `version:` key: the Compose Specification deprecated it
	// (docker compose ignores it with a warning; some tooling now rejects it).
	sb.WriteString(proxyComposeHeader(sslType, httpPort, httpsPort))
	sb.WriteString("  nginx:\n")
	sb.WriteString("    image: " + core.ImageNginx + "\n")
	sb.WriteString("    container_name: " + proxyContainerName("nginx") + "\n")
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
	sb.WriteString("      - ./nginx.conf:/etc/nginx/conf.d/default.conf:ro\n")
	sb.WriteString(statePagesVolume())
	switch sslType {
	case core.SSLSelfSigned, core.SSLCustom:
		sb.WriteString("      - ./ssl:/etc/nginx/ssl:ro\n")
	case core.SSLLetsEncrypt:
		sb.WriteString("      - ./certbot/served:" + servedCertsMount + ":ro\n")
		sb.WriteString("      - ./certbot/www:/var/www/certbot:ro\n")
	}
	sb.WriteString("      - ./logs:/var/log/nginx\n")
	sb.WriteString(proxyServiceNetworks(false))

	if sslType == core.SSLLetsEncrypt {
		sb.WriteString(certbotService(sslEmail, "nginx", "HUP"))
	}

	if block := proxyNetworksBlock(false); block != "" {
		sb.WriteString("\n" + block)
	}
	return sb.String()
}

// writeNginxFiles writes what nginx needs (see writeProxyFiles).
func writeNginxFiles(proxyDir string, settings ProxySettings) error {
	// Generate self-signed certificate if SSL is enabled and cert doesn't exist
	if err := ensureProxyCertificate(proxyDir, settings.SSL, "Nginx"); err != nil {
		return err
	}

	// Generate Nginx configuration
	nginxConfContent := GenerateNginxConf(settings.SSL, settings.HTTPPort, settings.HTTPSPort)
	if err := os.WriteFile(filepath.Join(proxyDir, "nginx.conf"), []byte(nginxConfContent), 0644); err != nil {
		return err
	}

	// Generate Compose content
	composeContent := generateNginxCompose(settings.HTTPPort, settings.HTTPSPort, settings.SSL, settings.SSLEmail)
	return writeProxyCompose(proxyDir, composeContent, settings)
}
