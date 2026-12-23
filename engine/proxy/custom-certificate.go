package proxy

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// CustomCertificate is the user's own certificate as it arrives: the content
// of PEM files. Chain (the intermediate certificates) may be empty when
// Certificate holds them too, and Key when Certificate holds the key.
type CustomCertificate struct {
	Certificate, Key, Chain []byte
}

// CertificateReport describes a certificate, for people. Never the key.
type CertificateReport struct {
	Name     string    `json:"name"`
	Hosts    []string  `json:"hosts"`
	Issuer   string    `json:"issuer"`
	From     time.Time `json:"from"`
	Until    time.Time `json:"until"`
	DaysLeft int       `json:"daysLeft"`
	// Chain: the names of the certificates sent along with it.
	Chain []string `json:"chain"`
	// Warnings: what browsers will complain about; none keeps it from
	// being used.
	Warnings []string `json:"warnings"`
}

// certificateRoots are the certificate authorities this computer trusts
// (replaced in tests).
var certificateRoots = x509.SystemCertPool

// splitPEM sorts the blocks of PEM files into certificates and private keys.
func splitPEM(files ...[]byte) (certs []*x509.Certificate, keys []*pem.Block, err error) {
	for _, rest := range files {
		for {
			var block *pem.Block
			if block, rest = pem.Decode(rest); block == nil {
				break
			}
			switch {
			case strings.HasSuffix(block.Type, "PRIVATE KEY"):
				keys = append(keys, block)
			case block.Type == "CERTIFICATE" || block.Type == "X509 CERTIFICATE" || block.Type == "TRUSTED CERTIFICATE":
				cert, errParse := x509.ParseCertificate(block.Bytes)
				if errParse != nil {
					return nil, nil, core.ToError("a certificate in the file can't be read: %w", errParse)
				}
				certs = append(certs, cert)
			case strings.Contains(block.Type, "CERTIFICATE REQUEST"):
				return nil, nil, errors.New("this is a certificate request (CSR), not a certificate: use the file the certificate authority sent back for it")
			}
		}
	}
	return certs, keys, nil
}

// parsePrivateKey reads one PEM private key. Its errors never hold any of
// the key.
func parsePrivateKey(block *pem.Block) (crypto.Signer, error) {
	if block.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(block.Headers["Proc-Type"], "ENCRYPTED") {
		return nil, errors.New("the key is protected with a password, which the proxy can't enter. Make a copy without it: openssl pkey -in key.pem -out key-plain.pem")
	}
	var key any
	var err error
	if key, err = x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
		if key, err = x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
			key, err = x509.ParseECPrivateKey(block.Bytes)
		}
	}
	signer, ok := key.(crypto.Signer)
	if err != nil || !ok {
		return nil, errors.New("the private key can't be read, or is of a kind web servers don't use")
	}
	return signer, nil
}

// fitsKey says whether cert was issued for the public half pub.
func fitsKey(cert *x509.Certificate, pub crypto.PublicKey) bool {
	comparable, ok := cert.PublicKey.(interface{ Equal(crypto.PublicKey) bool })
	return ok && comparable.Equal(pub)
}

// chainFrom orders certs behind leaf: each one is the issuer of the one
// before. Others are left out, and so is the root, which browsers have
// themselves or don't trust.
func chainFrom(leaf *x509.Certificate, certs []*x509.Certificate) (chain []*x509.Certificate) {
	current := leaf
	for range certs {
		var issuer *x509.Certificate
		for _, c := range certs {
			if !c.Equal(current) && bytes.Equal(c.RawSubject, current.RawIssuer) && current.CheckSignatureFrom(c) == nil {
				issuer = c
				break
			}
		}
		if issuer == nil || selfSigned(issuer) {
			break
		}
		chain = append(chain, issuer)
		current = issuer
	}
	return chain
}

// nameOf is what people call a certificate's owner or issuer.
func nameOf(commonName string, organization []string, rest string) string {
	if commonName != "" {
		return commonName
	}
	if len(organization) > 0 {
		return organization[0]
	}
	return rest
}

func subjectName(c *x509.Certificate) string {
	return nameOf(c.Subject.CommonName, c.Subject.Organization, c.Subject.String())
}

func issuerName(c *x509.Certificate) string {
	return nameOf(c.Issuer.CommonName, c.Issuer.Organization, c.Issuer.String())
}

// describeCertificate is the report of leaf, sent with chain.
func describeCertificate(leaf *x509.Certificate, chain []*x509.Certificate, now time.Time) CertificateReport {
	report := CertificateReport{Name: subjectName(leaf), Hosts: []string{}, Issuer: issuerName(leaf), From: leaf.NotBefore, Until: leaf.NotAfter,
		DaysLeft: daysLeft(leaf, now), Chain: []string{}, Warnings: []string{}}
	report.Hosts = append(report.Hosts, leaf.DNSNames...)
	for _, ip := range leaf.IPAddresses {
		report.Hosts = append(report.Hosts, ip.String())
	}
	for _, c := range chain {
		report.Chain = append(report.Chain, subjectName(c))
	}
	warn := func(format string, args ...any) {
		report.Warnings = append(report.Warnings, core.ToSprintf(format, args...))
	}
	if now.Before(leaf.NotBefore) {
		warn("It is valid only from %s on.", leaf.NotBefore.Format("2006-01-02"))
	}
	if now.After(leaf.NotAfter) {
		warn("It expired on %s.", leaf.NotAfter.Format("2006-01-02"))
	} else if report.DaysLeft <= core.CertExpiryWarnDays {
		warn("It expires on %s, in %d days.", leaf.NotAfter.Format("2006-01-02"), report.DaysLeft)
	}
	if uncovered := uncoveredHosts(leaf); len(uncovered) > 0 {
		warn("It does not name the host of %s, so browsers refuse it there. One certificate serves all instances.", strings.Join(uncovered, ", "))
	}
	if w := trustWarning(leaf, chain, now); w != "" {
		report.Warnings = append(report.Warnings, w)
	}
	return report
}

// trustWarning says why a browser might not trust leaf; "" when it leads to
// an authority this computer trusts, or when that can't be told.
func trustWarning(leaf *x509.Certificate, chain []*x509.Certificate, now time.Time) string {
	if selfSigned(leaf) {
		return "It is signed by itself, so browsers warn about it."
	}
	roots, err := certificateRoots()
	if err != nil || roots == nil {
		return ""
	}
	at := now // dates have their own warnings
	if at.Before(leaf.NotBefore) {
		at = leaf.NotBefore
	}
	if at.After(leaf.NotAfter) {
		at = leaf.NotAfter
	}
	intermediates := x509.NewCertPool()
	for _, c := range chain {
		intermediates.AddCert(c)
	}
	_, err = leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: intermediates, CurrentTime: at})
	var unknown x509.UnknownAuthorityError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &unknown):
		top := leaf
		if len(chain) > 0 {
			top = chain[len(chain)-1]
		}
		return core.ToSprintf("The certificate of %q, which issued %q, is not included, and this computer doesn't know it. "+
			"If it is an intermediate certificate, add it, or browsers may refuse the page: the certificate authority offers it as \"chain\" or \"intermediate\". "+
			"If it is your institution's own authority, only computers that trust it accept the certificate.", issuerName(top), subjectName(top))
	default:
		return core.ToSprintf("Browsers may not accept it: %v.", err)
	}
}

// readCustomCertificate takes given apart: the certificate that fits the
// key, the intermediates behind it in their order, and the key. It refuses
// what no web server could use.
func readCustomCertificate(given CustomCertificate, now time.Time) (leaf *x509.Certificate, chain []*x509.Certificate, key *pem.Block, err error) {
	certs, keys, err := splitPEM(given.Certificate, given.Chain)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(certs) == 0 {
		return nil, nil, nil, errors.New(`there is no certificate in the file. It has to be a text file (PEM) with the line "-----BEGIN CERTIFICATE-----". ` +
			"To convert others: openssl x509 -inform der -in cert.cer -out cert.pem, or, for .p12 and .pfx files, openssl pkcs12 -in file.p12 -nodes -out all.pem, which holds the certificate and the key")
	}
	if len(bytes.TrimSpace(given.Key)) > 0 {
		if _, keys, err = splitPEM(given.Key); err != nil {
			return nil, nil, nil, err
		}
	}
	if len(keys) == 0 {
		return nil, nil, nil, errors.New(`there is no private key in the file. It has to be a text file (PEM) with a line like "-----BEGIN PRIVATE KEY-----"`)
	}
	key = keys[0]
	signer, err := parsePrivateKey(key)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, c := range certs {
		if fitsKey(c, signer.Public()) {
			leaf = c
			break
		}
	}
	if leaf == nil {
		return nil, nil, nil, core.ToError("the key does not belong to the certificate of %q: they have to come from the same certificate request", subjectName(certs[0]))
	}
	if now.After(leaf.NotAfter) {
		return nil, nil, nil, core.ToError("the certificate of %q expired on %s", subjectName(leaf), leaf.NotAfter.Format("2006-01-02"))
	}
	if pub, ok := leaf.PublicKey.(*rsa.PublicKey); ok && pub.N.BitLen() < core.MinCertRSABits {
		return nil, nil, nil, core.ToError("the certificate has an RSA key of %d bits; web servers refuse less than %d", pub.N.BitLen(), core.MinCertRSABits)
	}
	return leaf, chainFrom(leaf, certs), key, nil
}

// CheckCustomCertificate refuses a certificate the proxy can't use and
// describes one it can. Nothing is written.
func CheckCustomCertificate(given CustomCertificate) (CertificateReport, error) {
	now := time.Now()
	leaf, chain, _, err := readCustomCertificate(given, now)
	if err != nil {
		return CertificateReport{}, err
	}
	return describeCertificate(leaf, chain, now), nil
}

// CurrentCustomCertificate describes the user's certificate the proxy has in
// proxy/ssl; ok is false when there is none (or chemOrc's own).
func CurrentCustomCertificate() (report CertificateReport, ok bool) {
	content, err := os.ReadFile(core.JoinPath(core.ProxyCompanion.Dir(), "ssl", "cert.pem"))
	if err != nil {
		return CertificateReport{}, false
	}
	certs, _, err := splitPEM(content)
	if err != nil || len(certs) == 0 || isOwnSelfSigned(certs[0]) {
		return CertificateReport{}, false
	}
	return describeCertificate(certs[0], chainFrom(certs[0], certs), time.Now()), true
}

// installCustomCertificate writes given to proxy/ssl, as cert.pem (the
// certificate, then its chain) and key.pem. Either both are replaced or
// none.
func installCustomCertificate(proxyDir string, given CustomCertificate) error {
	leaf, chain, key, err := readCustomCertificate(given, time.Now())
	if err != nil {
		return err
	}
	var certPEM bytes.Buffer
	for _, c := range append([]*x509.Certificate{leaf}, chain...) {
		if err := pem.Encode(&certPEM, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}); err != nil {
			return err
		}
	}
	dir := filepath.Join(proxyDir, "ssl")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	oldKey, errOld := os.ReadFile(keyPath)
	if err := core.WriteFileAtomic(keyPath, pem.EncodeToMemory(key), 0o600); err != nil {
		return core.ToError("could not write %s: %w", keyPath, err)
	}
	if err := core.WriteFileAtomic(certPath, certPEM.Bytes(), 0o644); err != nil {
		if errOld == nil {
			_ = core.WriteFileAtomic(keyPath, oldKey, 0o600)
		} else {
			_ = os.Remove(keyPath)
		}
		return core.ToError("could not write %s: %w", certPath, err)
	}
	core.LogDecision("", "custom certificate").Str("certificate", certPath).Str("name", subjectName(leaf)).Str("issuer", issuerName(leaf)).
		Time("expires", leaf.NotAfter).Int("intermediates", len(chain)).Str("choice", "installed").Str("reason", "given with the configuration").
		Msgf("The proxy has the certificate of %s now, valid until %s.", subjectName(leaf), leaf.NotAfter.Format("2006-01-02"))
	return nil
}

// SaveCustomCertificate copies the user's own certificate and key of the
// proxy (proxy/ssl/cert.pem and key.pem) into destDir, which it creates for
// the current user only, and returns the files' names. Nothing is copied,
// and no folder made, unless the proxy is set to core.SSLCustom: chemOrc's
// self-signed and Let's Encrypt certificates are made again when needed.
func SaveCustomCertificate(destDir string) (saved []string, err error) {
	if settings, ok := ReadProxySettings(); !ok || settings.SSL != core.SSLCustom {
		return nil, nil
	}
	sslDir := core.JoinPath(core.ProxyCompanion.Dir(), "ssl")
	contents := map[string][]byte{}
	for _, name := range []string{"cert.pem", "key.pem"} {
		content, err := os.ReadFile(filepath.Join(sslDir, name))
		if errors.Is(err, fs.ErrPermission) {
			// a container made the folder; its files go to the current user first
			if errClaim := core.ClaimFolderTree(sslDir); errClaim == nil {
				content, err = os.ReadFile(filepath.Join(sslDir, name))
			}
		}
		if err != nil {
			return nil, core.ToError("could not read %s: %w", filepath.Join(sslDir, name), err)
		}
		contents[name] = content
	}
	if err := os.MkdirAll(destDir, core.PrivateFolderMode); err != nil {
		return nil, err
	}
	if err := os.Chmod(destDir, core.PrivateFolderMode); err != nil { // MkdirAll's mode goes through the umask
		return nil, err
	}
	for _, name := range []string{"cert.pem", "key.pem"} {
		if err := core.WriteFileAtomic(filepath.Join(destDir, name), contents[name], core.PrivateFileMode); err != nil {
			return nil, err
		}
		saved = append(saved, name)
	}
	return saved, nil
}
