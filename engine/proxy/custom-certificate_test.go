package proxy

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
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
)

// testCA is a certificate with its key, to sign others with.
type testCA struct {
	cert *x509.Certificate
	key  *ecdsa.PrivateKey
}

func pemCert(c *x509.Certificate) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})
}

func pemKey(t *testing.T, key any) []byte {
	t.Helper()
	b, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: b})
}

func newTestCert(t *testing.T, name string, parent *testCA, ca bool, until time.Time, hosts ...string) testCA {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, big.NewInt(1<<62))
	template := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: name}, NotBefore: time.Now().Add(-400 * 24 * time.Hour), NotAfter: until,
		DNSNames: hosts, IsCA: ca, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature}
	if ca {
		template.KeyUsage |= x509.KeyUsageCertSign
	} else {
		template.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
	}
	signer, signerKey := template, key
	if parent != nil {
		signer, signerKey = parent.cert, parent.key
	}
	der, err := x509.CreateCertificate(rand.Reader, template, signer, &key.PublicKey, signerKey)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return testCA{cert, key}
}

// customCertTest is a proxy that serves a.example.org and b.example.org on a
// computer that trusts root; inter is signed by root, leaf (for both hosts) by inter.
func customCertTest(t *testing.T) (root, inter, leaf testCA) {
	t.Helper()
	certWarningsTest(t, "nginx", "custom", "a.example.org", "b.example.org")
	root = newTestCert(t, "Test Root", nil, true, time.Now().AddDate(5, 0, 0))
	inter = newTestCert(t, "Test Intermediate", &root, true, time.Now().AddDate(4, 0, 0))
	leaf = newTestCert(t, "a.example.org", &inter, false, time.Now().AddDate(1, 0, 0), "a.example.org", "b.example.org")
	orig := certificateRoots
	certificateRoots = func() (*x509.CertPool, error) {
		pool := x509.NewCertPool()
		pool.AddCert(root.cert)
		return pool, nil
	}
	t.Cleanup(func() { certificateRoots = orig })
	return root, inter, leaf
}

func join(parts ...[]byte) []byte { return bytes.Join(parts, nil) }

func TestCheckCustomCertificate(t *testing.T) {
	root, inter, leaf := customCertTest(t)
	key := pemKey(t, leaf.key)
	other := newTestCert(t, "other.example.org", &inter, false, time.Now().AddDate(1, 0, 0), "other.example.org")
	onlyA := newTestCert(t, "a.example.org", &inter, false, time.Now().AddDate(1, 0, 0), "a.example.org")
	soon := newTestCert(t, "soon", &inter, false, time.Now().AddDate(0, 0, 10), "a.example.org", "b.example.org")
	old := newTestCert(t, "old", &inter, false, time.Now().AddDate(0, 0, -1), "a.example.org", "b.example.org")
	self := newTestCert(t, "self", nil, false, time.Now().AddDate(1, 0, 0), "a.example.org", "b.example.org")
	weakKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	weakDER, err := x509.CreateCertificate(rand.Reader, leaf.cert, inter.cert, &weakKey.PublicKey, inter.key)
	if err != nil {
		t.Fatal(err)
	}
	weak, _ := x509.ParseCertificate(weakDER)
	encrypted := pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("x")})

	for name, c := range map[string]struct {
		given   CustomCertificate
		refused string // part of the error, "" when it is accepted
		warning string // part of the only warning, "" for none
		chain   int
	}{
		"three files":                     {CustomCertificate{pemCert(leaf.cert), key, pemCert(inter.cert)}, "", "", 1},
		"chain in the first file":         {CustomCertificate{join(pemCert(leaf.cert), pemCert(inter.cert)), key, nil}, "", "", 1},
		"all in one file, wrong order":    {CustomCertificate{join(pemCert(root.cert), pemCert(inter.cert), key, pemCert(leaf.cert)), nil, nil}, "", "", 1},
		"unrelated certificate in chain":  {CustomCertificate{pemCert(leaf.cert), key, join(pemCert(other.cert), pemCert(inter.cert))}, "", "", 1},
		"no intermediate":                 {CustomCertificate{pemCert(leaf.cert), key, nil}, "", `"Test Intermediate"`, 0},
		"a host is missing":               {CustomCertificate{pemCert(onlyA.cert), pemKey(t, onlyA.key), pemCert(inter.cert)}, "", "b.example.org", 1},
		"ends soon":                       {CustomCertificate{pemCert(soon.cert), pemKey(t, soon.key), pemCert(inter.cert)}, "", "expires on", 1},
		"self-signed":                     {CustomCertificate{pemCert(self.cert), pemKey(t, self.key), nil}, "", "signed by itself", 0},
		"expired":                         {CustomCertificate{pemCert(old.cert), pemKey(t, old.key), pemCert(inter.cert)}, "expired on", "", 0},
		"key of another certificate":      {CustomCertificate{pemCert(leaf.cert), pemKey(t, other.key), pemCert(inter.cert)}, "does not belong", "", 0},
		"key with a password":             {CustomCertificate{pemCert(leaf.cert), encrypted, nil}, "password", "", 0},
		"no key":                          {CustomCertificate{pemCert(leaf.cert), nil, nil}, "no private key", "", 0},
		"no certificate":                  {CustomCertificate{[]byte("\x30\x82binary"), key, nil}, "no certificate", "", 0},
		"a request instead of the answer": {CustomCertificate{pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: []byte("x")}), key, nil}, "CSR", "", 0},
		"weak key":                        {CustomCertificate{pemCert(weak), pemKey(t, weakKey), pemCert(inter.cert)}, "1024 bits", "", 0},
	} {
		t.Run(name, func(t *testing.T) {
			report, err := CheckCustomCertificate(c.given)
			if c.refused != "" {
				if err == nil || !strings.Contains(err.Error(), c.refused) {
					t.Fatalf("expected a refusal with %q, got %v", c.refused, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(report.Chain) != c.chain {
				t.Errorf("chain %v, want %d", report.Chain, c.chain)
			}
			if c.warning == "" && len(report.Warnings) > 0 {
				t.Errorf("unexpected warnings %v", report.Warnings)
			}
			if c.warning != "" && (len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0], c.warning)) {
				t.Errorf("warnings %v, want one with %q", report.Warnings, c.warning)
			}
		})
	}
}

// A refused certificate changes nothing; an accepted one is written with its
// chain in the order web servers need, and its key readable by its owner only.
func TestConfigureProxyInstallsTheCustomCertificate(t *testing.T) {
	_, inter, leaf := customCertTest(t)
	stubNetworkDocker(t, nil)
	other := newTestCert(t, "other", &inter, false, time.Now().AddDate(1, 0, 0), "a.example.org", "b.example.org")
	configure := func(ssl string, c *CustomCertificate) error {
		return ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: ssl}, c)
	}
	dir := core.JoinPath(core.ProxyCompanion.Dir(), "ssl")
	certPath, keyPath := filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	good := &CustomCertificate{Certificate: join(pemCert(inter.cert), pemCert(leaf.cert)), Key: pemKey(t, leaf.key)}
	if err := configure(core.SSLCustom, good); err != nil {
		t.Fatal(err)
	}
	cert, _ := os.ReadFile(certPath)
	if !bytes.Equal(cert, join(pemCert(leaf.cert), pemCert(inter.cert))) {
		t.Errorf("cert.pem must hold the certificate, then its chain; got\n%s", cert)
	}
	key, _ := os.ReadFile(keyPath)
	if !bytes.Equal(key, pemKey(t, leaf.key)) {
		t.Error("key.pem is not the key given")
	}
	if info, err := os.Stat(keyPath); err != nil || (info.Mode().Perm() != 0o600 && os.PathSeparator == '/') {
		t.Errorf("key.pem: %v, %v", info.Mode(), err)
	}
	if report, ok := CurrentCustomCertificate(); !ok || report.Name != "a.example.org" || len(report.Chain) != 1 {
		t.Errorf("the certificate in use: %+v, %t", report, ok)
	}

	wrong := &CustomCertificate{Certificate: pemCert(leaf.cert), Key: pemKey(t, other.key)}
	if err := configure(core.SSLCustom, wrong); err == nil {
		t.Error("a key of another certificate must be refused")
	}
	if err := configure(core.SSLSelfSigned, good); err == nil {
		t.Error("a certificate with another SSL type must be refused")
	}
	if err := configure(core.SSLCustom, nil); err != nil {
		t.Error(err)
	}
	after, _ := os.ReadFile(certPath)
	afterKey, _ := os.ReadFile(keyPath)
	if !bytes.Equal(after, cert) || !bytes.Equal(afterKey, key) {
		t.Error("the certificate changed without a new one")
	}
}

func TestCurrentCustomCertificateIsNeverChemOrcsOwn(t *testing.T) {
	certWarningsTest(t, "nginx", "custom", "a.example.org")
	dir := core.JoinPath(core.ProxyCompanion.Dir(), "ssl")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := GenerateSelfSignedCert(filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")); err != nil {
		t.Fatal(err)
	}
	if report, ok := CurrentCustomCertificate(); ok {
		t.Errorf("chemOrc's own certificate was taken for the user's: %+v", report)
	}
}
