package proxy

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// chemOrc's own certificates have ECDSA P-256 keys (CertKeyCurve): the
// self-signed one and the ones certbot requests; Traefik's ACME client keeps
// its default.

func TestSelfSignedCertIsP256(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	if err := GenerateSelfSignedCert(cert, key); err != nil {
		t.Fatal(err)
	}
	if got := core.CertKeyDescription(cert); got != "ECDSA P-256" {
		t.Errorf("self-signed certificate key %q, want ECDSA P-256", got)
	}
	if fi, err := os.Stat(key); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v, want mode 600", fi, err)
	}
}

func TestCertbotAndACMEKeys(t *testing.T) {
	withOneProxiedInstance(t)
	const certbotFlags = " --key-type ecdsa --elliptic-curve secp256r1 "
	for name, compose := range map[string]string{
		"nginx":  generateNginxCompose(80, 443, "letsencrypt", ""),
		"apache": GenerateApacheCompose(80, 443, "letsencrypt", "", false, ""),
	} {
		if !strings.Contains(compose, "certbot certonly") || !strings.Contains(compose, certbotFlags) {
			t.Errorf("%s: certbot should request%s, got:\n%s", name, certbotFlags, compose)
		}
	}
	if compose := GenerateTraefikCompose(core.TraefikDashboardDefaultPort, 80, 443, "letsencrypt", ""); strings.Contains(compose, "acme.keytype") {
		t.Errorf("traefik: ACME should keep Traefik's default key type, got:\n%s", compose)
	}
}

// TestTraefikSelfSignedUsesChemOrcCert: with "self-signed" Traefik serves
// chemOrc's certificate as its default certificate (not its own generated
// RSA 2048 one), as nginx and Apache serve it.
func TestTraefikSelfSignedUsesChemOrcCert(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir := core.WorkDir
	core.WorkDir = "."
	t.Cleanup(func() { core.WorkDir = origWorkDir })
	emptyProxyConf(t)

	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := core.CertKeyDescription(filepath.Join("proxy", "ssl", "cert.pem")); got != "ECDSA P-256" {
		t.Errorf("Traefik's self-signed certificate key %q, want ECDSA P-256", got)
	}
	dynamic, err := os.ReadFile(filepath.Join("proxy", "traefik_dynamic", "dynamic.yml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(dynamic), "  stores:\n    default:\n      defaultCertificate:\n        certFile: /ssl/cert.pem\n        keyFile: /ssl/key.pem\n") {
		t.Errorf("dynamic.yml should make chemOrc's certificate the default, got:\n%s", dynamic)
	}
	compose, _ := os.ReadFile(filepath.Join("proxy", core.ComposeFilename))
	if !strings.Contains(string(compose), "./ssl:/ssl:ro") {
		t.Errorf("the certificate folder should be mounted, got:\n%s", compose)
	}
}

// TestExistingCertificatesAreKept: a certificate that exists is not
// replaced by a new one (no forced reissue); it is replaced when renewed
// or regenerated.
func TestExistingCertificatesAreKept(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir := core.WorkDir
	core.WorkDir = "."
	t.Cleanup(func() { core.WorkDir = origWorkDir })
	emptyProxyConf(t)

	sslDir := filepath.Join("proxy", "ssl")
	if err := os.MkdirAll(sslDir, 0755); err != nil {
		t.Fatal(err)
	}
	existing := []byte("-----BEGIN CERTIFICATE-----\nnot really\n-----END CERTIFICATE-----\n")
	if err := os.WriteFile(filepath.Join(sslDir, "cert.pem"), existing, 0644); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(sslDir, "cert.pem")); string(got) != string(existing) {
		t.Errorf("the existing certificate was replaced")
	}
}

// TestProxyCryptoDecisionLines: configure logs the TLS policy and the
// certificate's key (an older one kept, with the reason), never key material.
func TestProxyCryptoDecisionLines(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir := core.WorkDir
	core.WorkDir = "."
	t.Cleanup(func() { core.WorkDir = origWorkDir })
	emptyProxyConf(t)

	// an older P-256 certificate, as chemOrc made them before
	sslDir := filepath.Join("proxy", "ssl")
	if err := os.MkdirAll(sslDir, 0755); err != nil {
		t.Fatal(err)
	}
	writeP256Cert(t, filepath.Join(sslDir, "cert.pem"), filepath.Join(sslDir, "key.pem"))

	buf, _ := coretest.CaptureLog(t)
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "self-signed"}, nil); err != nil {
		t.Fatal(err)
	}
	var policy, cert map[string]any
	for _, line := range coretest.LogLines(t, buf) {
		switch line["decision"] {
		case "proxy tls policy":
			policy = line
		case "certificate key":
			cert = line
		}
	}
	if policy == nil || fmt.Sprint(policy["groups"]) != "[X25519MLKEM768 X25519 secp256r1 secp384r1]" || fmt.Sprint(policy["versions"]) != "[1.2 1.3]" {
		t.Errorf("TLS policy decision: %v", policy)
	}
	if cert == nil || cert["choice"] != "ECDSA P-256" || cert["key"] != "ECDSA P-256" || cert["reason"] == nil {
		t.Errorf("certificate decision: %v", cert)
	}
	if strings.Contains(buf.String(), "PRIVATE KEY") {
		t.Errorf("key material in the log:\n%s", buf.String())
	}
}

// writeP256Cert writes a self-signed certificate with a P-256 key.
func writeP256Cert(t *testing.T, certPath, keyPath string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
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

// TestShibbolethKeyBitsSetting: the SP key size is a proxy setting, stored
// with the others; configure without it keeps the stored size; a size not
// allowed is refused; an existing key is kept when the setting changes.
func TestShibbolethKeyBitsSetting(t *testing.T) {
	stubNetworkDocker(t, nil)
	t.Chdir(t.TempDir())
	origWorkDir := core.WorkDir
	core.WorkDir = "."
	t.Cleanup(func() { core.WorkDir = origWorkDir })
	emptyProxyConf(t)
	stubIdpMetadata(t, testIdpMetadata("https://idp.example.org/idp/shibboleth"))
	origCall := core.CallVirtualizerDir
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	t.Cleanup(func() { core.CallVirtualizerDir = origCall })
	const metadata = "https://idp.example.org/metadata"
	spCert := filepath.Join("proxy", "sp-cert.pem")

	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: metadata, ShibbolethKeyBits: 2048}, nil); err == nil {
		t.Error("a 2048-bit SP key was accepted")
	}
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: metadata, ShibbolethKeyBits: 4096}, nil); err != nil {
		t.Fatal(err)
	}
	if got := core.CertKeyDescription(spCert); got != "RSA 4096" {
		t.Errorf("SP key %q, want RSA 4096", got)
	}
	if settings, _ := ReadProxySettings(); settings.ShibbolethKeyBits != 4096 {
		t.Errorf("stored SP key size %d, want 4096", settings.ShibbolethKeyBits)
	}
	// not given: the stored size stays
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: metadata}, nil); err != nil {
		t.Fatal(err)
	}
	if settings, _ := ReadProxySettings(); settings.ShibbolethKeyBits != 4096 {
		t.Errorf("configure without a size changed the stored one to %d", settings.ShibbolethKeyBits)
	}
	// another size: stored, the existing key is kept (and the admin told)
	buf, notified := coretest.CaptureLog(t)
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", Shibboleth: true, IdpMetadata: metadata, ShibbolethKeyBits: 3072}, nil); err != nil {
		t.Fatal(err)
	}
	if settings, _ := ReadProxySettings(); settings.ShibbolethKeyBits != 3072 {
		t.Errorf("stored SP key size %d, want 3072", settings.ShibbolethKeyBits)
	}
	if got := core.CertKeyDescription(spCert); got != "RSA 4096" {
		t.Errorf("the existing SP key was replaced: %q", got)
	}
	found := false
	for _, line := range coretest.LogLines(t, buf) {
		if line["decision"] == "shibboleth sp key" && line["choice"] == "kept" && line["wanted"] == "RSA 3072" && line["key"] == "RSA 4096" {
			found = true
		}
	}
	if !found || !strings.Contains(strings.Join(*notified, "\n"), "Keeping the Shibboleth SP key") {
		t.Errorf("no visible decision line for the kept SP key:\n%s\n%v", buf.String(), *notified)
	}
	// Shibboleth off: nothing stored
	if err := ConfigureProxy(ProxySettings{Type: "apache", HTTPPort: 80, HTTPSPort: 443, SSL: "none", ShibbolethKeyBits: 4096}, nil); err != nil {
		t.Fatal(err)
	}
	if settings, _ := ReadProxySettings(); settings.ShibbolethKeyBits != 0 {
		t.Errorf("SP key size stored without Shibboleth: %d", settings.ShibbolethKeyBits)
	}
}
