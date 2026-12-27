package proxy

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

// readCertificate parses the first certificate of a PEM file.
func readCertificate(path string) (*x509.Certificate, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, core.ToError("%s holds no PEM certificate", path)
	}
	return x509.ParseCertificate(block.Bytes)
}

// selfSigned says whether cert is signed by its own key. (CheckSignatureFrom
// would refuse any that is not marked as a certificate authority, which
// chemOrc's own is not.)
func selfSigned(cert *x509.Certificate) bool {
	return cert.CheckSignature(cert.SignatureAlgorithm, cert.RawTBSCertificate, cert.Signature) == nil
}

// isOwnSelfSigned says whether cert is one chemOrc made itself: signed by
// its own key and issued by chemOrc's managed-proxy name. A certificate of
// the user's (custom) is never one, whatever else it is.
func isOwnSelfSigned(cert *x509.Certificate) bool {
	if !selfSigned(cert) {
		return false
	}
	return slices.Contains(cert.Issuer.Organization, core.ProxyCertOrganization)
}

// daysLeft is the whole days from now to the certificate's end (negative
// once it has expired).
func daysLeft(cert *x509.Certificate, now time.Time) int {
	return int(cert.NotAfter.Sub(now).Hours() / 24)
}

// renewOwnCertificate makes a new self-signed certificate and key in place
// of chemOrc's own at certPath when it is within core.CertExpiryWarnDays
// of its end (or past it). A certificate that isn't chemOrc's own (the
// user's, certbot's) is never touched. It reports whether it renewed; the
// web server serves the new one after a restart.
func renewOwnCertificate(certPath, keyPath, server string, now time.Time) (renewed bool, err error) {
	cert, err := readCertificate(certPath)
	if err != nil {
		core.LogDecision("", "certificate renewal").Str("certificate", certPath).Str("choice", "kept").
			Str("reason", "it can't be read as a certificate: "+err.Error()).Msg("Keeping the certificate")
		return false, nil
	}
	if !isOwnSelfSigned(cert) {
		core.LogDecision("", "certificate renewal").Str("certificate", certPath).Str("choice", "kept").
			Str("reason", "it is not chemOrc's own self-signed certificate").Msg("Keeping the certificate")
		return false, nil
	}
	left := daysLeft(cert, now)
	if left > core.CertExpiryWarnDays {
		core.LogDecision("", "certificate renewal").Str("certificate", certPath).Str("choice", "kept").Int("days_left", left).
			Str("reason", "it is valid for more than the renewal window").Msgf("Keeping the %s proxy's self-signed certificate: %d days left.", server, left)
		return false, nil
	}
	core.LogDecision("", "certificate renewal").Str("certificate", certPath).Str("choice", "renew").Int("days_left", left).
		Str("expires", cert.NotAfter.Format(time.RFC3339)).Str("reason", "it ends within the renewal window").
		Msgf("The %s proxy's self-signed certificate ends %s (%d days); making a new one.", server, cert.NotAfter.Format("2006-01-02"), left)
	if err := GenerateSelfSignedCert(certPath, keyPath); err != nil {
		return false, core.ToError("failed to renew the self-signed certificate: %w", err)
	}
	return true, nil
}

// CertificateWarning is one thing wrong with a certificate of the proxy.
// Expired: it no longer works, rather than soon.
type CertificateWarning struct {
	Message string `json:"message"`
	Expired bool   `json:"expired"`
}

// expiryWarning words the state of one certificate when it ends within
// window days; nil when it is fine.
func expiryWarning(cert *x509.Certificate, what, remedy string, window int, now time.Time) []CertificateWarning {
	left := daysLeft(cert, now)
	if left > window {
		return nil
	}
	date := cert.NotAfter.Format("2006-01-02")
	if cert.NotAfter.Before(now) {
		return []CertificateWarning{{Message: core.ToSprintf("%s expired on %s. %s", what, date, remedy), Expired: true}}
	}
	return []CertificateWarning{{Message: core.ToSprintf("%s expires on %s, in %d days. %s", what, date, left, remedy)}}
}

// uncoveredHosts are the routed instances whose host name cert is not valid
// for, as "instance (host)".
func uncoveredHosts(cert *x509.Certificate) (uncovered []string) {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	for _, inst := range proxiedInstances(instances) {
		if host := servedHost(inst.AccessAddress); cert.VerifyHostname(host) != nil {
			uncovered = append(uncovered, core.ToSprintf("%s (%s)", inst.Name, host))
		}
	}
	return uncovered
}

// uncoveredWarning says which instances the user's own certificate at
// certPath does not serve; "" when it covers all, or is chemOrc's
// self-signed one, which names no host at all.
func uncoveredWarning(certPath string) string {
	cert, err := readCertificate(certPath)
	if err != nil || isOwnSelfSigned(cert) {
		return ""
	}
	uncovered := uncoveredHosts(cert)
	if len(uncovered) == 0 {
		return ""
	}
	return core.ToSprintf("The proxy's custom certificate (%s) does not name the host of %s, so browsers refuse it there. One certificate serves all instances: get one that names every host name, or has a wildcard that covers them", certPath, strings.Join(uncovered, ", "))
}

// CertificateWarnings are the certificates of the configured proxy that need
// somebody's attention:
//
//   - the self-signed or custom one, and Shibboleth's SP certificate, from
//     core.CertExpiryWarnDays before their end;
//   - a custom one that does not name every instance's host;
//   - one of Let's Encrypt's with less than core.LetsEncryptWarnDays
//     left: these are renewed well before, so the renewal is failing;
//   - a host still waiting for its first one after a day.
func CertificateWarnings(now time.Time) (warnings []CertificateWarning) {
	settings, ok := ReadProxySettings()
	if !ok {
		return nil
	}
	dir := core.ProxyCompanion.Dir()
	switch settings.SSL {
	case core.SSLSelfSigned, core.SSLCustom:
		certPath := filepath.Join(dir, "ssl", "cert.pem")
		if cert, err := readCertificate(certPath); err == nil {
			what, remedy := "The proxy's custom certificate", core.ToSprintf("Give the proxy the new one: `%s system plugins proxy configure --ssl-cert <file> --ssl-key <file>`, or Plugins in the dashboard.", core.CommandForCLI)
			if isOwnSelfSigned(cert) {
				what, remedy = "The proxy's self-signed certificate", "Starting the proxy renews it: stop and start it."
			}
			warnings = append(warnings, expiryWarning(cert, core.ToSprintf("%s (%s)", what, certPath), remedy, core.CertExpiryWarnDays, now)...)
			if uncovered := uncoveredWarning(certPath); uncovered != "" {
				warnings = append(warnings, CertificateWarning{Message: uncovered + "."})
			}
		}
	case core.SSLLetsEncrypt:
		warnings = append(warnings, letsEncryptWarnings(settings, now)...)
	}
	if settings.Shibboleth {
		spPath := filepath.Join(dir, "sp-cert.pem")
		if cert, err := readCertificate(spPath); err == nil {
			warnings = append(warnings, expiryWarning(cert, core.ToSprintf("The Shibboleth SP certificate (%s)", spPath),
				"Replacing it means registering the new SP metadata with the IdP again.", core.CertExpiryWarnDays, now)...)
		}
	}
	return warnings
}

// letsEncryptWarnings looks at the certificate each host is served with: a
// file with nginx and Apache; Traefik keeps its own readable by root only,
// so there it is the one a connection gets.
func letsEncryptWarnings(settings ProxySettings, now time.Time) (warnings []CertificateWarning) {
	instances, err := core.GetInstances()
	if err != nil {
		return nil
	}
	remedy := "The certbot container's log says why it is not renewed; does the host name still point here, and is port 80 reachable from the internet?"
	if settings.Type == "traefik" {
		remedy = "Traefik's log says why it is not renewed; does the host name still point here, and is port 443 reachable from the internet?"
	}
	for _, host := range letsEncryptHosts(instances) {
		var cert *x509.Certificate
		if settings.Type == "traefik" {
			cert, err = certificateServedFor(host, settings.HTTPSPort)
		} else {
			cert, err = readCertificate(core.JoinPath(core.ProxyCompanion.Dir(), "certbot", "served", host, "fullchain.pem"))
		}
		if err != nil {
			continue // the proxy is off, or has just been configured
		}
		if selfSigned(cert) {
			// The placeholder. Traefik makes a new one at every start, with
			// a start date in the past, so only chemOrc's tells its age.
			if isOwnSelfSigned(cert) && now.Sub(cert.NotBefore) > 24*time.Hour {
				warnings = append(warnings, CertificateWarning{Message: core.ToSprintf("%s still has no certificate from Let's Encrypt, so browsers warn about it. %s", host, strings.Replace(remedy, "it is not renewed", "there is none", 1))})
			}
			continue
		}
		warnings = append(warnings, expiryWarning(cert, core.ToSprintf("The Let's Encrypt certificate of %s", host), remedy, core.LetsEncryptWarnDays, now)...)
	}
	return warnings
}

// certificateServedFor is the certificate the proxy on this machine answers
// with for host (replaced in tests). The connection only reads it, so
// nothing is verified.
var certificateServedFor = func(host string, port int) (*x509.Certificate, error) {
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(core.LoopbackAddress, strconv.Itoa(port)),
		&tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS12}) // #nosec G402 -- read, not trusted
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil, core.ToError("%s:%d sent no certificate", host, port)
	}
	return certs[0], nil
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

// GenerateSelfSignedCert writes a fresh self-signed certificate and key,
// ECDSA on core.CertKeyCurve. It has no dry run of its own: its callers don't
// get here in one.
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

// GenerateShibbolethSPCert writes the Shibboleth SP's signing/encryption key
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

// RsaCertificate reports whether the PEM certificate at path has an RSA key.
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
