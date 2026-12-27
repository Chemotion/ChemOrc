package proxy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// GenerateTraefikCompose writes Traefik's compose file, with its dashboard on
// dashboardPort of this machine's loopback address (0: the default).
func GenerateTraefikCompose(dashboardPort, httpPort, httpsPort int, sslType string, sslEmail string) string {
	if dashboardPort <= 0 {
		dashboardPort = core.TraefikDashboardDefaultPort
	}
	sslEnabled := traefikSSLEnabled(sslType)
	var sb strings.Builder
	// No top-level `version:` key: the Compose Specification deprecated it
	// (docker compose ignores it with a warning; some tooling now rejects it).
	sb.WriteString(proxyComposeHeader(sslType, httpPort, httpsPort))
	sb.WriteString("  traefik:\n")
	sb.WriteString("    image: " + core.ImageTraefik + "\n")
	sb.WriteString("    container_name: " + proxyContainerName("traefik") + "\n")
	sb.WriteString("    restart: always\n")
	sb.WriteString("    labels:\n")
	sb.WriteString("      - " + core.ComponentLabel + "=" + core.ProxyCompanion.Component + "\n")
	sb.WriteString(managedLabelLines())
	sb.WriteString("    command:\n")
	// The dashboard (--api.insecure: no authentication) is served on
	// Traefik's own "traefik" entrypoint, which is published on the
	// loopback address only (see ports below).
	sb.WriteString("      - \"--api.insecure=true\"\n")
	sb.WriteString("      - \"--providers.docker=true\"\n")
	sb.WriteString("      - \"--providers.docker.exposedbydefault=false\"\n")
	// Each routed eln names the network Traefik reaches it on (its own
	// with the proxy) in its traefik.docker.network label. The
	// constraint keeps this work folder's Traefik to this work folder's
	// instances when another folder on the host runs its own.
	sb.WriteString(fmt.Sprintf("      - \"--providers.docker.constraints=Label(`%s`,`%s`)\"\n", traefikProxyLabel, ProxyProjectName()))
	sb.WriteString(fmt.Sprintf("      - \"--entrypoints.web.address=:%d\"\n", httpPort))
	sb.WriteString(traefikUploadTimeout("web"))
	if sslEnabled {
		sb.WriteString(fmt.Sprintf("      - \"--entrypoints.websecure.address=:%d\"\n", httpsPort))
		sb.WriteString(traefikUploadTimeout("websecure"))
		// Plain HTTP goes to HTTPS, as with nginx and Apache. Traefik
		// takes the port from websecure's address, which is published
		// as the same port, so a port other than 443 is kept. Let's Encrypt's
		// TLS challenge runs on websecure, so it isn't affected.
		sb.WriteString("      - \"--entrypoints.web.http.redirections.entrypoint.to=websecure\"\n")
		sb.WriteString("      - \"--entrypoints.web.http.redirections.entrypoint.scheme=https\"\n")
	}
	// Access logging, off by default in Traefik — enabled unconditionally
	// (same reasoning as nginx's always-writable ./logs mount above) so
	// the Network Dashboard has something to read whenever it is configured.
	// "common" (Apache CLF) is the closest built-in format to nginx's
	// and Apache's "combined"; GoAccess reads both with one --log-format.
	sb.WriteString("      - \"--accesslog=true\"\n")
	sb.WriteString("      - \"--accesslog.filepath=/var/log/traefik/access.log\"\n")
	sb.WriteString("      - \"--accesslog.format=common\"\n")
	switch sslType {
	case core.SSLLetsEncrypt:
		sb.WriteString("      - \"--certificatesresolvers." + traefikResolver + ".acme.tlschallenge=true\"\n")
		sb.WriteString(fmt.Sprintf("      - \"--certificatesresolvers."+traefikResolver+".acme.email=%s\"\n", sanitizeEmail(sslEmail)))
		sb.WriteString("      - \"--certificatesresolvers." + traefikResolver + ".acme.storage=/letsencrypt/acme.json\"\n")
		// The certificates' key, when chemOrc names one (else Traefik's
		// default, RSA 4096). Those in acme.json keep theirs until Traefik
		// renews them.
		if core.TraefikACMEKeyType != "" {
			sb.WriteString(fmt.Sprintf("      - \"--certificatesresolvers."+traefikResolver+".acme.keytype=%s\"\n", core.TraefikACMEKeyType))
		}
	}
	if sslEnabled {
		// The dynamic file (GenerateTraefikDynamicConf): the TLS policy
		// for every router, and the certificate chemOrc provides.
		sb.WriteString("      - \"--providers.file.directory=/etc/traefik\"\n")
	}
	sb.WriteString("    ports:\n")
	sb.WriteString(fmt.Sprintf("      - \"%d:%d\"\n", httpPort, httpPort))
	if sslEnabled {
		sb.WriteString(fmt.Sprintf("      - \"%d:%d\"\n", httpsPort, httpsPort))
	}
	sb.WriteString(fmt.Sprintf("      - \"127.0.0.1:%d:%d\"\n", dashboardPort, core.TraefikInnerPort))
	sb.WriteString("    volumes:\n")
	sb.WriteString("      - /var/run/docker.sock:/var/run/docker.sock:ro\n")
	sb.WriteString("      - ./logs:/var/log/traefik\n")
	switch sslType {
	case core.SSLLetsEncrypt:
		sb.WriteString("      - ./letsencrypt:/letsencrypt\n")
	case core.SSLSelfSigned, core.SSLCustom:
		sb.WriteString("      - ./ssl:/ssl:ro\n")
	}
	if sslEnabled {
		sb.WriteString("      - ./traefik_dynamic:/etc/traefik:ro\n")
	}
	sb.WriteString(proxyServiceNetworks(true))
	sb.WriteString(statePagesService(sslType))
	if block := proxyNetworksBlock(true); block != "" {
		sb.WriteString("\n" + block)
	}
	return sb.String()
}

// GenerateTraefikDynamicConf is Traefik's dynamic file
// (traefik_dynamic/dynamic.yml, read by the file provider) for sslType;
// "" without HTTPS. Its "default" TLS options apply to every router, the
// Docker provider's too: the TLS policy is written out, not left to
// Traefik's defaults, so an image update can't change it quietly. Traefik
// takes the same group names as OpenSSL. With "custom" it also names the
// user's certificate.
func GenerateTraefikDynamicConf(sslType string) string {
	if !traefikSSLEnabled(sslType) {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("# Managed by chemOrc - Traefik dynamic configuration: TLS (see docs/reference/security.md)\n")
	sb.WriteString("tls:\n")
	sb.WriteString("  options:\n")
	sb.WriteString("    default:\n")
	sb.WriteString("      minVersion: " + core.TraefikTLSMinVersion() + "\n")
	sb.WriteString("      curvePreferences:\n")
	for _, group := range core.TLSGroups {
		sb.WriteString("        - " + group + "\n")
	}
	if sslType == core.SSLSelfSigned {
		// chemOrc's self-signed certificate (CertKeyCurve), as nginx and Apache
		// serve it, instead of the one Traefik makes (RSA 2048). It has
		// no host names, so it is the default, not an SNI match.
		sb.WriteString("  stores:\n")
		sb.WriteString("    default:\n")
		sb.WriteString("      defaultCertificate:\n")
		sb.WriteString("        certFile: /ssl/cert.pem\n")
		sb.WriteString("        keyFile: /ssl/key.pem\n")
	}
	if sslType == core.SSLCustom {
		sb.WriteString("  certificates:\n")
		sb.WriteString("    - certFile: /ssl/cert.pem\n")
		sb.WriteString("      keyFile: /ssl/key.pem\n")
	}
	return sb.String()
}

// traefikSSLEnabled reports whether sslType gives Traefik an https
// entrypoint (and so a published https port) at all.
func traefikSSLEnabled(sslType string) bool {
	return core.ProxyHTTPS(sslType)
}

// traefikProxyLabel marks an eln container with the proxy project that
// routes it; that Traefik's --providers.docker.constraints matches on it.
const traefikProxyLabel = "net.chemotion.orc.proxy"

// traefikLabels are the labels that route host to the instance's eln
// service (core.ProxyRoute). Traefik reaches eln over network, the
// instance's own with the proxy, so the target is the port eln listens on
// inside its container, not the host port the instance publishes.
func traefikLabels(instanceName, host, sslType, network string) []string {
	labels := []string{
		"traefik.enable=true",
		fmt.Sprintf("%s=%s", traefikProxyLabel, ProxyProjectName()),
		"traefik.docker.network=" + network,
		fmt.Sprintf("traefik.http.routers.%s.rule=Host(`%s`)", instanceName, host),
	}
	labels = append(labels, traefikRouterEntry(instanceName, host, sslType)...)
	// the policy nginx and Apache send, from a headers middleware
	csp := instanceName + "-csp"
	labels = append(labels,
		fmt.Sprintf("traefik.http.routers.%s.middlewares=%s", instanceName, csp),
		fmt.Sprintf("traefik.http.middlewares.%s.headers.customresponseheaders.Content-Security-Policy=%s", csp, core.ProxyContentSecurityPolicy))
	// The ELN signs in whoever the headers name at its Shibboleth address
	// (core.ElnShibbolethCallbackPath): a router of its own, which wins by
	// its longer rule, lets nobody in there. No client has that address.
	closed := instanceName + "-no-shibboleth"
	labels = append(labels,
		fmt.Sprintf("traefik.http.routers.%s.rule=Host(`%s`) && PathPrefix(`%s`)", closed, host, core.ElnShibbolethCallbackPath),
		fmt.Sprintf("traefik.http.routers.%s.middlewares=%s", closed, closed),
		fmt.Sprintf("traefik.http.routers.%s.service=%s", closed, instanceName),
		fmt.Sprintf("traefik.http.middlewares.%s.ipallowlist.sourcerange=255.255.255.255/32", closed))
	labels = append(labels, traefikRouterEntry(closed, host, sslType)...)
	return append(labels, fmt.Sprintf("traefik.http.services.%s.loadbalancer.server.port=%d", instanceName, core.ElnContainerPort))
}

// traefikRouterEntry are the labels that put a router for host on the
// entrypoint browsers use, with its certificate.
func traefikRouterEntry(router, host, sslType string) []string {
	if !traefikSSLEnabled(sslType) {
		return []string{fmt.Sprintf("traefik.http.routers.%s.entrypoints=web", router)}
	}
	labels := []string{
		fmt.Sprintf("traefik.http.routers.%s.entrypoints=websecure", router),
		fmt.Sprintf("traefik.http.routers.%s.tls=true", router),
	}
	if sslType == core.SSLLetsEncrypt && core.PublicHostNameProblem(host) == "" {
		labels = append(labels, fmt.Sprintf("traefik.http.routers.%s.tls.certresolver=%s", router, traefikResolver))
	}
	return labels
}

// traefikUploadTimeout is the option that gives a large upload through an
// entrypoint the time it needs to arrive.
func traefikUploadTimeout(entrypoint string) string {
	return fmt.Sprintf("      - \"--entrypoints.%s.transport.respondingtimeouts.readtimeout=%ds\"\n",
		entrypoint, int(core.ProxyUploadTimeout.Seconds()))
}

// writeTraefikFiles writes what Traefik needs (see writeProxyFiles).
func writeTraefikFiles(proxyDir string, settings ProxySettings) error {
	// Remove nginx.conf if exists
	_ = os.Remove(filepath.Join(proxyDir, "nginx.conf"))

	// The dynamic file: the TLS policy, and the custom certificate
	if dynamicConf := GenerateTraefikDynamicConf(settings.SSL); dynamicConf != "" {
		dynamicDir := filepath.Join(proxyDir, "traefik_dynamic")
		if err := os.MkdirAll(dynamicDir, 0755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dynamicDir, "dynamic.yml"), []byte(dynamicConf), 0644); err != nil {
			return err
		}
	} else {
		_ = os.RemoveAll(filepath.Join(proxyDir, "traefik_dynamic"))
	}
	// Traefik's ACME client keeps its certificates itself (acme.json):
	// no certbot placeholder.
	if settings.SSL != core.SSLLetsEncrypt {
		if err := ensureProxyCertificate(proxyDir, settings.SSL, "Traefik"); err != nil {
			return err
		}
	}

	if err := os.WriteFile(filepath.Join(proxyDir, "pages.conf"), []byte(generateStatePagesConf()), 0644); err != nil {
		return err
	}

	// Generate global Traefik compose.yml
	composeContent := GenerateTraefikCompose(settings.DashboardPort, settings.HTTPPort, settings.HTTPSPort, settings.SSL, settings.SSLEmail)
	return writeProxyCompose(proxyDir, composeContent, settings)
}
