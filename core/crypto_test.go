package core

import (
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestTLSPolicySpellings pins the TLS policy in each server's spelling:
// TLS 1.2 and 1.3 only, the hybrid post-quantum group first.
func TestTLSPolicySpellings(t *testing.T) {
	for _, tc := range []struct{ name, got, want string }{
		{"groups", TLSGroupList(), "X25519MLKEM768:X25519:secp256r1:secp384r1"},
		{"nginx", NginxTLSProtocols(), "TLSv1.2 TLSv1.3"},
		{"apache", ApacheTLSProtocols(), "-all +TLSv1.2 +TLSv1.3"},
		{"traefik", TraefikTLSMinVersion(), "VersionTLS12"},
	} {
		if tc.got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, tc.got, tc.want)
		}
	}
	if TLSVersions[len(TLSVersions)-1] != "1.3" {
		t.Errorf("TLSVersions must run up to 1.3 (Traefik has only a minimum): %v", TLSVersions)
	}
}

func TestCertCurveIsP256(t *testing.T) {
	curve, err := CertCurve()
	if err != nil {
		t.Fatal(err)
	}
	if curve.Params().Name != "P-256" || CertKeyWanted() != "ECDSA P-256" {
		t.Errorf("certificate curve %s (%s), want P-256", curve.Params().Name, CertKeyWanted())
	}
}

func TestCertKeyDescription(t *testing.T) {
	curve := certCurves["secp384r1"]
	priv, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "t"}, NotBefore: time.Now(), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "cert.pem")
	if err := os.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0644); err != nil {
		t.Fatal(err)
	}
	if got := CertKeyDescription(path); got != "ECDSA P-384" {
		t.Errorf("got %q, want ECDSA P-384", got)
	}
	if got := CertKeyDescription(filepath.Join(t.TempDir(), "missing.pem")); got != "" {
		t.Errorf("a missing file: got %q, want \"\"", got)
	}
}

func TestValidShibbolethSPKeyBits(t *testing.T) {
	if !ValidShibbolethSPKeyBits(ShibbolethSPKeyBits) {
		t.Errorf("the default %d is not allowed", ShibbolethSPKeyBits)
	}
	for _, bits := range []int{0, 1024, 2048, 3000} {
		if ValidShibbolethSPKeyBits(bits) {
			t.Errorf("%d bits allowed", bits)
		}
	}
}
