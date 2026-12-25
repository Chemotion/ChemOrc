package proxy

import (
	"encoding/base64"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// realIdpMetadata is metadata as IdPs publish it; the parts can be left out.
func realIdpMetadata(t *testing.T, validUntil string, scope, certificate bool) string {
	t.Helper()
	dir := t.TempDir()
	certPath := filepath.Join(dir, "c.pem")
	if err := GenerateSelfSignedCert(certPath, filepath.Join(dir, "k.pem")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(certPath)
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(raw)
	scopeXML, certXML := "", ""
	if scope {
		scopeXML = `<shibmd:Scope regexp="false">example.org</shibmd:Scope>`
	}
	if certificate {
		certXML = `<md:KeyDescriptor use="signing"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>
` + base64.StdEncoding.EncodeToString(block.Bytes) + `
</ds:X509Certificate></ds:X509Data></ds:KeyInfo></md:KeyDescriptor>`
	}
	if validUntil != "" {
		validUntil = ` validUntil="` + validUntil + `"`
	}
	return `<?xml version="1.0"?><md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" xmlns:ds="http://www.w3.org/2000/09/xmldsig#" xmlns:shibmd="urn:mace:shibboleth:metadata:1.0" xmlns:mdui="urn:oasis:names:tc:SAML:metadata:ui" entityID="https://idp.example.org/idp/shibboleth"` + validUntil + `>
<md:IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol"><md:Extensions>` + scopeXML + `<mdui:UIInfo><mdui:DisplayName xml:lang="de">Universität Beispiel</mdui:DisplayName><mdui:DisplayName xml:lang="en">University of Example</mdui:DisplayName></mdui:UIInfo></md:Extensions>` + certXML + `
<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://idp.example.org/idp/profile/SAML2/POST/SSO"/>
<md:SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://idp.example.org/idp/profile/SAML2/Redirect/SSO"/>
</md:IDPSSODescriptor><md:Organization><md:OrganizationDisplayName xml:lang="en">Example organisation</md:OrganizationDisplayName></md:Organization></md:EntityDescriptor>`
}

func TestCheckIdpMetadata(t *testing.T) {
	report, err := CheckIdpMetadataContent([]byte(realIdpMetadata(t, "", true, true)))
	if err != nil {
		t.Fatal(err)
	}
	if report.EntityID != "https://idp.example.org/idp/shibboleth" || report.Name != "University of Example" || len(report.Scopes) != 1 || len(report.Certificates) != 1 || len(report.Warnings) != 0 {
		t.Errorf("report = %+v", report)
	}
	if len(report.SignInAddresses) != 2 || !strings.HasSuffix(report.SignInAddresses[0], "/Redirect/SSO") {
		t.Errorf("the redirect address comes first: %v", report.SignInAddresses)
	}

	same := strings.Replace(realIdpMetadata(t, "", true, true), "POST/SSO", "Redirect/SSO", 1)
	if report, err = CheckIdpMetadataContent([]byte(same)); err != nil || len(report.SignInAddresses) != 1 {
		t.Errorf("an address shared by redirect and POST is listed once: %v, %v", report.SignInAddresses, err)
	}

	report, err = CheckIdpMetadataContent([]byte(realIdpMetadata(t, time.Now().Add(72*time.Hour).UTC().Format(time.RFC3339), false, true)))
	if err != nil || len(report.Warnings) != 2 || !strings.Contains(report.Warnings[0], "valid until") || !strings.Contains(report.Warnings[1], "scope") {
		t.Errorf("warnings = %v, %v", report.Warnings, err)
	}

	for want, content := range map[string]string{
		"no readable XML":          "<html><body>the <br> metadata",
		"no SAML metadata":         "<feed/>",
		"a service, not an":        testIdpMetadata(),
		"2 identity providers":     testIdpMetadata("https://a.example.org", "https://b.example.org"),
		"no certificate":           realIdpMetadata(t, "", true, false),
		"valid until 2020-01-01":   realIdpMetadata(t, "2020-01-01T00:00:00Z", true, true),
		"no address for a SAML 2 ": testIdpMetadata("https://a.example.org"),
	} {
		if _, err := CheckIdpMetadataContent([]byte(content)); !errors.Is(err, ErrIdpMetadata) || !strings.Contains(err.Error(), want) {
			t.Errorf("want %q refused, got %v", want, err)
		}
	}
}

func TestCheckIdpMetadataFromAddress(t *testing.T) {
	offset := time.Duration(0)
	content := realIdpMetadata(t, "", true, true)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/md" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Date", time.Now().Add(offset).UTC().Format(http.TimeFormat))
		_, _ = io.WriteString(w, content)
	}))
	defer server.Close()
	if report, err := CheckIdpMetadata(server.URL + "/md"); err != nil || len(report.Warnings) != 0 {
		t.Errorf("same clock: %v, %v", report.Warnings, err)
	}
	offset = -10 * time.Minute
	if report, err := CheckIdpMetadata(server.URL + "/md"); err != nil || len(report.Warnings) != 1 || !strings.Contains(report.Warnings[0], "clock") {
		t.Errorf("another clock: %v, %v", report.Warnings, err)
	}
	if _, err := CheckIdpMetadata(server.URL + "/other"); !errors.Is(err, ErrIdpMetadata) || !strings.Contains(err.Error(), "404") {
		t.Errorf("missing page: %v", err)
	}
	if _, err := CheckIdpMetadata("http://idp.example.org/md"); !errors.Is(err, ErrIdpMetadata) || !strings.Contains(err.Error(), "plain http") {
		t.Errorf("plain http: %v", err)
	}
}

func TestStoreIdpMetadata(t *testing.T) {
	coretest.CoreTestFixture(t)
	good := []byte(realIdpMetadata(t, "", true, true))
	path, _, err := StoreProxyIdpMetadata(good)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := StoreProxyIdpMetadata([]byte("<x/>")); err == nil {
		t.Error("useless metadata was stored")
	}
	if kept, err := os.ReadFile(path); err != nil || string(kept) != string(good) {
		t.Errorf("the good file is gone: %v", err)
	}
}

func TestCheckShibbolethAppID(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "one", "name"), "one-1")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "two", "name"), "two-2")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "two", "shibboleth_app_id"), "eln2")
	for appID, ok := range map[string]bool{"one": true, "eln-1.x": true, "two": true, "eln2": false, "default": false, "": false, `a"b`: false, "a b": false} {
		if err := CheckShibbolethAppID("one", appID); (err == nil) != ok {
			t.Errorf("%q: %v", appID, err)
		}
	}
}

// TestAskProxy: the question goes to this machine whatever the name is, a
// redirect is answered and not followed.
func TestAskProxy(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Host, "eln.example.org:") {
			t.Errorf("host = %s", r.Host)
		}
		http.Redirect(w, r, "https://idp.example.org/sso?x=1", http.StatusFound)
	}))
	defer server.Close()
	_, port, _ := strings.Cut(strings.TrimPrefix(server.URL, "https://"), ":")
	answer, err := AskProxy(ProxyQuestion{PublicURL: "https://eln.example.org:" + port, Path: "/users/auth"})
	if err != nil || answer.Status != http.StatusFound || answer.Location != "https://idp.example.org/sso?x=1" {
		t.Errorf("answer = %+v, %v", answer, err)
	}
}

// New metadata doesn't overwrite what the settings of before name: a change
// that fails, or is gone back on, still finds it. What nothing names goes.
func TestIdpMetadataOfTheFormerSettingsStays(t *testing.T) {
	coretest.CoreTestFixture(t)
	first := []byte(realIdpMetadata(t, "", true, true))
	former, _, err := StoreProxyIdpMetadata(first)
	if err != nil {
		t.Fatal(err)
	}
	compose := "x-chemorc-settings: {type: apache, http_port: 80, https_port: 443, ssl: custom, shibboleth: true, idp_metadata: " + former + "}\nservices: {}\n"
	if err := os.WriteFile(core.ProxyCompanion.ComposePath(), []byte(compose), 0o644); err != nil {
		t.Fatal(err)
	}
	next, _, err := StoreProxyIdpMetadata([]byte(realIdpMetadata(t, "", true, true)))
	if err != nil || next == former {
		t.Fatalf("stored at %s, the former at %s (%v)", next, former, err)
	}
	RemoveUnusedIdpMetadata() // the change failed: the settings still name the former
	if kept, err := os.ReadFile(former); err != nil || string(kept) != string(first) {
		t.Errorf("the metadata in use is gone: %v", err)
	}
	if core.ExistingFile(next) {
		t.Error("the unused metadata stayed")
	}
}

// A certificate that the metadata names twice is reported once.
func TestIdpMetadataCertificateNamedTwice(t *testing.T) {
	content := realIdpMetadata(t, "", true, true)
	from, to := strings.Index(content, "<md:KeyDescriptor"), strings.Index(content, "</md:KeyDescriptor>")+len("</md:KeyDescriptor>")
	report, err := CheckIdpMetadataContent([]byte(content[:to] + content[from:to] + content[to:]))
	if err != nil || len(report.Certificates) != 1 {
		t.Errorf("certificates = %+v (%v)", report.Certificates, err)
	}
}
