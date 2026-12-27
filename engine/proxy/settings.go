package proxy

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"go.yaml.in/yaml/v3"
)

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

// letsEncryptEmail: the email the certificates are registered to; none
// without Let's Encrypt.
func letsEncryptEmail(sslType, email string) string {
	if sslType != core.SSLLetsEncrypt {
		return ""
	}
	return strings.TrimSpace(email)
}
