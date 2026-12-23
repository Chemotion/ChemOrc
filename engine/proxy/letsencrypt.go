package proxy

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// Let's Encrypt with nginx and Apache. (Traefik asks for its certificates
// itself, one per router.)
//
// Every routed host name has a certificate of its own, so one that Let's
// Encrypt refuses (no DNS entry yet, say) never holds up the others. Two
// folders keep the two sides apart:
//
//   - proxy/certbot/conf is certbot's: its account and its certificates.
//   - proxy/certbot/served/<host> is what the web server reads. chemOrc puts
//     a self-signed placeholder there, so the web server starts (and serves
//     the ACME challenge) before there is a certificate; the certbot
//     container copies each certificate there once it has it.
//
// The web server therefore always finds a certificate, whatever certbot does.

const (
	// servedCertsMount is where the web server's container has the served
	// folder.
	servedCertsMount = "/etc/chemorc-certs"
	// servedDefault is the served folder of the default HTTPS server, which
	// answers unknown host names. A host name can't contain an underscore.
	servedDefault = "_default"
)

// servedHost is the name of a host's folder in served.
func servedHost(accessAddress string) string {
	return strings.ToLower(sanitizeDomain(core.GetHost(accessAddress)))
}

// servedCertFiles are the certificate and key the web server reads for host
// (or servedDefault), as paths in its container.
func servedCertFiles(host string) (certFile, keyFile string) {
	return servedCertsMount + "/" + host + "/fullchain.pem", servedCertsMount + "/" + host + "/privkey.pem"
}

// letsEncryptHosts are the host names a certificate is requested for: the
// public ones of the routed instances, in instance-name order.
func letsEncryptHosts(instances map[string]core.Instance) (hosts []string) {
	for _, inst := range proxiedInstances(instances) {
		if host := servedHost(inst.AccessAddress); core.PublicHostNameProblem(host) == "" {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// ensureServedCertificates puts a self-signed placeholder where the web
// server reads the certificate of each routed host, and of the default
// server, when there is none yet. Let's Encrypt's certificates are left
// alone; a placeholder near its end is made again.
func ensureServedCertificates(proxyDir, server string) error {
	instances, err := core.GetInstances()
	if err != nil {
		instances = map[string]core.Instance{}
	}
	hosts := []string{servedDefault}
	for _, inst := range proxiedInstances(instances) {
		hosts = append(hosts, servedHost(inst.AccessAddress))
	}
	for _, host := range hosts {
		dir := filepath.Join(proxyDir, "certbot", "served", host)
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
		certPath, keyPath := filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
		if _, err := os.Stat(certPath); err == nil {
			if _, err := renewOwnCertificate(certPath, keyPath, server, time.Now()); err != nil {
				return err
			}
			continue
		}
		if err := GenerateSelfSignedCert(certPath, keyPath); err != nil {
			return fmt.Errorf("failed to generate the placeholder certificate for %s: %w", host, err)
		}
	}
	return nil
}

// certbotService is the certbot container of the proxy's compose file, for
// the web server webServer, which reloads its certificates on signal. "" when
// no instance has a public host name to request a certificate for.
func certbotService(sslEmail, webServer, signal string) string {
	instances, err := core.GetInstances()
	if err != nil {
		instances = map[string]core.Instance{}
	}
	hosts := letsEncryptHosts(instances)
	if len(hosts) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n  certbot:\n")
	sb.WriteString("    image: " + core.ImageCertbot + "\n")
	sb.WriteString("    container_name: " + proxyContainerName("certbot") + "\n")
	sb.WriteString("    restart: always\n")
	sb.WriteString("    labels:\n")
	sb.WriteString("      - " + core.ComponentLabel + "=certbot\n")
	sb.WriteString(managedLabelLines())
	sb.WriteString("    volumes:\n")
	sb.WriteString("      - ./certbot/conf:/etc/letsencrypt\n")
	sb.WriteString("      - ./certbot/www:/var/www/certbot\n")
	sb.WriteString("      - ./certbot/served:/served\n")
	sb.WriteString("      - /var/run/docker.sock:/var/run/docker.sock:ro\n")
	sb.WriteString(certbotEntrypoint(sanitizeEmail(sslEmail), hosts, proxyContainerName(webServer), signal))
	return sb.String()
}

// certbotEntrypoint is the compose line of the certbot container's
// entrypoint, a loop over hosts. For each host it asks certbot for the
// certificate (certbot renews one that is near its end and leaves any other
// as it is) and copies one the web server doesn't have yet into the served
// folder; then the web server (container) reloads (signal: HUP for nginx,
// USR1 for Apache). Each host logs its own outcome and fails on its own.
//
// It runs every 12 hours; after a failure an hour later, so a host whose DNS
// entry arrives late doesn't wait half a day, and Let's Encrypt's limit of 5
// failed attempts per host and hour is kept. The first run waits for the web
// server, which has to answer the challenge, to be up. changed outlives a
// round, so a reload that failed is tried again.
//
// The script stands in single quotes: it must not contain any.
func certbotEntrypoint(email string, hosts []string, proxyContainer, signal string) string {
	script := fmt.Sprintf(`trap "exit 0" 15; changed=; sleep 30 & wait $!; `+
		`while :; do pause=12h; `+
		`for h in %[1]s; do L=/etc/letsencrypt/live/$h; S=/served/$h; `+
		`if certbot certonly --webroot -w /var/www/certbot --non-interactive --keep-until-expiring --agree-tos --email %[2]s --no-eff-email %[3]s --cert-name $h -d $h; `+
		`then echo "chemOrc: $h: the certificate is up to date"; `+
		`else echo "chemOrc: $h: no certificate, the reason is above; trying again in an hour"; pause=1h; fi; `+
		`if [ -f "$L/fullchain.pem" ] && ! cmp -s "$L/fullchain.pem" "$S/fullchain.pem"; then `+
		`mkdir -p "$S" && cp "$L/privkey.pem" "$S/privkey.new" && chmod 600 "$S/privkey.new" && cp "$L/fullchain.pem" "$S/fullchain.new" && chmod 644 "$S/fullchain.new" `+
		`&& mv "$S/privkey.new" "$S/privkey.pem" && mv "$S/fullchain.new" "$S/fullchain.pem" && changed=1 && echo "chemOrc: $h: new certificate handed to the web server"; fi; `+
		`done; `+
		`if [ -n "$changed" ]; then { command -v curl || apk add --no-cache curl; } >/dev/null; `+
		`if curl -sf -o /dev/null --unix-socket /var/run/docker.sock -X POST "http://localhost/containers/%[4]s/kill?signal=%[5]s"; `+
		`then changed=; else echo "chemOrc: the web server could not be told to reload; trying again in an hour"; pause=1h; fi; fi; `+
		`sleep $pause & wait $!; done`,
		strings.Join(hosts, " "), email, certbotKeyArgs(), proxyContainer, signal)
	// Compose turns $$ into $; the YAML value is double-quoted
	script = strings.ReplaceAll(script, "$", "$$")
	script = strings.ReplaceAll(script, `"`, `\"`)
	return "    entrypoint: \"/bin/sh -c '" + script + "'\"\n"
}

// certbotKeyArgs are certbot's arguments for the key of the certificates it
// requests (ECDSA on CertKeyCurve, P-256: certbot's own default). Certbot
// keeps the key type of an existing certificate until it renews it.
func certbotKeyArgs() string {
	return "--key-type " + core.CertbotKeyType + " --elliptic-curve " + core.CertKeyCurve
}

// LetsEncryptEmailHelp and LetsEncryptHostHelp explain what Let's Encrypt
// needs, where the CLI and the dashboard ask for it.
const (
	LetsEncryptEmailHelp = "Your own email address, or your team's. Let's Encrypt registers your certificates to it and writes to it about them, " +
		"for example when one has to be revoked. It is not sent to the Chemotion team."
	LetsEncryptHostHelp = "Let's Encrypt gives certificates to public host names only. A public host name is the full name of this server on the internet " +
		"(a fully qualified domain name, FQDN), such as eln.chem.example.org; not localhost, not an IP address and not a short name like eln. " +
		"It must already point to this server in DNS, and Let's Encrypt must be able to reach this server from the internet: " +
		"on port 80 for nginx and Apache, on port 443 for Traefik. Each instance needs a host name of its own."
)

// CustomCertificateHelp says what the user's own certificate has to be.
const CustomCertificateHelp = "Three files from your certificate authority, as text (PEM): the certificate, its private key, and the intermediate certificates (\"chain\") when they aren't in the first file. " +
	"chemOrc checks them and keeps its own copy. One certificate serves all instances, so it must name the host name of each one, or have a wildcard that covers them."

// ErrLetsEncryptAirgapped: the certificates come from the internet, and
// Let's Encrypt has to reach this server from there.
var ErrLetsEncryptAirgapped = core.ToError("Let's Encrypt is not available on an air-gapped installation: it has to reach this server from the internet; use --ssl-type %s or %s", core.SSLSelfSigned, core.SSLCustom)

// emailFormat is stricter than the mail standards: the address is written
// into the proxy's compose file and, for certbot, into a shell command.
var emailFormat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._%+-]*@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)

// ValidateLetsEncryptEmail refuses a missing or malformed email address.
func ValidateLetsEncryptEmail(email string) error {
	email = strings.TrimSpace(email)
	if email == "" {
		return core.ToError("Let's Encrypt needs an email address. %s", LetsEncryptEmailHelp)
	}
	if !emailFormat.MatchString(email) {
		return core.ToError("%q is not an email address. %s", email, LetsEncryptEmailHelp)
	}
	return nil
}

// CheckLetsEncrypt refuses what can never work: an air-gapped installation,
// no email address, or instances of which none has a public host name.
// Without any instance yet there is nothing to judge.
func CheckLetsEncrypt(email string) error {
	if core.Airgapped() {
		return ErrLetsEncryptAirgapped
	}
	if err := ValidateLetsEncryptEmail(email); err != nil {
		return err
	}
	instances, err := core.GetInstances()
	if err != nil || len(instances) == 0 || len(letsEncryptHosts(instances)) > 0 {
		return nil
	}
	var problems []string
	for _, inst := range sortedInstances(instances) {
		host := core.GetHost(inst.AccessAddress)
		problems = append(problems, core.ToSprintf("%s has the host name %s, which %s", inst.Name, host, core.PublicHostNameProblem(host)))
	}
	return core.ToError("no instance has a public host name (%s). %s Set one with `%s instance settings address`", strings.Join(problems, "; "), LetsEncryptHostHelp, core.CommandForCLI)
}

// ProxyWarnings are what may keep the proxy configured with settings from
// serving a trusted certificate for every instance it routes. None of it
// stops the proxy.
func ProxyWarnings(settings ProxySettings) (warnings []string) {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	if settings.Shibboleth && settings.ShibbolethContact == "" {
		warnings = append(warnings, "The Shibboleth error pages name no contact: give an address of your institution (--shibboleth-contact)")
	}
	if settings.SSL == core.SSLCustom {
		if w := uncoveredWarning(core.JoinPath(core.ProxyCompanion.Dir(), "ssl", "cert.pem")); w != "" {
			warnings = append(warnings, w)
		}
	}
	if settings.SSL != core.SSLLetsEncrypt {
		return warnings
	}
	if settings.Type == "traefik" && settings.HTTPSPort != 443 {
		warnings = append(warnings, core.ToSprintf("Let's Encrypt connects to port 443, but the proxy listens for HTTPS on %d: forward port 443 to it, or no certificate is issued", settings.HTTPSPort))
	}
	if settings.Type != "traefik" && settings.HTTPPort != 80 {
		warnings = append(warnings, core.ToSprintf("Let's Encrypt connects to port 80, but the proxy listens for HTTP on %d: forward port 80 to it, or no certificate is issued", settings.HTTPPort))
	}
	for _, inst := range proxiedInstances(instances) {
		host := servedHost(inst.AccessAddress)
		if problem := core.PublicHostNameProblem(host); problem != "" {
			warnings = append(warnings, core.ToSprintf("%s gets no Let's Encrypt certificate: its host name %s %s; browsers will warn about its self-signed one", inst.Name, host, problem))
		} else if _, err := core.LookupHost(host); err != nil {
			core.LogDecision("", "dns lookup").Str("host", host).Err(err).Str("choice", "warn").Msg("The host name was not found")
			warnings = append(warnings, core.ToSprintf("%s: the host name %s was not found in DNS; Let's Encrypt gives a certificate only once it points to this server (it is tried again by itself)", inst.Name, host))
		}
	}
	return warnings
}

// warnProxySettings logs ProxyWarnings.
func warnProxySettings(settings ProxySettings) {
	for _, w := range ProxyWarnings(settings) {
		core.LogWarn(nil, "%s.", w)
	}
}
