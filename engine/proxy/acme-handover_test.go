package proxy

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// From nginx to Traefik with Let's Encrypt, the certificates certbot got are
// Traefik's own afterwards; a placeholder, one that has ended and one of
// another host are left for Traefik to ask for.
func TestCertificatesAreCarriedOverToTraefik(t *testing.T) {
	newStartScene(t)
	hosts := []string{"a.example.org", "b.example.org", "c.example.org", "d.example.org"}
	stubLookupHost(t, hosts...)
	setAddresses(t, map[string]string{"a": "https://a.example.org", "b": "https://b.example.org", "c": "https://c.example.org", "d": "https://d.example.org"})
	if err := ConfigureProxy(ProxySettings{Type: "nginx", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	issuer := newTestCert(t, "Example CA", nil, true, time.Now().Add(24*time.Hour*900))
	serve := func(host, name string, until time.Time) testCA {
		cert := newTestCert(t, name, &issuer, false, until, name)
		dir := filepath.Join("proxy", "certbot", "served", host)
		for file, content := range map[string][]byte{"fullchain.pem": pemCert(cert.cert), "privkey.pem": pemKey(t, cert.key)} {
			if err := os.WriteFile(filepath.Join(dir, file), content, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return cert
	}
	valid := serve("a.example.org", "a.example.org", time.Now().Add(60*24*time.Hour))
	serve("b.example.org", "b.example.org", time.Now().Add(-time.Hour))
	serve("c.example.org", "elsewhere.example.org", time.Now().Add(60*24*time.Hour))

	// a Traefik that ran here before has an account and a certificate of its own
	path := filepath.Join("proxy", "letsencrypt", "acme.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"myresolver":{"Account":{"Email":"admin@example.org"},"Certificates":[{"domain":{"main":"old.example.org"},"certificate":"","key":"","Store":"default"}]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ConfigureProxy(ProxySettings{Type: "traefik", HTTPPort: 80, HTTPSPort: 443, SSL: "letsencrypt", SSLEmail: "admin@example.org"}, nil); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]struct {
		Account      map[string]string
		Certificates []acmeCertificate
	}
	if err := json.Unmarshal(content, &file); err != nil {
		t.Fatal(err)
	}
	section := file[traefikResolver]
	if section.Account["Email"] != "admin@example.org" {
		t.Error("Traefik's account is gone")
	}
	var names []string
	for _, c := range section.Certificates {
		names = append(names, c.Domain.Main)
		if c.Domain.Main == "a.example.org" && (string(c.Certificate) != string(pemCert(valid.cert)) || string(c.Key) != string(pemKey(t, valid.key)) || c.Store != "default") {
			t.Error("the certificate is not the one certbot got")
		}
	}
	if got := strings.Join(names, " "); got != "old.example.org a.example.org" {
		t.Errorf("Traefik has the certificates of %s", got)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("acme.json has the mode %v", info.Mode())
	}

	// a longer valid one stays, a shorter one is replaced
	s := acmeSection{Certificates: []json.RawMessage{mustEntry(t, "a.example.org", valid)}}
	if s.put("a.example.org", nil, time.Now().Add(24*time.Hour)) {
		t.Error("a certificate that ends earlier replaced Traefik's")
	}
	if !s.put("a.example.org", json.RawMessage(`{}`), time.Now().Add(90*24*time.Hour)) || len(s.Certificates) != 1 {
		t.Error("a certificate that ends later did not replace Traefik's")
	}
}

func mustEntry(t *testing.T, host string, cert testCA) json.RawMessage {
	t.Helper()
	entry, err := json.Marshal(acmeCertificate{Domain: acmeDomain{Main: host}, Certificate: pemCert(cert.cert), Key: pemKey(t, cert.key), Store: "default"})
	if err != nil {
		t.Fatal(err)
	}
	return entry
}
