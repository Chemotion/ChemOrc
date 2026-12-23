package proxy

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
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
