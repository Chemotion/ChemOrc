package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/chigopher/pathlib"
)

// writeCertEnding writes a self-signed certificate of the organization org
// that ends at notAfter, and its key: as chemOrc makes its own, no CA one.
func writeCertEnding(t *testing.T, certPath, keyPath, org string, notAfter time.Time, names ...string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(7), Subject: pkix.Name{Organization: []string{org}},
		NotBefore: notAfter.Add(-48 * time.Hour), NotAfter: notAfter,
		BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, DNSNames: names,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, _ := x509.MarshalECPrivateKey(priv)
	if err := os.WriteFile(certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0600); err != nil {
		t.Fatal(err)
	}
}

func certExpiry(t *testing.T, path string) time.Time {
	t.Helper()
	cert, err := readCertificate(path)
	if err != nil {
		t.Fatal(err)
	}
	return cert.NotAfter
}

// chemOrc's own self-signed certificate is replaced when it ends within the
// window and kept outside it; a certificate of the user's, even one about to
// end, is never touched.
func TestRenewOwnCertificate(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	now := time.Now()
	soon := now.Add(10 * 24 * time.Hour)

	writeCertEnding(t, cert, key, core.ProxyCertOrganization, soon)
	renewed, err := renewOwnCertificate(cert, key, "Nginx", now)
	if err != nil || !renewed {
		t.Fatalf("a certificate with 10 days left must be renewed: %v, %v", renewed, err)
	}
	if got := certExpiry(t, cert); got.Before(now.Add(300 * 24 * time.Hour)) {
		t.Errorf("the new certificate ends %s, want about a year on", got)
	}

	// far from its end: kept
	far := now.Add(100 * 24 * time.Hour)
	writeCertEnding(t, cert, key, core.ProxyCertOrganization, far)
	if renewed, err := renewOwnCertificate(cert, key, "Nginx", now); err != nil || renewed {
		t.Errorf("100 days left: renewed %v, %v", renewed, err)
	}
	if !certExpiry(t, cert).Equal(certExpiry(t, cert)) || certExpiry(t, cert).Sub(far) > time.Second {
		t.Error("the certificate changed")
	}

	// the user's own certificate: kept even when it has ended
	writeCertEnding(t, cert, key, "The Institute", now.Add(-time.Hour))
	if renewed, err := renewOwnCertificate(cert, key, "Nginx", now); err != nil || renewed {
		t.Errorf("a custom certificate: renewed %v, %v", renewed, err)
	}
}

// Configuring the proxy renews an own certificate that is near its end, and
// starting it does too.
func TestProxyConfigureAndStartRenewTheSelfSignedCertificate(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir := core.WorkDir
	core.WorkDir = *pathlib.NewPath(".")
	t.Cleanup(func() { core.WorkDir = origWorkDir })
	emptyProxyConf(t)

	sslDir := filepath.Join("proxy", "ssl")
	if err := os.MkdirAll(sslDir, 0755); err != nil {
		t.Fatal(err)
	}
	cert, key := filepath.Join(sslDir, "cert.pem"), filepath.Join(sslDir, "key.pem")
	writeCertEnding(t, cert, key, core.ProxyCertOrganization, time.Now().Add(5*24*time.Hour))
	if err := ConfigureProxy("nginx", 80, 443, "self-signed", "", false, "", 0); err != nil {
		t.Fatal(err)
	}
	if got := certExpiry(t, cert); got.Before(time.Now().Add(300 * 24 * time.Hour)) {
		t.Errorf("configure left the certificate ending %s", got)
	}

	writeCertEnding(t, cert, key, core.ProxyCertOrganization, time.Now().Add(5*24*time.Hour))
	origCompose := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = origCompose })
	var composed []string
	core.CallVirtualizerDir = func(dir string, args []string) error {
		composed = append(composed, strings.Join(args, " "))
		return nil
	}
	if err := StartProxy(); err != nil {
		t.Fatal(err)
	}
	if got := certExpiry(t, cert); got.Before(time.Now().Add(300 * 24 * time.Hour)) {
		t.Errorf("start left the certificate ending %s", got)
	}
	if len(composed) != 1 || composed[0] != "compose up -d --remove-orphans" {
		t.Errorf("start ran %v", composed)
	}
}

// The warnings name the self-signed, the custom and the Shibboleth SP
// certificates that end within the window, and nothing else.
func TestCertificateWarnings(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir := core.WorkDir
	core.WorkDir = *pathlib.NewPath(".")
	t.Cleanup(func() { core.WorkDir = origWorkDir })
	emptyProxyConf(t)

	if w := CertificateWarnings(time.Now()); len(w) != 0 {
		t.Fatalf("no proxy: %v", w)
	}
	if err := ConfigureProxy("nginx", 80, 443, "self-signed", "", false, "", 0); err != nil {
		t.Fatal(err)
	}
	if w := CertificateWarnings(time.Now()); len(w) != 0 {
		t.Fatalf("a fresh certificate: %v", w)
	}
	cert, key := filepath.Join("proxy", "ssl", "cert.pem"), filepath.Join("proxy", "ssl", "key.pem")

	writeCertEnding(t, cert, key, core.ProxyCertOrganization, time.Now().Add(20*24*time.Hour))
	w := CertificateWarnings(time.Now())
	if len(w) != 1 || !strings.Contains(w[0].Message, "self-signed") || !strings.Contains(w[0].Message, "19 days") && !strings.Contains(w[0].Message, "20 days") {
		t.Errorf("self-signed warning: %v", w)
	}

	writeCertEnding(t, cert, key, "The Institute", time.Now().Add(-24*time.Hour))
	w = CertificateWarnings(time.Now())
	if len(w) != 1 || !strings.Contains(w[0].Message, "custom") || !strings.Contains(w[0].Message, "expired") {
		t.Errorf("custom, expired: %v", w)
	}

	// the Shibboleth SP certificate, with Shibboleth on
	settings, _ := ReadProxySettings()
	settings.Shibboleth = true
	if err := writeProxyCompose(core.ProxyCompanion.Dir().String(), "services: {}\n", settings); err != nil {
		t.Fatal(err)
	}
	writeCertEnding(t, cert, key, "The Institute", time.Now().Add(200*24*time.Hour))
	writeCertEnding(t, filepath.Join("proxy", "sp-cert.pem"), filepath.Join("proxy", "sp-key.pem"), "SP", time.Now().Add(3*24*time.Hour))
	w = CertificateWarnings(time.Now())
	if len(w) != 1 || !strings.Contains(w[0].Message, "Shibboleth SP") {
		t.Errorf("SP warning: %v", w)
	}
}

// The certificate chemOrc makes is the one it recognises (and renews).
func TestOwnCertificateIsRecognised(t *testing.T) {
	certPath, keyPath := filepath.Join(t.TempDir(), "cert.pem"), filepath.Join(t.TempDir(), "key.pem")
	if err := GenerateSelfSignedCert(certPath, keyPath); err != nil {
		t.Fatal(err)
	}
	cert, err := readCertificate(certPath)
	if err != nil || !isOwnSelfSigned(cert) {
		t.Errorf("not recognised as chemOrc's own (%v)", err)
	}
}

// certWarningsTest is a work folder with a proxy of the SSL type and one
// instance per host name.
func certWarningsTest(t *testing.T, proxyType, sslType string, hosts ...string) {
	t.Helper()
	t.Chdir(t.TempDir())
	origWorkDir := core.WorkDir
	core.WorkDir = *pathlib.NewPath(".")
	t.Cleanup(func() { core.WorkDir = origWorkDir })
	addresses := map[string]string{}
	for _, h := range hosts {
		addresses[h[:1]] = "https://" + h
	}
	setAddresses(t, addresses)
	for _, dir := range append([]string{"ssl"}, func() (d []string) {
		for _, h := range hosts {
			d = append(d, filepath.Join("certbot", "served", h))
		}
		return
	}()...) {
		if err := os.MkdirAll(filepath.Join("proxy", dir), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeProxyCompose("proxy", "services: {}\n", ProxySettings{Type: proxyType, SSL: sslType, HTTPPort: 80, HTTPSPort: 443}); err != nil {
		t.Fatal(err)
	}
}

// The user's own certificate is announced 60 days ahead, and has to name
// every instance's host.
func TestCustomCertificateWarnings(t *testing.T) {
	certWarningsTest(t, "nginx", "custom", "a.example.org", "b.example.org")
	cert, key := filepath.Join("proxy", "ssl", "cert.pem"), filepath.Join("proxy", "ssl", "key.pem")
	day := 24 * time.Hour

	writeCertEnding(t, cert, key, "The Institute", time.Now().Add(55*day), "*.example.org")
	if w := CertificateWarnings(time.Now()); len(w) != 1 || w[0].Expired || !strings.Contains(w[0].Message, "expires on") {
		t.Errorf("55 days left: %v", w)
	}
	writeCertEnding(t, cert, key, "The Institute", time.Now().Add(65*day), "*.example.org")
	if w := CertificateWarnings(time.Now()); len(w) != 0 {
		t.Errorf("65 days left and a wildcard: %v", w)
	}
	writeCertEnding(t, cert, key, "The Institute", time.Now().Add(-2*day), "*.example.org")
	if w := CertificateWarnings(time.Now()); len(w) != 1 || !w[0].Expired {
		t.Errorf("ended: %v", w)
	}
	writeCertEnding(t, cert, key, "The Institute", time.Now().Add(200*day), "a.example.org")
	w := CertificateWarnings(time.Now())
	if len(w) != 1 || !strings.Contains(w[0].Message, "b (b.example.org)") || strings.Contains(w[0].Message, "a (a.example.org)") {
		t.Errorf("b is not covered: %v", w)
	}
	settings, _ := ReadProxySettings()
	if got := ProxyWarnings(settings); len(got) != 1 || !strings.Contains(got[0], "b.example.org") {
		t.Errorf("at configure: %v", got)
	}
}

// signedCert is a certificate for host from another key, as a certificate
// authority's is.
func signedCert(t *testing.T, host string, notAfter time.Time) []byte {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "CA"}, NotAfter: notAfter}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host}, NotAfter: notAfter}
	der, err := x509.CreateCertificate(rand.Reader, leaf, ca, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// Let's Encrypt's certificates are renewed 30 days before their end: one
// with less than 20 left isn't being renewed, and a placeholder older than a
// day means none was ever issued.
func TestLetsEncryptCertificateWarnings(t *testing.T) {
	day := 24 * time.Hour
	now := time.Now()
	certWarningsTest(t, "nginx", "letsencrypt", "a.example.org", "b.example.org")
	write := func(host string, der []byte) {
		path := filepath.Join("proxy", "certbot", "served", host, "fullchain.pem")
		if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
			t.Fatal(err)
		}
	}
	write("a.example.org", signedCert(t, "a.example.org", now.Add(25*day)))
	write("b.example.org", signedCert(t, "b.example.org", now.Add(80*day)))
	if w := CertificateWarnings(now); len(w) != 0 {
		t.Errorf("nothing wrong: %v", w)
	}
	write("a.example.org", signedCert(t, "a.example.org", now.Add(15*day)))
	if w := CertificateWarnings(now); len(w) != 1 || !strings.Contains(w[0].Message, "a.example.org expires on") || !strings.Contains(w[0].Message, "port 80") {
		t.Errorf("15 days left: %v", w)
	}

	dir := filepath.Join("proxy", "certbot", "served", "a.example.org")
	if err := GenerateSelfSignedCert(filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")); err != nil {
		t.Fatal(err)
	}
	if w := CertificateWarnings(now.Add(time.Hour)); len(w) != 0 {
		t.Errorf("a placeholder of an hour: %v", w)
	}
	if w := CertificateWarnings(now.Add(2 * day)); len(w) != 1 || !strings.Contains(w[0].Message, "a.example.org still has no certificate") || !strings.Contains(w[0].Message, "says why there is none") {
		t.Errorf("a placeholder of two days: %v", w)
	}

	// Traefik: what a connection gets
	certWarningsTest(t, "traefik", "letsencrypt", "a.example.org")
	orig := certificateServedFor
	t.Cleanup(func() { certificateServedFor = orig })
	certificateServedFor = func(host string, port int) (*x509.Certificate, error) {
		return x509.ParseCertificate(signedCert(t, host, now.Add(10*day)))
	}
	if w := CertificateWarnings(now); len(w) != 1 || !strings.Contains(w[0].Message, "port 443") {
		t.Errorf("Traefik, 10 days left: %v", w)
	}
	certificateServedFor = func(string, int) (*x509.Certificate, error) { return nil, os.ErrDeadlineExceeded }
	if w := CertificateWarnings(now); len(w) != 0 {
		t.Errorf("Traefik is off: %v", w)
	}
}
