package core

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"slices"
	"strings"
)

// The TLS policy of chemOrc's reverse proxy (TLSVersions, TLSGroups in
// constants.go) in each server's own spelling. Switching an algorithm is a change
// of those two lists; these only translate.

// TLSGroupList is TLSGroups as OpenSSL reads a group list (nginx
// ssl_ecdh_curve, Apache SSLOpenSSLConfCmd Groups): colon-separated.
func TLSGroupList() string {
	return strings.Join(TLSGroups, ":")
}

// NginxTLSProtocols is TLSVersions for nginx's ssl_protocols.
func NginxTLSProtocols() string {
	words := make([]string, 0, len(TLSVersions))
	for _, v := range TLSVersions {
		words = append(words, "TLSv"+v)
	}
	return strings.Join(words, " ")
}

// ApacheTLSProtocols is TLSVersions for Apache's SSLProtocol: everything
// off, then each version on.
func ApacheTLSProtocols() string {
	words := []string{"-all"}
	for _, v := range TLSVersions {
		words = append(words, "+TLSv"+v)
	}
	return strings.Join(words, " ")
}

// TraefikTLSMinVersion is the oldest of TLSVersions for Traefik's
// tls.options minVersion ("VersionTLS12"). Traefik has no list: it accepts
// every version from there up, which TLSVersions must therefore be.
func TraefikTLSMinVersion() string {
	return "VersionTLS" + strings.ReplaceAll(TLSVersions[0], ".", "")
}

// TLSPolicySummary describes the TLS policy for log lines and messages.
func TLSPolicySummary() string {
	return ToSprintf("TLS %s, key exchange %s", strings.Join(TLSVersions, "/"), strings.Join(TLSGroups, ", "))
}

// certCurves are the curves CertKeyCurve may name, by their OpenSSL names
// (which certbot's --elliptic-curve takes too).
var certCurves = map[string]elliptic.Curve{
	"secp256r1": elliptic.P256(),
	"secp384r1": elliptic.P384(),
	"secp521r1": elliptic.P521(),
}

// CertCurve is the curve CertKeyCurve names, for the certificates chemOrc
// makes itself.
func CertCurve() (elliptic.Curve, error) {
	curve, ok := certCurves[CertKeyCurve]
	if !ok {
		return nil, fmt.Errorf("unknown certificate curve %q", CertKeyCurve)
	}
	return curve, nil
}

// CertKeyDescription describes the public key of the PEM certificate at
// path, e.g. "ECDSA P-384" or "RSA 3072", for log lines (never the key
// itself); "" when the file can't be read as a certificate.
func CertKeyDescription(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return ""
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return ""
	}
	switch key := cert.PublicKey.(type) {
	case *ecdsa.PublicKey:
		return "ECDSA " + key.Curve.Params().Name
	case *rsa.PublicKey:
		return ToSprintf("RSA %d", key.N.BitLen())
	default:
		return cert.PublicKeyAlgorithm.String()
	}
}

// CertKeyWanted describes the key chemOrc makes for its own TLS
// certificates now, in CertKeyDescription's words.
func CertKeyWanted() string {
	curve, err := CertCurve()
	if err != nil {
		return CertKeyCurve
	}
	return "ECDSA " + curve.Params().Name
}

// ShibbolethSPKeyBitsList lists ShibbolethSPKeyBitsAllowed for messages:
// "3072 or 4096".
func ShibbolethSPKeyBitsList() string {
	words := make([]string, 0, len(ShibbolethSPKeyBitsAllowed))
	for _, bits := range ShibbolethSPKeyBitsAllowed {
		words = append(words, ToSprintf("%d", bits))
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
}

// ValidShibbolethSPKeyBits reports whether bits is one of
// ShibbolethSPKeyBitsAllowed.
func ValidShibbolethSPKeyBits(bits int) bool {
	return slices.Contains(ShibbolethSPKeyBitsAllowed, bits)
}
