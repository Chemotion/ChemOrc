package api

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

// A certificate is checked without being stored, stored with the
// configuration, and described by the status; the key is never answered.
func TestProxyCertificateRoutes(t *testing.T) {
	defer apiTestSetup(t)()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "eln.example.org"}, DNSNames: []string{"eln.example.org"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().AddDate(1, 0, 0)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cert := string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	keyPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	keyLine := strings.Split(keyPEM, "\n")[1]
	server := NewServer()
	call := func(method, path string, body any) (int, string) {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, strings.NewReader(string(b)))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		server.ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), keyLine) {
			t.Errorf("%s answers with the key", path)
		}
		return rec.Code, rec.Body.String()
	}
	files := map[string]string{"certificate": cert, "key": keyPEM}

	if code, body := call("POST", "/api/system/proxy/certificate/check", files); code != http.StatusOK || !strings.Contains(body, `"hosts":["eln.example.org"]`) {
		t.Errorf("check: %d %s", code, body)
	}
	if _, ok := proxy.CurrentCustomCertificate(); ok {
		t.Error("a check must store nothing")
	}
	if code, body := call("POST", "/api/system/proxy/certificate/check", map[string]string{"certificate": cert}); code != http.StatusBadRequest {
		t.Errorf("without a key: %d %s", code, body)
	}
	ports := coretest.FreePorts(t, 2)
	configure := func(sslType string) (int, string) {
		return call("POST", "/api/system/proxy/configure", map[string]any{"proxyType": "nginx", "httpPort": ports[0], "httpsPort": ports[1], "sslType": sslType, "certificate": files})
	}
	if code, body := configure("none"); code != http.StatusBadRequest {
		t.Errorf("a certificate without HTTPS: %d %s", code, body)
	}
	if code, body := configure("custom"); code != http.StatusOK {
		t.Fatalf("configure: %d %s", code, body)
	}
	if code, body := call("GET", "/api/system/proxy/status", nil); code != http.StatusOK || !strings.Contains(body, `"certificate":{"name":"eln.example.org"`) {
		t.Errorf("status: %d %s", code, body)
	}
}
