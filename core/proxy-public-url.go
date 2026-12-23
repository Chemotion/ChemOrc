package core

import (
	"fmt"
	"strconv"
	"strings"
)

// ProxySSLTypes are the kinds of HTTPS the proxy offers, in the order shown.
var ProxySSLTypes = []string{SSLNone, SSLSelfSigned, SSLLetsEncrypt, SSLCustom}

// ProxyHTTPS says whether the proxy serves HTTPS with sslType.
func ProxyHTTPS(sslType string) bool {
	return sslType == SSLSelfSigned || sslType == SSLLetsEncrypt || sslType == SSLCustom
}

// IsPublicHost: a host name a certificate can be issued for (not
// localhost or the loopback address).
func IsPublicHost(host string) bool {
	return host != "" && !IsLocalHost(host)
}

// IsLocalHost reports whether host is the local machine: localhost,
// 127.0.0.1 or ::1 (bare or in brackets).
func IsLocalHost(host string) bool {
	switch strings.ToLower(strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// ProxyPublicURL is the address an instance is reached at: behind a
// configured proxy, the proxy's scheme and port on the instance's own host
// name (https://eln.example.org); otherwise, or when the host is localhost
// (which the proxy can't tell instances apart by), accessAddress itself.
// The ELN builds its links, NMRium's allowed origins and ChemDesktop's
// address from it (PUBLIC_URL).
func ProxyPublicURL(accessAddress string) string {
	host := GetHost(accessAddress)
	if !IsPublicHost(host) {
		return accessAddress
	}
	doc, err := ReadYamlNode(ProxyCompanion.ComposePath())
	if err != nil || len(doc.Content) == 0 {
		return accessAddress
	}
	public := FindMapValue(doc.Content[0], ProxyPublicKey)
	if public == nil {
		return accessAddress
	}
	scheme, portNode := FindMapValue(public, "scheme"), FindMapValue(public, "port")
	if scheme == nil || portNode == nil || (scheme.Value != "http" && scheme.Value != "https") {
		return accessAddress
	}
	port, err := strconv.Atoi(portNode.Value)
	if err != nil || port <= 0 {
		return accessAddress
	}
	if (scheme.Value == "http" && port == 80) || (scheme.Value == "https" && port == 443) {
		return scheme.Value + "://" + host
	}
	return fmt.Sprintf("%s://%s:%d", scheme.Value, host, port)
}

// PublicURL is the address the instance is reached at (its PUBLIC_URL):
// its own access address when it is kept out of the proxy (NoProxy), else
// ProxyPublicURL.
func (i Instance) PublicURL() string {
	if i.NoProxy {
		return i.AccessAddress
	}
	return ProxyPublicURL(i.AccessAddress)
}

// InstanceNoProxy says whether the instance givenName is kept out of the
// proxy (NoProxyKey).
func InstanceNoProxy(givenName string) bool {
	return Conf.GetBool(JoinKey(InstancesWord, givenName, NoProxyKey))
}

// InstancePublicURL is the PUBLIC_URL of the instance givenName reached at
// accessAddress (see Instance.PublicURL).
func InstancePublicURL(givenName, accessAddress string) string {
	if InstanceNoProxy(givenName) {
		return accessAddress
	}
	return ProxyPublicURL(accessAddress)
}

// GetHost is the host name of an access address: without scheme, port or
// path, "localhost" if nothing is left.
func GetHost(address string) string {
	host := address
	host = strings.TrimPrefix(host, "http://")
	host = strings.TrimPrefix(host, "https://")
	if strings.HasPrefix(host, "[") { // an IPv6 address: [::1]:4000
		if end := strings.Index(host, "]"); end != -1 {
			return host[:end+1]
		}
	}
	if idx := strings.Index(host, ":"); idx != -1 {
		host = host[:idx]
	}
	if idx := strings.Index(host, "/"); idx != -1 {
		host = host[:idx]
	}
	if host == "" {
		host = "localhost"
	}
	return host
}
