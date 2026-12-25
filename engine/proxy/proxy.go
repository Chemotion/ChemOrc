package proxy

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/rs/zerolog"
	"go.yaml.in/yaml/v3"
)

// ErrShibbolethAirgapped: the Apache+Shibboleth proxy image is built on
// this host, and the build installs its packages with apt-get, which an
// air-gapped host can't reach.
var ErrShibbolethAirgapped = errors.New("chemOrc's own Apache with Shibboleth needs its proxy image, which chemOrc builds on this host by downloading Debian packages; that is not possible while air-gapped. Use your institution's Apache for Shibboleth instead")

// ConfigureProxy configures the reverse proxy settings.
// shibboleth/idpMetadata/shibKeyBits are only meaningful when proxyType is
// "apache"; shibKeyBits 0 keeps the stored size (else
// core.ShibbolethSPKeyBits).
func ConfigureProxy(proxyType string, httpPort, httpsPort int, sslType string, sslEmail string, shibboleth bool, idpMetadata string, shibKeyBits int) error {
	stored, _ := ReadProxySettings()
	return ConfigureProxyAt(0, proxyType, httpPort, httpsPort, sslType, sslEmail, shibboleth, idpMetadata, shibKeyBits, stored.ShibbolethContact, nil)
}

// ConfigureProxyAt is ConfigureProxy with the port of Traefik's dashboard
// (only with Traefik): 0 keeps the one it has, else takes the next free one;
// and with the address the Shibboleth error pages name (shibContact, only
// with Shibboleth; "" names none). certificate, only with
// core.SSLCustom, replaces the user's certificate in proxy/ssl; nil
// keeps the one there.
func ConfigureProxyAt(dashboardPort int, proxyType string, httpPort, httpsPort int, sslType string, sslEmail string, shibboleth bool, idpMetadata string, shibKeyBits int, shibContact string, certificate *CustomCertificate) (err error) {
	done := core.ActionStart("proxy configure", "")
	defer func() { done(err, recover()) }()
	if shibboleth && proxyType == "apache" && core.Airgapped() {
		return ErrShibbolethAirgapped
	}
	// only reads the settings, so a dry run refuses what a real run refuses
	before, hadProxy := ReadProxySettings()
	if hadProxy {
		if err := CheckTypeSwitch(before.Type, proxyType); err != nil {
			return err
		}
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would configure the %s reverse proxy (http=%d https=%d ssl=%s shibboleth=%t) - no files written, nothing started.", proxyType, httpPort, httpsPort, sslType, shibboleth)
		return nil
	}
	sslType = strings.ToLower(strings.TrimSpace(sslType))
	if sslType == "" {
		sslType = core.SSLNone
	}
	if !slices.Contains(core.ProxySSLTypes, sslType) {
		return fmt.Errorf("invalid sslType: %s. Must be one of: %s", sslType, strings.Join(core.ProxySSLTypes, ", "))
	}
	if proxyType != "nginx" && proxyType != "traefik" && proxyType != "apache" {
		return fmt.Errorf("unsupported proxy type: %s", proxyType)
	}
	if certificate != nil {
		if sslType != core.SSLCustom {
			return core.ToError("a certificate of your own needs the SSL type %s, not %s", core.SSLCustom, sslType)
		}
		if _, err := CheckCustomCertificate(*certificate); err != nil {
			return err
		}
	}
	if sslType == core.SSLLetsEncrypt {
		if err := CheckLetsEncrypt(sslEmail); err != nil {
			return err
		}
	}
	settings := ProxySettings{
		Type: proxyType, HTTPPort: httpPort, HTTPSPort: httpsPort,
		SSL: sslType, SSLEmail: letsEncryptEmail(sslType, sslEmail),
		Shibboleth: shibboleth && proxyType == "apache",
	}
	if proxyType == "traefik" {
		if settings.DashboardPort, err = dashboardPortFor(dashboardPort, httpPort, httpsPort, sslType); err != nil {
			return err
		}
	}
	if settings.Shibboleth {
		if settings.ShibbolethContact = strings.TrimSpace(shibContact); settings.ShibbolethContact != "" {
			if err := ValidateShibbolethContact(settings.ShibbolethContact); err != nil {
				return err
			}
		}
		if settings.IdpMetadata, err = shibbolethMetadataSource(idpMetadata); err != nil {
			return err
		}
		settings.IdpEntityID = shibbolethIdpEntityID(settings.IdpMetadata)
		if settings.ShibbolethKeyBits, err = shibbolethKeyBits(shibKeyBits); err != nil {
			return err
		}
	}
	if err := checkAdminNetworks(); err != nil {
		return err
	}
	if hadProxy {
		noteRunning(before)
	}
	// a failure from here on leaves the proxy's folder as it was
	folder := snapshotProxyFolder(core.ProxyCompanion.Dir())
	signIn := core.ReadShibbolethSettings()
	written := false
	defer func() {
		if err != nil && !written {
			folder.restore()
			putSignInBack(signIn)
			// the instances' files follow the proxy as it was
			syncProxyRouting()
		}
	}()
	if certificate != nil {
		if err := installCustomCertificate(core.ProxyCompanion.Dir(), *certificate); err != nil {
			return err
		}
	}
	if err := leaveOwnApache(); err != nil {
		return err
	}
	if err := writeProxyFiles(settings); err != nil {
		return err
	}
	if settings.Type == "traefik" && settings.SSL == core.SSLLetsEncrypt && hadProxy && before.Type != settings.Type {
		carryCertificatesToTraefik(core.ProxyCompanion.Dir())
	}
	logProxyCryptoDecisions(settings)
	warnProxyHostConflicts()
	warnProxySettings(settings)
	connectRunningInstances()
	if settings.Shibboleth {
		// Compose builds a `build:` service once and reuses that image
		// on every later `up`, so without this the image would keep the
		// Debian packages of its first build forever. --pull fetches
		// the current base image, --no-cache reruns apt-get.
		proxyDir := core.ProxyCompanion.Dir()
		core.LogInfo("Building the Apache+Shibboleth proxy image (fetches the current %s and Debian's updates)...", core.ImageShibbolethBase)
		if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "build", "--pull", "--no-cache", "apache"}); err != nil {
			return fmt.Errorf("failed to build the Apache+Shibboleth proxy image in %s: %w", proxyDir, err)
		}
	}
	written = true // the files stand; only the instances' addresses may fail now
	errRefresh := refreshPublicURLs()
	warnEnvPublicURLConflicts()
	pruneProxyNetworks()
	return errRefresh
}

// putSignInBack undoes leaveOwnApache, if it changed anything.
func putSignInBack(before core.ShibbolethSettings) {
	if !before.Own() || core.ReadShibbolethSettings().Own() {
		return
	}
	if err := SaveShibbolethSettings(before); err != nil {
		core.LogWarn(err, "The browsers reach your own Apache, but %s could not be told so again", core.DefaultConfigFilepath)
		return
	}
	if err := WriteOwnApacheFiles(); err != nil {
		core.LogWarn(err, "Could not write the files for your Apache again")
	}
}

// writeProxyFiles writes the proxy's files for settings and the current
// instances: its compose file (which also records settings, see
// proxySettingsKey), the web server's configuration, the routed instances'
// networks with the proxy, and their routing in their compose.orc.yml
// (syncProxyRouting).
// Certificates are only generated when missing, so running it again for unchanged instances rewrites the same content
// (RefreshProxy relies on that).
func writeProxyFiles(settings ProxySettings) error {
	proxyType, sslType := settings.Type, settings.SSL
	httpPort, httpsPort := settings.HTTPPort, settings.HTTPSPort
	sslEmail := settings.SSLEmail
	shibboleth, idpMetadata := settings.Shibboleth, settings.IdpMetadata
	proxyDir := core.ProxyCompanion.Dir()
	if err := os.MkdirAll(proxyDir, 0755); err != nil {
		return err
	}
	restart := retireRenamedProxy(proxyDir)
	logsDir := filepath.Join(proxyDir, core.ProxyLogFolder)
	if err := os.MkdirAll(logsDir, 0755); err != nil {
		return err
	}
	if proxyType == "nginx" {
		// Generate self-signed certificate if SSL is enabled and cert doesn't exist
		if err := ensureProxyCertificate(proxyDir, sslType, "Nginx"); err != nil {
			return err
		}

		// Generate Nginx configuration
		nginxConfContent := GenerateNginxConf(sslType, httpPort, httpsPort)
		if err := os.WriteFile(filepath.Join(proxyDir, "nginx.conf"), []byte(nginxConfContent), 0644); err != nil {
			return err
		}

		// Generate Compose content
		composeContent := generateNginxCompose(httpPort, httpsPort, sslType, sslEmail)
		if err := writeProxyCompose(proxyDir, composeContent, settings); err != nil {
			return err
		}
	} else if proxyType == "traefik" {
		// Remove nginx.conf if exists
		_ = os.Remove(filepath.Join(proxyDir, "nginx.conf"))

		// The dynamic file: the TLS policy, and the custom certificate
		if dynamicConf := GenerateTraefikDynamicConf(sslType); dynamicConf != "" {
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
		if sslType != core.SSLLetsEncrypt {
			if err := ensureProxyCertificate(proxyDir, sslType, "Traefik"); err != nil {
				return err
			}
		}

		if err := os.WriteFile(filepath.Join(proxyDir, "pages.conf"), []byte(generateStatePagesConf()), 0644); err != nil {
			return err
		}

		// Generate global Traefik compose.yml
		composeContent := GenerateTraefikComposeAt(settings.DashboardPort, httpPort, httpsPort, sslType, sslEmail)
		if err := writeProxyCompose(proxyDir, composeContent, settings); err != nil {
			return err
		}
	} else if proxyType == "apache" {
		if err := ensureProxyCertificate(proxyDir, sslType, "Apache"); err != nil {
			return err
		}

		if shibboleth {
			if strings.TrimSpace(idpMetadata) == "" {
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
			shibConfContent := generateShibbolethConfig(instances, idpMetadata, settings.IdpEntityID, settings.ShibbolethContact, sslType != core.SSLNone, false)
			if err := os.WriteFile(filepath.Join(proxyDir, "shibboleth2.xml"), []byte(shibConfContent), 0644); err != nil {
				return err
			}
		} else {
			_ = os.RemoveAll(filepath.Join(proxyDir, "apache-shib"))
			_ = os.Remove(filepath.Join(proxyDir, "shibboleth2.xml"))
		}

		httpdConfContent := GenerateApacheConf(sslType, httpsPort, shibboleth)
		if err := os.WriteFile(filepath.Join(proxyDir, "httpd.conf"), []byte(httpdConfContent), 0644); err != nil {
			return err
		}

		composeContent := GenerateApacheCompose(httpPort, httpsPort, sslType, sslEmail, shibboleth, idpMetadata)
		if err := writeProxyCompose(proxyDir, composeContent, settings); err != nil {
			return err
		}
	} else {
		return fmt.Errorf("unsupported proxy type: %s", proxyType)
	}

	// The networks the proxy's compose file names must exist before its
	// `up`; each routed instance's compose.orc.yml joins its eln to its own
	// (and carries Traefik's labels for Traefik).
	ensureProxyNetworks()
	syncProxyRouting()
	syncStatePages()
	if restart {
		if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "up", "-d", "--remove-orphans"}); err != nil {
			core.LogWarn(err, "Could not start the reverse proxy under its new name %s; run `%s system plugins proxy start`", ProxyProjectName(), core.NameCLI)
		} else {
			core.LogInfo("Started the reverse proxy under its new name %s.", ProxyProjectName())
		}
	}
	return nil
}

// shibbolethKeyBits is the RSA size of the Shibboleth SP key configure
// stores: requested when given, else the stored one, else
// core.ShibbolethSPKeyBits.
func shibbolethKeyBits(requested int) (int, error) {
	if requested == 0 {
		if stored, ok := ReadProxySettings(); ok && stored.Shibboleth && stored.ShibbolethKeyBits != 0 {
			requested = stored.ShibbolethKeyBits
		} else {
			requested = core.ShibbolethSPKeyBits
		}
	}
	if !core.ValidShibbolethSPKeyBits(requested) {
		return 0, fmt.Errorf("the Shibboleth SP key size must be %s bits, not %d", core.ShibbolethSPKeyBitsList(), requested)
	}
	return requested, nil
}

// spKeyBits is the RSA size the Shibboleth SP key of settings has to have.
func (settings ProxySettings) spKeyBits() int {
	if settings.ShibbolethKeyBits == 0 {
		return core.ShibbolethSPKeyBits
	}
	return settings.ShibbolethKeyBits
}

// logProxyCryptoDecisions records, at configure, the TLS policy the proxy
// was given and the key of its certificate (only descriptions, never key
// material). A certificate that exists keeps its key: it is replaced at its
// next renewal (certbot, Traefik's ACME client) or when regenerated, never
// by a forced reissue. The same holds for the Shibboleth SP key, whose
// replacement means registering the SP with the IdP again.
func logProxyCryptoDecisions(settings ProxySettings) {
	if settings.Shibboleth {
		spCertPath := core.JoinPath(core.ProxyCompanion.Dir(), "sp-cert.pem")
		have, wanted := core.CertKeyDescription(spCertPath), core.ToSprintf("%s %d", core.ShibbolethSPKeyAlgorithm, settings.spKeyBits())
		if have == wanted {
			core.LogDecision("", "shibboleth sp key").Str("certificate", spCertPath).Str("key", have).Int("bits", settings.spKeyBits()).
				Str("choice", wanted).Str("reason", "RSA: the SP signs with RSA-SHA256 and IdPs encrypt to an RSA key; the size is the proxy setting").
				Msgf("The Shibboleth SP key is %s.", have)
		} else {
			// shown: the admin has asked for another size
			core.LogInstance("", zerolog.InfoLevel).Str("decision", "shibboleth sp key").Str("certificate", spCertPath).Str("key", have).Int("bits", settings.spKeyBits()).
				Str("choice", "kept").Str("wanted", wanted).
				Str("reason", "replacing the SP key means registering the SP with the IdP again, so an existing key is kept").
				Msgf("Keeping the Shibboleth SP key (%s); the setting asks for %s, which a new key gets (delete sp-cert.pem and sp-key.pem in %s, configure the proxy again and register the new metadata with the IdP).", have, wanted, filepath.Dir(spCertPath))
		}
	}
	sslType := settings.SSL
	if !core.ProxyHTTPS(sslType) {
		return
	}
	core.LogDecision("", "proxy tls policy").Str("proxy", settings.Type).Strs("versions", core.TLSVersions).
		Strs("groups", core.TLSGroups).Str("reason", "hybrid post-quantum key exchange first; TLS 1.0/1.1 refused; written explicitly so an image update can't change it").
		Msgf("The %s proxy uses %s.", settings.Type, core.TLSPolicySummary())
	wanted := core.CertKeyWanted()
	if sslType == core.SSLLetsEncrypt {
		requester := "certbot"
		if settings.Type == "traefik" {
			requester = "Traefik's ACME client"
			if core.TraefikACMEKeyType == "" {
				wanted = "Traefik's default"
			}
		}
		core.LogDecision("", "certificate key").Str("proxy", settings.Type).Str("choice", wanted).Str("requester", requester).
			Str("reason", "the key type chemOrc names for its certificates (CertKeyCurve); existing certificates get it at their next renewal, no forced reissue").
			Msgf("%s requests Let's Encrypt certificates with %s keys; existing ones keep theirs until renewed.", requester, wanted)
		return
	}
	certPath := core.JoinPath(core.ProxyCompanion.Dir(), "ssl", "cert.pem")
	have := core.CertKeyDescription(certPath)
	event := core.LogDecision("", "certificate key").Str("proxy", settings.Type).Str("certificate", certPath).Str("key", have)
	switch {
	case sslType == core.SSLCustom:
		event.Str("choice", "user's certificate").Str("reason", "a custom certificate is used as given").
			Msgf("The proxy serves the certificate in %s (%s key) as given.", certPath, have)
	case have == wanted:
		event.Str("choice", wanted).Str("reason", "the key type chemOrc names for its certificates (CertKeyCurve)").
			Msgf("The proxy's self-signed certificate has an %s key.", have)
	default:
		event.Str("choice", "kept").Str("wanted", wanted).
			Str("reason", "an existing certificate is replaced only when regenerated, never by a forced reissue").
			Msgf("Keeping the proxy's self-signed certificate %s (%s key); a regenerated one gets an %s key (delete cert.pem and key.pem in %s and configure the proxy again).", certPath, have, wanted, filepath.Dir(certPath))
	}
}

// ensureProxyCertificate makes the certificate the web server (server, for
// messages) needs for sslType when there is none: chemOrc's self-signed one
// in proxy/ssl for "self-signed" (and for "custom" while the user's files
// are missing), the placeholders for Let's Encrypt's
// (ensureServedCertificates). A
// certificate that exists is kept whatever its key: a new key type arrives
// with the next renewal or regeneration (logProxyCryptoDecisions says so).
func ensureProxyCertificate(proxyDir, sslType, server string) error {
	switch sslType {
	case core.SSLSelfSigned, core.SSLCustom:
		sslDir := filepath.Join(proxyDir, "ssl")
		if err := os.MkdirAll(sslDir, 0755); err != nil {
			return err
		}
		certPath := filepath.Join(sslDir, "cert.pem")
		keyPath := filepath.Join(sslDir, "key.pem")
		if _, err := os.Stat(certPath); !os.IsNotExist(err) {
			_, errRenew := renewOwnCertificate(certPath, keyPath, server, time.Now())
			return errRenew
		}
		if sslType == core.SSLCustom {
			core.LogWarn(nil, "Custom certificate/key files not found in proxy/ssl. Generating self-signed fallback certificate for %s reverse proxy...", server)
		} else {
			core.LogInfo("Generating self-signed certificate for %s HTTPS reverse proxy...", server)
		}
		if err := GenerateSelfSignedCert(certPath, keyPath); err != nil {
			return fmt.Errorf("failed to generate self-signed certificate: %w", err)
		}
	case core.SSLLetsEncrypt:
		return ensureServedCertificates(proxyDir, server)
	}
	return nil
}

// retireRenamedProxy stops the proxy's compose project when its compose
// file names another project than ProxyProjectName: the installation's id
// changed (a key made anew, or taken over from a backup), and the project
// under the new name would find the ports taken. It reports
// whether that proxy was running, so the caller starts it again under its
// new name once its files are written.
func retireRenamedProxy(proxyDir string) (wasRunning bool) {
	doc, err := core.ReadYamlNode(filepath.Join(proxyDir, core.ComposeFilename))
	if err != nil || len(doc.Content) == 0 {
		return false
	}
	name := core.FindMapValue(doc.Content[0], "name")
	if name == nil || name.Value == "" || name.Value == ProxyProjectName() {
		return false
	}
	status, _ := ProxyStatus()
	core.LogInfo("The reverse proxy is now named %s, after this installation's id (it was %s); stopping it under its old name.", ProxyProjectName(), name.Value)
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "down"}); err != nil {
		core.LogWarn(err, "Could not stop the reverse proxy %s; stop its containers by hand", name.Value)
	}
	return status == "Running"
}

// httpsPortSuffix is ":<port>" for an HTTPS port other than 443, for the
// HTTP→HTTPS redirects: without it they sent visitors to port 443.
func httpsPortSuffix(httpsPort int) string {
	if httpsPort <= 0 || httpsPort == 443 {
		return ""
	}
	return fmt.Sprintf(":%d", httpsPort)
}

// letsEncryptEmail: the email the certificates are registered to; none
// without Let's Encrypt.
func letsEncryptEmail(sslType, email string) string {
	if sslType != core.SSLLetsEncrypt {
		return ""
	}
	return strings.TrimSpace(email)
}

// writeProxyCompose writes the proxy's compose file: content, then the
// settings it was made with (see proxySettingsKey).
func writeProxyCompose(proxyDir, content string, settings ProxySettings) error {
	record, err := yaml.Marshal(map[string]ProxySettings{proxySettingsKey: settings})
	if err != nil {
		return err
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return os.WriteFile(filepath.Join(proxyDir, core.ComposeFilename), []byte(content+"\n"+string(record)), 0644)
}

// ProxySettings are what `system plugins proxy configure` was given; they are
// stored in the proxy's compose file (see proxySettingsKey), so the proxy's
// files can be made again for a changed set of instances (RefreshProxy).
type ProxySettings struct {
	Type              string `yaml:"type"`
	HTTPPort          int    `yaml:"http_port"`
	HTTPSPort         int    `yaml:"https_port"`
	SSL               string `yaml:"ssl"`
	SSLEmail          string `yaml:"ssl_email,omitempty"`
	Shibboleth        bool   `yaml:"shibboleth"`
	IdpMetadata       string `yaml:"idp_metadata,omitempty"`
	IdpEntityID       string `yaml:"idp_entity_id,omitempty"`       // the default IdP (shibbolethIdpEntityID)
	ShibbolethKeyBits int    `yaml:"shibboleth_key_bits,omitempty"` // RSA size of the SP key (sign-in shibboleth idp --key-bits)
	ShibbolethContact string `yaml:"shibboleth_contact,omitempty"`  // the address the SP's error pages name (sign-in shibboleth idp --contact)
	DashboardPort     int    `yaml:"dashboard_port,omitempty"`      // Traefik's dashboard, on this machine's loopback address (--dashboard-port); only with Traefik
}

// ShibbolethContactHelp says what the contact of the IdP step is for; the CLI shows
// it with its question, the dashboard in its form.
const ShibbolethContactHelp = "When a Shibboleth sign-in fails, the error page names this address. Use one that is read at your institution."

// ValidateShibbolethContact checks the address the Shibboleth error pages
// name; an empty one is allowed and names nobody.
func ValidateShibbolethContact(email string) error {
	email = strings.TrimSpace(email)
	if email != "" && !emailFormat.MatchString(email) {
		return core.ToError("%q is not an email address. %s", email, ShibbolethContactHelp)
	}
	return nil
}

// shibbolethMetadataSource checks the IdP metadata given to configure: a
// URL is kept, a file must exist and becomes an absolute path (compose
// resolves a relative mount against proxy/, not where chemOrc was run).
func shibbolethMetadataSource(source string) (string, error) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", errors.New("the IdP's metadata (an https address or a file) is required when Shibboleth is on")
	}
	if strings.HasPrefix(source, "https://") {
		return source, nil
	}
	if strings.HasPrefix(source, "http://") {
		// The metadata holds the key that signs logins, and the service
		// provider fetches it again every two hours: over plain http anyone
		// on the way could swap it. Only this machine's own addresses are
		// safe to name.
		if u, err := url.Parse(source); err == nil && isLoopbackName(u.Hostname()) {
			return source, nil
		}
		return "", fmt.Errorf("the IdP metadata can't be fetched over plain http: anyone on the network could replace it and sign in as any user. Use an https address, or download the file and give its path")
	}
	abs, err := filepath.Abs(source)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("the IdP metadata file can't be read: %w", err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("the IdP metadata %s is a folder, not a file", abs)
	}
	return abs, nil
}

// isLoopbackName: a host name or address that is this machine itself.
func isLoopbackName(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// openIdpMetadata opens IdP metadata, a URL or a file (a seam for tests).
var openIdpMetadata = func(source string) (io.ReadCloser, error) {
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		client := core.NetClient()
		client.Timeout = core.IdpMetadataFetchTimeout
		client.CheckRedirect = idpRedirectPolicy
		resp, err := client.Get(source)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("%s answered %s", source, resp.Status)
		}
		return limitedIdp(dated(resp)), nil
	}
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	return limitedIdp(f), nil
}

// idpRedirectPolicy limits where an IdP metadata address may lead: not from
// https to plain http, and not to an address of this machine or its local
// network, which a public address could use to make chemOrc fetch what only
// it can reach. A source on this machine itself (the one plain http allows)
// may lead anywhere on it.
func idpRedirectPolicy(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return errors.New("the metadata address redirects from https to plain http")
	}
	if !isLoopbackName(via[0].URL.Hostname()) && isLocalNetworkHost(req.URL.Hostname()) {
		return fmt.Errorf("the metadata address redirects to %s, an address on this machine or its local network", req.URL.Hostname())
	}
	return nil
}

// isLocalNetworkHost: a host name or address that is this machine or on a
// private or link-local network.
func isLocalNetworkHost(host string) bool {
	if isLoopbackName(host) || strings.HasSuffix(strings.ToLower(host), ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified())
}

// limitedIdp reads r up to core.IdpMetadataMaxBytes: more is ErrIdpTooLarge,
// never read further. Whatever else r offers (a clock difference) stays.
func limitedIdp(r io.ReadCloser) io.ReadCloser {
	return &idpLimit{ReadCloser: r, left: core.IdpMetadataMaxBytes}
}

type idpLimit struct {
	io.ReadCloser
	left int64
}

func (l *idpLimit) Read(p []byte) (int, error) {
	if l.left <= 0 {
		// one byte more than allowed: the metadata is too large
		var one [1]byte
		if n, _ := l.ReadCloser.Read(one[:]); n > 0 {
			return 0, ErrIdpTooLarge
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.ReadCloser.Read(p)
	l.left -= int64(n)
	return n, err
}

// clockDifference passes on the answer's clock difference (see dated).
func (l *idpLimit) clockDifference() time.Duration {
	if d, ok := l.ReadCloser.(interface{ clockDifference() time.Duration }); ok {
		return d.clockDifference()
	}
	return 0
}

// shibbolethIdpEntityID returns the entity ID of the one IdP the metadata
// describes, which /Shibboleth.sso/Login then sends users to; "" (with a
// warning) when it can't be read or describes several IdPs, as a
// federation's metadata does: then a login needs ?entityID= or a discovery
// service, which chemOrc doesn't set up.
func shibbolethIdpEntityID(source string) string {
	r, err := openIdpMetadata(source)
	if err != nil {
		core.LogWarn(err, "Could not read the IdP metadata to find the default IdP; logins must name their IdP (/Shibboleth.sso/Login?entityID=...)")
		return ""
	}
	defer r.Close()
	first, idps, _, err := readIdpEntities(r)
	if err != nil {
		core.LogWarn(err, "Could not parse the IdP metadata %s to find the default IdP; logins must name their IdP (/Shibboleth.sso/Login?entityID=...)", source)
		return ""
	}
	if idps != 1 {
		core.LogWarn(nil, "The IdP metadata %s describes %d identity providers, so there is no default one; logins must name their IdP (/Shibboleth.sso/Login?entityID=...)", source, idps)
		return ""
	}
	core.LogInfo("Logins go to the identity provider %s.", first.id)
	return first.id
}

// proxySettingsKey is the top-level compose extension (Docker ignores x-*
// keys) holding the proxy's ProxySettings.
const proxySettingsKey = "x-chemorc-settings"

// ReadProxySettings returns the configured proxy's settings; false when no
// proxy is configured.
func ReadProxySettings() (ProxySettings, bool) {
	var settings ProxySettings
	doc, err := core.ReadYamlNode(core.ProxyCompanion.ComposePath())
	if err != nil || len(doc.Content) == 0 {
		return settings, false
	}
	node := core.FindMapValue(doc.Content[0], proxySettingsKey)
	if node == nil || node.Decode(&settings) != nil || settings.Type == "" {
		return settings, false
	}
	return settings, true
}

// OwnPorts are the ports the running proxy itself holds, none while it isn't
// running: configuring it again for them is no collision.
func OwnPorts() []int {
	settings, ok := ReadProxySettings()
	if !ok {
		return nil
	}
	if status, err := ProxyStatus(); err != nil || status != "Running" {
		return nil
	}
	return settings.ports()
}

// RefreshProxy makes the configured proxy's files again for the instances
// there are now, so instances added, removed or given another address are
// routed without configuring the proxy again. The CLI and the dashboard
// call it after every action that may change chem_orc.yml. When something
// changed and the proxy is running, it applies the change: `compose up -d`
// (certbot's host list is in the compose file), then restarts the web
// server if its configuration changed (nginx and Apache read it at start).
// Failures are logged, not returned: the action itself has succeeded.
func RefreshProxy() {
	if core.DryRun() {
		return
	}
	if err := WriteOwnApacheFiles(); err != nil {
		core.LogWarn(err, "Could not update the Shibboleth files for your Apache")
	}
	settings, ok := ReadProxySettings()
	if !ok {
		return
	}
	// last, after the proxy's `up` has left the networks it no longer names
	defer pruneProxyNetworks()
	before := proxyFilesSnapshot()
	if err := writeProxyFiles(settings); err != nil {
		core.LogWarn(err, "Could not update the reverse proxy's configuration for the current instances")
		return
	}
	after := proxyFilesSnapshot()
	changed := false
	webChanged := false
	for path, content := range after {
		if before[path] != content {
			changed = true
			webChanged = webChanged || proxyWebServerFiles[filepath.Base(path)]
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changed = true
		}
	}
	if !changed {
		return
	}
	core.LogInfo("Updated the reverse proxy's configuration for the current instances.")
	warnProxyHostConflicts()
	warnProxySettings(settings)
	warnEnvPublicURLConflicts()
	connectRunningInstances()
	if status, _ := ProxyStatus(); status != "Running" {
		return
	}
	proxyDir := core.ProxyCompanion.Dir()
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "up", "-d", "--remove-orphans"}); err != nil {
		core.LogWarn(err, "Could not apply the reverse proxy's new configuration; run `%s system plugins proxy start`", core.NameCLI)
		return
	}
	if webChanged {
		if err := restartWebServer(proxyDir, settings); err != nil {
			core.LogWarn(err, "Could not restart the reverse proxy to apply its new configuration; run `%s system plugins proxy stop` and `start`", core.NameCLI)
			return
		}
		noteWebFilesLoaded()
		core.LogInfo("Restarted the reverse proxy to apply its new configuration.")
	}
}

// proxyWebServerFiles are the web server configuration files nginx and
// Apache read at start, pages.conf behind Traefik (which follows the
// instances' labels by itself).
var proxyWebServerFiles = map[string]bool{"nginx.conf": true, "httpd.conf": true, "pages.conf": true, "shibboleth2.xml": true, "cert.pem": true}

// proxyFilesSnapshot reads the files writeProxyFiles makes from the
// instances, by path.
func proxyFilesSnapshot() map[string]string {
	paths := []string{core.ProxyCompanion.ComposePath()}
	for file := range proxyWebServerFiles {
		paths = append(paths, core.JoinPath(core.ProxyCompanion.Dir(), file))
	}
	paths = append(paths, filepath.Join(core.ProxyCompanion.Dir(), "ssl", "cert.pem"))
	snapshot := map[string]string{}
	for _, path := range paths {
		if data, err := os.ReadFile(path); err == nil {
			snapshot[path] = string(data)
		}
	}
	return snapshot
}

// refreshPublicURLs rewrites every instance's compose.orc.yml so its
// PUBLIC_URL follows the proxy configuration just written (see
// ProxyPublicURL). Instance starts rewrite it too, so a running instance
// picks the new value up at its next `restart` (or `on`).
func refreshPublicURLs() error {
	instances, err := core.GetInstances()
	if err != nil {
		return nil // no instances yet
	}
	var errs []error
	for _, inst := range sortedInstances(instances) {
		if exists, _ := core.PathExists(core.WorkPath(core.InstancesWord, inst.Instance.Name, core.ComposeFilename)); !exists {
			continue
		}
		details := map[string]string{"name": inst.Instance.Name, "accessAddress": inst.AccessAddress}
		if err := compose.WriteOverrideCompose(inst.Name, details); err != nil {
			errs = append(errs, fmt.Errorf("could not update the public address (PUBLIC_URL) of %s: %w", inst.Name, err))
		}
	}
	return errors.Join(errs...)
}

// ProxiedInstances lists the instances (by name) that the configured proxy
// serves under a public address of their own, i.e. whose PUBLIC_URL differs
// from their access address.
func ProxiedInstances() []string {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	var names []string
	for _, inst := range sortedInstances(instances) {
		if inst.PublicURL() != inst.AccessAddress {
			names = append(names, inst.Name)
		}
	}
	return names
}

// RoutedInstances lists, by name, the instances the proxy has or would have
// an entry for: those with a public address of their own.
func RoutedInstances(instances map[string]core.Instance) []string {
	names := []string{}
	for _, inst := range proxiedInstances(instances) {
		names = append(names, inst.Name)
	}
	return names
}

// shibbolethAppIDFormat: it is an XML id, and shibd names files after it.
var shibbolethAppIDFormat = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*$`)

// CheckShibbolethAppID says why appID can't be givenName's applicationId:
// shibd refuses to start when two applications have the same one.
func CheckShibbolethAppID(givenName, appID string) error {
	if !shibbolethAppIDFormat.MatchString(appID) {
		return core.ToError("%q can't be an applicationId: use letters, digits, dots, hyphens and underscores", appID)
	}
	if appID == "default" {
		return core.ToError("the applicationId \"default\" belongs to the proxy itself")
	}
	instances, err := core.GetInstances()
	if err != nil {
		return err
	}
	for name, inst := range instances {
		used := inst.ShibbolethAppID
		if used == "" {
			used = name
		}
		if name != givenName && used == appID {
			return core.ToError("%s already has the applicationId %q", name, appID)
		}
	}
	return nil
}

// SetInstanceShibbolethAppID persists an instance's Shibboleth applicationId
// (used by the generated Apache vhost's ShibRequestSetting and
// shibboleth2.xml's ApplicationOverride).
func SetInstanceShibbolethAppID(name, appID string) error {
	return core.ReplaceAndWrite(core.JoinKey(core.InstancesWord, name, "shibboleth_app_id"), appID)
}

// StartProxy starts the proxy container. When the proxy does not start with
// settings other than those it last worked with, it goes back to those
// (goBack) and still returns an error. A download that was cancelled changes
// nothing: the proxy that runs goes on, and the new settings wait for the next
// start. Once the images are there, a change of settings is finished or taken
// back whatever signal comes: ending in between would leave a web server that
// fails, or the files of one proxy with the container of the other.
func StartProxy() (err error) {
	done := core.ActionStart("proxy start", "")
	defer func() { done(err, recover()) }()
	if _, err := os.Stat(core.ProxyCompanion.ComposePath()); os.IsNotExist(err) {
		return fmt.Errorf("proxy is not configured. Please run configure first")
	}
	settings, known := ReadProxySettings()
	worked, hasWayBack := workedSettings()
	hasWayBack = hasWayBack && known && worked != settings
	err = pullProxyImages()
	if err == nil {
		if hasWayBack {
			defer core.HoldInterrupt("start of the reverse proxy")(&err)
		}
		err = bringUp(settings)
	}
	if err == nil && hasWayBack {
		if err = watchStart(settings); err != nil {
			err = fmt.Errorf("failed to start proxy service: %w", err)
		}
	}
	if err != nil && hasWayBack && !errors.Is(err, core.ErrPullCancelled) {
		return goBack(settings, worked, err)
	}
	if err == nil && known {
		noteWorked(settings)
	}
	return err
}

// RestartProxy stops the proxy that runs and starts it with the files in its
// folder, after a change of its settings. The images are downloaded while
// the former proxy still serves. From its stop on, a signal is held until a
// proxy runs again: ending in between would leave none.
func RestartProxy() (err error) {
	done := core.ActionStart("proxy restart", "")
	defer func() { done(err, recover()) }()
	if err := pullProxyImages(); err != nil {
		return err
	}
	defer core.HoldInterrupt("restart of the reverse proxy")(&err)
	// a Ctrl-C of the terminal ends the stop as well; the start then puts
	// right what is left
	if err := StopProxy(); err != nil && core.Interrupted() == nil {
		return err
	}
	return StartProxy()
}

// pullProxyImages downloads the images of the proxy that are not here yet.
func pullProxyImages() error {
	if err := core.PullMissing("", core.ProxyCompanion.Dir()); err != nil {
		return fmt.Errorf("failed to download the images of the proxy: %w", err)
	}
	return nil
}

// bringUp starts the proxy with the files in its folder, which were written
// for settings (the zero value for a compose file without them). Its images
// were downloaded before (pullProxyImages).
func bringUp(settings ProxySettings) error {
	proxyDir := core.ProxyCompanion.Dir()
	// a self-signed certificate near its end is replaced before the web
	// server reads it
	if settings.SSL == core.SSLSelfSigned || settings.SSL == core.SSLCustom {
		if err := ensureProxyCertificate(proxyDir, settings.SSL, settings.Type); err != nil {
			core.LogWarn(err, "Could not renew the proxy's self-signed certificate")
		}
	}
	status, _ := ProxyStatus()
	// the external networks its compose file names (also Traefik's shared one)
	ensureProxyNetworks()
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "up", "-d", "--remove-orphans"}); err != nil {
		return fmt.Errorf("failed to start proxy service: %w", err)
	}
	// `up` leaves a running web server alone when only its files changed,
	// and it reads them at start only
	if settings.Type != "" && status == "Running" && loadedWebFiles() != webFilesDigest() {
		if err := restartWebServer(proxyDir, settings); err != nil {
			return fmt.Errorf("failed to restart the proxy with its new configuration: %w", err)
		}
		core.LogDecision("", "proxy start").Str("choice", "restart the web server").Str("reason", "its configuration changed since it started").Msg("Restarted the reverse proxy to apply its new configuration.")
	}
	noteWebFilesLoaded()
	return nil
}

// restartWebServer restarts what reads proxyWebServerFiles: behind Traefik
// that is the server of the state pages, which runs for routed instances only.
func restartWebServer(proxyDir string, settings ProxySettings) error {
	service := settings.Type
	if service == "traefik" {
		if len(ProxiedInstances()) == 0 {
			return nil
		}
		service = core.ProxyPagesComponent
	}
	return core.CallVirtualizerDir(proxyDir, []string{"compose", "restart", service})
}

// webFilesDigest is the fingerprint of the files the web server reads when
// it starts; loadedWebFiles is that of the files it last started with, as
// noteWebFilesLoaded wrote it down.
func webFilesDigest() string {
	snapshot := proxyFilesSnapshot()
	delete(snapshot, core.ProxyCompanion.ComposePath())
	sum := sha256.New()
	for _, path := range slices.Sorted(maps.Keys(snapshot)) {
		fmt.Fprintf(sum, "%s %d\n%s\n", filepath.Base(path), len(snapshot[path]), snapshot[path])
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func loadedWebFiles() string {
	data, _ := os.ReadFile(filepath.Join(core.ProxyCompanion.Dir(), core.ProxyLoadedFile))
	return strings.TrimSpace(string(data))
}

func noteWebFilesLoaded() {
	if core.DryRun() {
		return
	}
	path := filepath.Join(core.ProxyCompanion.Dir(), core.ProxyLoadedFile)
	if err := os.WriteFile(path, []byte(webFilesDigest()+"\n"), 0o644); err != nil {
		core.LogWarn(err, "Could not write down which configuration the reverse proxy runs with")
	}
}

// StopProxy stops the proxy container.
func StopProxy() (err error) {
	done := core.ActionStart("proxy stop", "")
	defer func() { done(err, recover()) }()
	proxyDir := core.ProxyCompanion.Dir()
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	if _, err := os.Stat(composeFile); os.IsNotExist(err) {
		return nil
	}
	// Orphans too: after a change of the type, the running container is the
	// old type's, which the compose file no longer names.
	if err := core.CallVirtualizerDir(proxyDir, []string{"compose", "down", "--remove-orphans"}); err != nil {
		return fmt.Errorf("failed to stop proxy service: %w", err)
	}
	return nil
}

// ProxyStatus gets the status of the proxy service.
func ProxyStatus() (string, error) {
	proxyDir := core.ProxyCompanion.Dir()
	composeFile := filepath.Join(proxyDir, core.ComposeFilename)
	if _, err := os.Stat(composeFile); os.IsNotExist(err) {
		return "Not Configured", nil
	}
	res, err := core.ExecCommand(nil, core.Virtualizer, "compose", "-f", composeFile, "ps", "--format", "{{.Status}}")
	if err != nil {
		return "Unknown", err
	}
	status := strings.TrimSpace(string(res))
	if status == "" {
		return "Stopped", nil
	}
	if strings.Contains(status, core.StatusUp) || strings.Contains(status, "Running") {
		return "Running", nil
	}
	return "Stopped", nil
}

// ProxyConfigured reports whether a reverse proxy has been set up (its
// compose file exists).
func ProxyConfigured() bool {
	_, err := os.Stat(core.ProxyCompanion.ComposePath())
	return err == nil
}

// DetectProxyType reports which proxy type is currently configured ("nginx"
// or "traefik"), read back from the compose file's own content since proxy
// type isn't separately stored anywhere. Returns an error if the proxy isn't
// configured at all, or its compose file matches neither known shape.
func DetectProxyType() (string, error) {
	composeFile := core.ProxyCompanion.ComposePath()
	data, err := os.ReadFile(composeFile)
	if err != nil {
		return "", fmt.Errorf("proxy is not configured: %w", err)
	}
	content := string(data)
	switch {
	case strings.Contains(content, "\n  nginx:\n"):
		return "nginx", nil
	case strings.Contains(content, "\n  traefik:\n"):
		return "traefik", nil
	case strings.Contains(content, "\n  apache:\n"):
		return "apache", nil
	default:
		return "", fmt.Errorf("could not determine the configured proxy type")
	}
}

// ProxyComposeContent returns the raw bytes of the proxy's compose file, or
// nil if it hasn't been configured yet. Mirrors webtool.Tool.ComposeContent's
// role: used to detect whether a `configure` run actually changed anything,
// since the compose file itself is the only record of the last settings.
func ProxyComposeContent() []byte {
	composeFile := core.ProxyCompanion.ComposePath()
	data, err := os.ReadFile(composeFile)
	if err != nil {
		return nil
	}
	return data
}

// readEmbeddedProxyFile reads a static (parameter-free) proxy scaffolding
// file from the embedded payload/proxy/ tree (see main.go's go:embed). These
// are checked-in, valid, standalone files — a Dockerfile, a supervisord.conf,
// an attribute map — not templates: nothing here varies
// per-instance or per-config, unlike generateNginxConf/generateApacheConf/
// the *Compose generators, which genuinely need Go control flow (per-instance
// loops, SSL-type branching) and so stay as string builders. Returns "" if
// the embedded FS is unavailable, which only happens inside this package's
// own tests (see DefaultConfigsFS's doc comment) — never in a real build.
func readEmbeddedProxyFile(path string) string {
	if config.DefaultConfigsFS == nil {
		return ""
	}
	b, err := fs.ReadFile(config.DefaultConfigsFS, path)
	if err != nil {
		return ""
	}
	return string(b)
}

// generateSelfSignedCert writes a fresh self-signed certificate and key,
// ECDSA on core.CertKeyCurve.
// Dry-run: only writeProxyFiles reaches it, and both of its callers
// (ConfigureProxy, RefreshProxy) return under dry-run before calling it.
func GenerateSelfSignedCert(certPath, keyPath string) error {
	curve, err := core.CertCurve()
	if err != nil {
		return err
	}
	priv, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		return err
	}
	core.LogDecision("", "certificate key").Str("choice", core.CertKeyWanted()).Str("certificate", certPath).
		Str("reason", "the key type chemOrc names for its certificates (CertKeyCurve)").Msgf("New self-signed certificate %s with an %s key.", certPath, core.CertKeyWanted())

	notBefore := time.Now()
	notAfter := notBefore.AddDate(0, 0, core.SelfSignedCertDays)

	serialNumberLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serialNumber, err := rand.Int(rand.Reader, serialNumberLimit)
	if err != nil {
		return err
	}

	template := x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			Organization: []string{core.ProxyCertOrganization},
		},
		NotBefore:             notBefore,
		NotAfter:              notAfter,
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}

	derBytes, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return err
	}

	privBytes, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return err
	}
	// Each file appears whole or not at all, the key first: a certificate
	// is never left without its key, nor a half-written one in place.
	if err := core.WriteFileAtomic(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: privBytes}), 0600); err != nil {
		return err
	}
	return core.WriteFileAtomic(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: derBytes}), 0644)
}

// generateShibbolethSPCert writes the Shibboleth SP's signing/encryption key
// pair: RSA of bits bits (default 3072, what Shibboleth's own keygen makes;
// a proxy setting), valid 10 years. Not
// ECDSA like the TLS placeholder: the SP signs requests with RSA-SHA256 by
// default, and IdPs encrypt assertions to an RSA key; an ECDSA key failed
// every login against Keycloak ("Unknown or key-incompatible URI ...
// rsa-sha256").
func GenerateShibbolethSPCert(certPath, keyPath string, bits int) error {
	priv, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		return err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return err
	}
	notBefore := time.Now()
	template := x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{Organization: []string{"Chemotion Managed Proxy"}, CommonName: "Shibboleth SP"},
		NotBefore:             notBefore,
		NotAfter:              notBefore.AddDate(core.ShibbolethSPCertYears, 0, 0),
		KeyUsage:              x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		BasicConstraintsValid: true,
	}
	der, err := x509.CreateCertificate(rand.Reader, &template, &template, &priv.PublicKey, priv)
	if err != nil {
		return err
	}
	// the key first: a certificate that is there counts as a whole pair
	if err := core.WriteFileAtomic(keyPath, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(priv)}), core.PrivateFileMode); err != nil {
		return err
	}
	return core.WriteFileAtomic(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644)
}

// rsaCertificate reports whether the PEM certificate at path has an RSA key.
func RsaCertificate(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	return err == nil && cert.PublicKeyAlgorithm == x509.RSA
}

// namedInstance pairs an instance with its name (its key in chem_orc.yml).
type namedInstance struct {
	Name string
	core.Instance
}

// sortedInstances lists instances by name, so every generated proxy file
// comes out the same for the same configuration (map order is random,
// which also made configure's "did anything change?" check flap).
func sortedInstances(instances map[string]core.Instance) []namedInstance {
	list := make([]namedInstance, 0, len(instances))
	for name, inst := range instances {
		// a retired instance is never routed: the one that replaced it has
		// its address
		if inst.Retired != nil {
			continue
		}
		list = append(list, namedInstance{Name: name, Instance: inst})
	}
	slices.SortFunc(list, func(a, b namedInstance) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// proxiedInstances lists, by name, the instances the proxy routes: those
// with a public host name, unless kept out (core.NoProxyKey). The proxy tells instances apart by host name
// only, so a localhost one (reached at its own port, see ProxyPublicURL)
// gets no entry; two of them gave nginx two `server_name localhost` blocks.
//
// A host name routes to one instance only: when several share one, the
// first by name gets it (proxyHostConflicts names the others).
func proxiedInstances(instances map[string]core.Instance) []namedInstance {
	var list []namedInstance
	taken := map[string]bool{}
	for _, inst := range sortedInstances(instances) {
		host := strings.ToLower(core.GetHost(inst.AccessAddress))
		if inst.NoProxy {
			continue // kept out on purpose: reached at its own port
		}
		if core.IsPublicHost(host) && !taken[host] {
			taken[host] = true
			list = append(list, inst)
		}
	}
	return list
}

// proxyHostConflicts describes the instances the proxy leaves out because
// another one has the same host name; nil when there are none.
func ProxyHostConflicts(instances map[string]core.Instance) []string {
	owner := map[string]string{}
	for _, inst := range proxiedInstances(instances) {
		owner[strings.ToLower(core.GetHost(inst.AccessAddress))] = inst.Name
	}
	var conflicts []string
	for _, inst := range sortedInstances(instances) {
		host := strings.ToLower(core.GetHost(inst.AccessAddress))
		if first, ok := owner[host]; ok && first != inst.Name {
			conflicts = append(conflicts, core.ToSprintf("%s has the same host name (%s) as %s, so the proxy only routes %s; give %s a host name of its own", inst.Name, host, first, first, inst.Name))
		}
	}
	return conflicts
}

// warnProxyHostConflicts logs proxyHostConflicts for the current instances.
func warnProxyHostConflicts() {
	instances, err := core.GetInstances()
	if err != nil {
		return
	}
	for _, conflict := range ProxyHostConflicts(instances) {
		core.LogWarn(nil, "%s.", conflict)
	}
}

// warnEnvPublicURLConflicts warns about every instance whose own
// shared/pullin/.env sets a PUBLIC_URL other than the one chemOrc puts into
// its compose.orc.yml (see ProxyPublicURL). The eln image copies that
// .env to /chemotion/app/.env, but the variable set for the container wins:
// Rails loads .env with Dotenv.load, which never overrides the environment,
// and nmrium.sh reads ${PUBLIC_URL} before .env (bakery
// eln/additives/embed/scripts/{pgcartridge,nmrium}.sh). Only the image's own
// command-line tasks, which source .env into their shell, see the .env value.
func warnEnvPublicURLConflicts() {
	instances, err := core.GetInstances()
	if err != nil {
		return
	}
	for _, inst := range sortedInstances(instances) {
		raw, err := os.ReadFile(core.WorkPath(core.InstancesWord, inst.Instance.Name, config.AllowedConfigs[".env"]))
		if err != nil {
			continue
		}
		userURL := envFilePublicURL(string(raw))
		ours := inst.PublicURL()
		if userURL == "" || strings.TrimRight(userURL, "/") == strings.TrimRight(ours, "/") {
			continue
		}
		core.LogWarn(nil, "The .env of %s sets PUBLIC_URL=%s, but chemOrc sets PUBLIC_URL=%s for its containers. The ELN uses %s (the container's setting wins over .env); only the image's command-line tasks read the .env value. Remove PUBLIC_URL from the .env (`%s instance settings config set .env -i %s`), or change the instance's address if %s is the one you want.",
			inst.Name, userURL, ours, ours, core.NameCLI, inst.Name, userURL)
	}
}

// envFilePublicURL returns the last PUBLIC_URL that a .env sets ("" if
// none), like nmrium.sh reads it: an `export ` prefix and quotes are
// dropped.
func envFilePublicURL(raw string) string {
	url := ""
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimPrefix(strings.TrimSpace(line), "export ")
		if value, ok := strings.CutPrefix(line, "PUBLIC_URL="); ok {
			url = strings.Trim(strings.TrimSpace(value), `'"`)
		}
	}
	return url
}

// proxyRoutes reports whether the proxy routes the instance givenName.
func proxyRoutes(givenName string) bool {
	instances, err := core.GetInstances()
	if err != nil {
		return false
	}
	for _, inst := range proxiedInstances(instances) {
		if inst.Name == givenName {
			return true
		}
	}
	return false
}

// ProxyProjectName names the proxy's compose project, its containers and
// the prefix of its instance networks (proxyNetworkName):
// ProxyProjectPrefix plus the first InstallationProxyIDChars characters of
// the installation's id. A fixed name ("proxy", "proxy-nginx") made two
// chemOrc work folders on one host share, and fight over, one proxy; the
// id keeps each installation's proxy its own, the same on every run and
// when the work folder moves. Without an installation key (which every run
// that may write chem_orc.yml makes) it is the prefix alone: such a run only
// looks, and nothing exists under that name.
func ProxyProjectName() string {
	if id := core.InstallationID(); len(id) >= core.InstallationProxyIDChars {
		return core.ProxyProjectPrefix + "-" + id[:core.InstallationProxyIDChars]
	}
	return core.ProxyProjectPrefix
}

// proxyContainerName is the fixed container name of one proxy service
// (nginx, apache, traefik, certbot); the certbot container signals the web
// server by this name.
func proxyContainerName(service string) string {
	return ProxyProjectName() + "-" + service
}

// proxyComposeHeader starts every generated proxy compose file: the
// per-work-folder project name, the public scheme and port, then the
// services key. sslType has been validated by ConfigureProxy.
func proxyComposeHeader(sslType string, httpPort, httpsPort int) string {
	scheme, port := "http", httpPort
	if core.ProxyHTTPS(sslType) {
		scheme, port = "https", httpsPort
	}
	return fmt.Sprintf("name: %s\n%s:\n  scheme: %s\n  port: %d\nservices:\n", ProxyProjectName(), core.ProxyPublicKey, scheme, port)
}

// managedLabelLines are the label lines every proxy service carries after
// its component label: chemOrc's marker (Dozzle's filter) and the
// installation's label.
func managedLabelLines() string {
	lines := "      - " + core.ManagedLabel + "\n"
	if label := core.InstallationLabelValue(); label != "" {
		lines += "      - " + label + "\n"
	}
	return lines
}

func sanitizeDomain(d string) string {
	var clean []rune
	for _, r := range d {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '-' {
			clean = append(clean, r)
		}
	}
	return string(clean)
}

func sanitizeEmail(e string) string {
	var clean []rune
	for _, r := range e {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || strings.ContainsRune("-_@+%", r) {
			clean = append(clean, r)
		}
	}
	return string(clean)
}
