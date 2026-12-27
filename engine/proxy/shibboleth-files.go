package proxy

import (
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// shibbolethLocations are the lines of an instance's virtual host that hand
// its Shibboleth addresses to mod_shib; appID "" uses the service provider's
// default application.
func shibbolethLocations(appID, indent string) string {
	var lines []string
	application := func() {
		if appID != "" {
			lines = append(lines, "    ShibRequestSetting applicationId "+appID)
		}
	}
	lines = append(lines, "<Location /Shibboleth.sso/>", "    SetHandler shib", "    ProxyPass !")
	application()
	// The ELN's Shibboleth sign-in (omniauth-shibboleth, request type
	// "header") reads the user's attributes as request headers here, and
	// fails without a session: start one, and hand the attributes to the ELN
	// (mod_shib refuses forged copies).
	lines = append(lines, "</Location>", "", "<Location "+core.ElnShibbolethCallbackPath+">",
		"    AuthType shibboleth", "    ShibRequestSetting requireSession true")
	application()
	lines = append(lines, "    ShibUseHeaders On", "    Require shib-session", "</Location>")
	var sb strings.Builder
	for _, line := range lines {
		if line != "" {
			sb.WriteString(indent + line)
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// shibbolethAppID is the applicationId of an instance: its own, else its name.
func shibbolethAppID(inst namedInstance) string {
	if inst.ShibbolethAppID != "" {
		return inst.ShibbolethAppID
	}
	return inst.Name
}

// ShibbolethEntityID is the name the service provider of the instance at
// accessAddress has at the IdP. It stays the same when the proxy's port or
// certificate changes.
func ShibbolethEntityID(accessAddress string) string {
	return "https://" + core.GetHost(accessAddress) + "/shibboleth"
}

// generateShibbolethConfig builds shibboleth2.xml's RequestMapper (one
// Host/Path pair per instance, keyed by the same getHost helper the httpd
// vhosts use) and ApplicationOverride blocks (one per instance, id/entityID
// from that instance's own app ID). idpMetadata is a required, user-supplied
// URL or file path — the actual IdP federation trust can't be fabricated;
// chemOrc only generates the skeleton around it. idpEntityID, when known
// (see shibbolethIdpEntityID), is the IdP a plain /Shibboleth.sso/Login
// sends users to. Without SSL, the session cookie and handlers work over
// plain HTTP. supportContact is the address the SP's error pages name.
func generateShibbolethConfig(instances map[string]core.Instance, idpMetadata, idpEntityID, supportContact string, sslEnabled, own bool) string {
	var sb strings.Builder
	// SPConfig's content model requires a strict child order — confirmed
	// against real shibd 3.4.1 schema validation errors during end-to-end
	// testing: (Extensions?,OutOfProcess?,InProcess?,
	// (UnixListener|TCPListener|Listener) [required, not optional],
	// StorageService*,DataSealer?,SessionCache?,ReplayCache?,ArtifactMap?,
	// RequestMapper?,ApplicationDefaults,SecurityPolicyProvider [also
	// required],ProtocolProvider?,TransportOption*,Signature?). The required
	// Listener and SecurityPolicyProvider elements must be present: shibd
	// rejects a file without them outright (parse error, refused to start), so
	// both are included below.
	// security-policy.xml ships with the libapache2-mod-shib/shibboleth-sp
	// Debian package at /etc/shibboleth/security-policy.xml, so referencing
	// it by relative path works out of the box without chemOrc generating it.
	sb.WriteString(`<SPConfig xmlns="urn:mace:shibboleth:3.0:native:sp:config"
    xmlns:conf="urn:mace:shibboleth:3.0:native:sp:config"
    clockSkew="` + strconv.Itoa(int(core.ShibbolethClockSkew.Seconds())) + `">
`)
	// An institution's own Apache keeps its distribution's socket, and the
	// lines of its virtual hosts name the applicationId.
	if !own {
		sb.WriteString(`    <UnixListener address="/run/shibboleth/shibd.sock"/>
    <RequestMapper type="Native">
        <RequestMap>
`)
		for _, inst := range proxiedInstances(instances) {
			sb.WriteString(fmt.Sprintf("            <Host name=%s>\n", xmlQuoted(core.GetHost(inst.AccessAddress))))
			sb.WriteString(fmt.Sprintf("                <Path name=\"Shibboleth.sso\" applicationId=%s authType=\"shibboleth\" requireSession=\"false\"/>\n", xmlQuoted(shibbolethAppID(inst))))
			sb.WriteString("            </Host>\n")
		}
		sb.WriteString("        </RequestMap>\n")
		sb.WriteString("    </RequestMapper>\n\n")
	}

	sb.WriteString(fmt.Sprintf("    <ApplicationDefaults entityID=%s>\n", xmlQuoted(core.ShibbolethDefaultEntityID)))
	// The shorthand handler set of the Shibboleth SP 3 default
	// configuration: without it, the SP served no metadata, status or
	// session pages, and redirectLimit unset made it an open redirector.
	cookieProps, handlerSSL := "http", "false"
	if sslEnabled {
		cookieProps, handlerSSL = "https", "true"
	}
	sb.WriteString(fmt.Sprintf("        <Sessions lifetime=\"28800\" timeout=\"3600\" relayState=\"ss:mem\" checkAddress=\"false\" handlerSSL=%s handlerURL=\"/Shibboleth.sso\" cookieProps=%s redirectLimit=\"exact\">\n", xmlQuoted(handlerSSL), xmlQuoted(cookieProps)))
	if idpEntityID != "" {
		sb.WriteString(fmt.Sprintf("            <SSO entityID=%s>SAML2</SSO>\n", xmlQuoted(idpEntityID)))
	} else {
		sb.WriteString("            <SSO>SAML2</SSO>\n")
	}
	sb.WriteString("            <Logout>SAML2 Local</Logout>\n")
	sb.WriteString("            <Handler type=\"MetadataGenerator\" Location=\"/Metadata\" signing=\"false\"/>\n")
	sb.WriteString("            <Handler type=\"Status\" Location=\"/Status\" acl=\"127.0.0.1 ::1\"/>\n")
	sb.WriteString("            <Handler type=\"Session\" Location=\"/Session\" showAttributeValues=\"false\"/>\n")
	sb.WriteString("            <Handler type=\"DiscoveryFeed\" Location=\"/DiscoFeed\"/>\n")
	sb.WriteString("        </Sessions>\n")
	if supportContact != "" {
		sb.WriteString(fmt.Sprintf("        <Errors supportContact=\"%s\"/>\n", html.EscapeString(supportContact)))
	}
	// MetadataProvider takes either a remote `url` (fetched and cached to
	// backingFilePath) or a local `path` (mounted in directly, see
	// GenerateApacheCompose) — the shipped-in-container filename is always
	// "idp-metadata.xml" either way, matching the compose mount target.
	if strings.HasPrefix(idpMetadata, "http://") || strings.HasPrefix(idpMetadata, "https://") {
		sb.WriteString(fmt.Sprintf("        <MetadataProvider type=\"XML\" url=%s backingFilePath=\"idp-metadata.xml\" reloadInterval=\"7200\"/>\n", xmlQuoted(idpMetadata)))
	} else {
		sb.WriteString("        <MetadataProvider type=\"XML\" path=\"idp-metadata.xml\"/>\n")
	}
	// The attribute rules the package ships: without them shibd passes
	// no attributes (eppn, mail, ...) on.
	sb.WriteString("        <AttributeExtractor type=\"XML\" validate=\"true\" reloadChanges=\"false\" path=\"attribute-map.xml\"/>\n")
	sb.WriteString("        <AttributeFilter type=\"XML\" validate=\"true\" path=\"attribute-policy.xml\"/>\n")
	// chemOrc's own image copies the key to a file of shibd's account at start.
	keyPath := "sp-key.pem"
	if !own {
		keyPath = "/run/shibboleth/sp-key.pem"
	}
	sb.WriteString(fmt.Sprintf("        <CredentialResolver type=\"File\" key=%s certificate=\"sp-cert.pem\"/>\n\n", xmlQuoted(keyPath)))

	for _, inst := range proxiedInstances(instances) {
		name := inst.Name
		appID := inst.ShibbolethAppID
		if appID == "" {
			appID = name
		}
		sb.WriteString(fmt.Sprintf("        <ApplicationOverride id=%s entityID=%s/>\n", xmlQuoted(appID), xmlQuoted(ShibbolethEntityID(inst.AccessAddress))))
	}
	sb.WriteString("    </ApplicationDefaults>\n")
	sb.WriteString("    <SecurityPolicyProvider type=\"XML\" validate=\"true\" path=\"security-policy.xml\"/>\n")
	// The package's protocols.xml: without it shibd logged "no
	// ProtocolProvider, SSO auto-configure unsupported" and <SSO> did nothing.
	sb.WriteString("    <ProtocolProvider type=\"XML\" validate=\"true\" reloadChanges=\"false\" path=\"protocols.xml\"/>\n")
	sb.WriteString("</SPConfig>\n")
	return sb.String()
}

// generateShibbolethDockerfile builds a custom image with Apache + the
// Shibboleth SP (mod_shib + shibd), since the stock httpd:alpine image can't
// support Shibboleth (mod_shib is a Debian/Ubuntu apt package, not available
// on Alpine, and needs a separate shibd daemon running alongside Apache in
// the same container — following the same shape every real-world Docker
// packaging of this uses: Debian + apache2 + libapache2-mod-shib + supervisor).
// Content lives at payload/proxy/apache-shib/Dockerfile (see its own comments
// for the tmpfiles-rule/systemd rationale).
func generateShibbolethDockerfile() string {
	return readEmbeddedProxyFile("payload/proxy/apache-shib/Dockerfile")
}

// generateShibbolethSupervisorConf runs both apache2 and shibd as sibling
// processes in the same container — mod_shib talks to shibd over a local
// socket, so both must be alive together. Content lives at
// payload/proxy/apache-shib/supervisord.conf.
func generateShibbolethSupervisorConf() string {
	return readEmbeddedProxyFile("payload/proxy/apache-shib/supervisord.conf")
}

// GenerateShibbolethAttributeMap is the attribute map chemOrc mounts over the
// package's /etc/shibboleth/attribute-map.xml: Debian's default has mail,
// givenName and sn commented out, which the ELN's Shibboleth sign-in needs.
// Content lives at payload/proxy/apache-shib/attribute-map.xml.
func GenerateShibbolethAttributeMap() string {
	return readEmbeddedProxyFile("payload/proxy/apache-shib/attribute-map.xml")
}

// xmlQuoted is v as a quoted XML attribute value: escaped for XML (Go's %q
// escapes for Go, which an XML parser reads differently).
func xmlQuoted(v string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(v))
	return `"` + b.String() + `"`
}

// writeShibbolethFiles writes what chemOrc's own Apache needs for Shibboleth:
// its image's build files, the SP's key (kept when there is one) and the SP's
// configuration.
func writeShibbolethFiles(proxyDir string, settings ProxySettings) error {
	if strings.TrimSpace(settings.IdpMetadata) == "" {
		return errors.New("the IdP's metadata (an https address or a file) is required when Shibboleth is on")
	}
	shibDir := filepath.Join(proxyDir, "apache-shib")
	_ = os.MkdirAll(shibDir, 0755)
	if err := os.WriteFile(filepath.Join(shibDir, "Dockerfile"), []byte(generateShibbolethDockerfile()), 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(shibDir, "supervisord.conf"), []byte(generateShibbolethSupervisorConf()), 0644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(proxyDir, "attribute-map.xml"), []byte(GenerateShibbolethAttributeMap()), 0644); err != nil {
		return err
	}
	spCertPath := filepath.Join(proxyDir, "sp-cert.pem")
	spKeyPath := filepath.Join(proxyDir, "sp-key.pem")
	if _, err := os.Stat(spCertPath); os.IsNotExist(err) || !RsaCertificate(spCertPath) {
		if err == nil {
			core.LogInfo("The Shibboleth SP certificate is not RSA, which the SP needs to sign requests; making a new one: register the SP's new metadata (/Shibboleth.sso/Metadata) with the IdP")
		} else {
			core.LogInfo("Generating the Shibboleth SP certificate...")
		}
		if errCert := GenerateShibbolethSPCert(spCertPath, spKeyPath, settings.spKeyBits()); errCert != nil {
			return fmt.Errorf("failed to generate Shibboleth SP certificate: %w", errCert)
		}
	}
	instances, err := core.GetInstances()
	if err != nil {
		instances = map[string]core.Instance{}
	}
	shibConfContent := generateShibbolethConfig(instances, settings.IdpMetadata, settings.IdpEntityID, settings.ShibbolethContact, settings.SSL != core.SSLNone, false)
	return os.WriteFile(filepath.Join(proxyDir, "shibboleth2.xml"), []byte(shibConfContent), 0644)
}
