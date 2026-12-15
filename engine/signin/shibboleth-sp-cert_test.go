package signin

import (
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// The SP key must be RSA: Shibboleth SP signs requests with RSA-SHA256 and an
// ECDSA key failed every login against Keycloak. An existing non-RSA certificate is replaced.
func TestShibbolethSPCertIsRSA(t *testing.T) {
	dir := t.TempDir()
	cert, key := filepath.Join(dir, "sp-cert.pem"), filepath.Join(dir, "sp-key.pem")
	if err := proxy.GenerateSelfSignedCert(cert, key); err != nil { // the old ECDSA kind
		t.Fatal(err)
	}
	if proxy.RsaCertificate(cert) {
		t.Fatal("setup: the TLS placeholder is expected to be ECDSA")
	}
	if err := proxy.GenerateShibbolethSPCert(cert, key, core.ShibbolethSPKeyBits); err != nil {
		t.Fatal(err)
	}
	if !proxy.RsaCertificate(cert) {
		t.Fatal("the SP certificate is not RSA")
	}
	b, _ := os.ReadFile(key)
	block, _ := pem.Decode(b)
	priv, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		t.Fatal(err)
	}
	var _ *rsa.PrivateKey = priv
	if priv.N.BitLen() != core.ShibbolethSPKeyBits {
		t.Errorf("key has %d bits, want %d", priv.N.BitLen(), core.ShibbolethSPKeyBits)
	}
	if fi, _ := os.Stat(key); fi.Mode().Perm() != 0o600 {
		t.Errorf("key mode %o, want 600", fi.Mode().Perm())
	}
}

// chemOrc's attribute map must map (not comment out) what the ELN reads.
func TestShibbolethAttributeMapHasELNAttributes(t *testing.T) {
	orig := config.DefaultConfigsFS
	config.DefaultConfigsFS = os.DirFS("../..") // the repo root, where payload/ lives
	defer func() { config.DefaultConfigsFS = orig }()
	content := proxy.GenerateShibbolethAttributeMap()
	var m struct {
		Attributes []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"id,attr"`
		} `xml:"Attribute"`
	}
	if err := xml.Unmarshal([]byte(content), &m); err != nil {
		t.Fatalf("attribute map is not valid XML: %v", err)
	}
	ids := map[string]bool{}
	for _, a := range m.Attributes {
		ids[a.ID] = true
	}
	for _, want := range []string{"eppn", "pairwise-id", "subject-id", "mail", "givenName", "sn"} {
		if !ids[want] {
			t.Errorf("attribute %q is not mapped", want)
		}
	}
	if !strings.Contains(proxy.GenerateApacheCompose(80, 443, "self-signed", "", true, ""), "./attribute-map.xml:/etc/shibboleth/attribute-map.xml:ro") {
		t.Error("the proxy compose doesn't mount chemOrc's attribute map")
	}
}
