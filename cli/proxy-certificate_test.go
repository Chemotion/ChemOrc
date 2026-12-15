package cli

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// writeTestCertificate writes a certificate and its key for host.
func writeTestCertificate(t *testing.T, certFile, keyFile, host string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: host}, DNSNames: []string{host},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for file, block := range map[string]*pem.Block{certFile: {Type: "CERTIFICATE", Bytes: der}, keyFile: {Type: "PRIVATE KEY", Bytes: keyDER}} {
		if err := os.WriteFile(file, pem.EncodeToMemory(block), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// --ssl-cert and --ssl-key switch to the custom type by themselves; files
// that don't fit, or another --ssl-type, are refused and change nothing.
func TestProxyConfigureCertificateFlags(t *testing.T) {
	defer testSetup(t)()
	writeTestCertificate(t, "one.pem", "one.key", "one.example.org")
	writeTestCertificate(t, "two.pem", "two.key", "two.example.org")
	configure := func(extra ...string) error {
		_, err := runEncCLI(t, append([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type=nginx"}, extra...)...)
		return err
	}
	name := func() string {
		report, _ := proxy.CurrentCustomCertificate()
		return report.Name
	}
	if err := configure("--ssl-cert=one.pem", "--ssl-key=one.key"); err != nil {
		t.Fatal(err)
	}
	if settings, _ := proxy.ReadProxySettings(); settings.SSL != core.SSLCustom || name() != "one.example.org" {
		t.Errorf("SSL type %q, certificate %q", settings.SSL, name())
	}
	for want, args := range map[string][]string{
		"does not belong": {"--ssl-cert=two.pem", "--ssl-key=one.key"},
		"--ssl-type":      {"--ssl-cert=two.pem", "--ssl-key=two.key", "--ssl-type=none"},
		"--ssl-cert":      {"--ssl-key=two.key"},
		"nothere.pem":     {"--ssl-cert=nothere.pem"},
	} {
		if err := configure(args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: expected an error with %q, got %v", args, want, err)
		}
	}
	if err := configure(); err != nil || name() != "one.example.org" {
		t.Errorf("configuring again must keep the certificate: %q, %v", name(), err)
	}
	// certificate and key in one file
	cert, _ := os.ReadFile("two.pem")
	key, _ := os.ReadFile("two.key")
	if err := os.WriteFile("both.pem", append(cert, key...), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"--ssl-cert=both.pem"}, {"--ssl-cert=both.pem", "--ssl-key=both.pem"}} {
		if err := configure(args...); err != nil || name() != "two.example.org" {
			t.Errorf("%v: %q, %v", args, name(), err)
		}
	}
}

// The questions: the files are asked for, and once there is a certificate it
// is kept unless it is to be replaced.
func TestProxyConfigureAsksForTheCertificate(t *testing.T) {
	defer testSetup(t)()
	writeTestCertificate(t, "one.pem", "one.key", "one.example.org")
	orig := prompter
	defer func() { prompter = orig }()
	answers := []string{"one.pem", "one.key", ""}
	asked := 0
	prompter = stubPrompter{stringFn: func() string { asked++; return answers[(asked-1)%3] }, confirmFn: func() bool { return false }}
	certificate, err := customCertificate(proxyConfigureCmd, false)
	if err != nil || certificate == nil || asked != 3 {
		t.Fatalf("certificate %v, %v, %d questions", certificate != nil, err, asked)
	}
	if err := os.MkdirAll("proxy/ssl", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("proxy/ssl/cert.pem", certificate.Certificate, 0o644); err != nil {
		t.Fatal(err)
	}
	asked = 0
	if kept, err := customCertificate(proxyConfigureCmd, false); err != nil || kept != nil || asked != 0 {
		t.Errorf("the certificate there must be kept without asking for files: %v, %v, %d", kept != nil, err, asked)
	}
}

func TestReadCertificateFileRefusesALargeFile(t *testing.T) {
	defer testSetup(t)()
	if err := os.WriteFile("big", make([]byte, core.CertFileMaxBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readCertificateFile("big"); err == nil {
		t.Error("expected a refusal")
	}
}
