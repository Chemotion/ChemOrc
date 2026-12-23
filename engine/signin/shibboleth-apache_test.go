package signin

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

const noSignIns = `{"settings":null,"others":[],"accounts":0}`

// ownFixture is alpha behind an Apache of the institution, which answers with
// metadata at the metadata address and with callback at the ELN's address.
func ownFixture(t *testing.T, apache, metadata string, callback proxy.ProxyAnswer) *[]proxy.ProxyQuestion {
	t.Helper()
	shibFixture(t, "", noSignIns, "")
	core.SetShibbolethSettings(core.ShibbolethSettings{Apache: apache, IdpMetadata: "https://idp.example.org/md", IdpEntityID: testIdpID})
	asked := &[]proxy.ProxyQuestion{}
	proxy.AskProxy = func(q proxy.ProxyQuestion) (proxy.ProxyAnswer, error) {
		*asked = append(*asked, q)
		if q.Path == core.ShibbolethMetadataPath {
			if metadata == "" {
				return proxy.ProxyAnswer{Status: http.StatusNotFound}, nil
			}
			return proxy.ProxyAnswer{Status: http.StatusOK, Body: []byte(metadata)}, nil
		}
		return callback, nil
	}
	return asked
}

func spMetadataOf(entityID string) string {
	return `<md:EntityDescriptor xmlns:md="urn:oasis:names:tc:SAML:2.0:metadata" entityID="` + entityID + `"><md:SPSSODescriptor><md:AssertionConsumerService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-POST" Location="https://eln.example.org/Shibboleth.sso/SAML2/POST" index="1"/></md:SPSSODescriptor></md:EntityDescriptor>`
}

func TestOwnApacheSteps(t *testing.T) {
	for _, tc := range []struct{ name, apache, metadata, want string }{
		{"files not installed", core.ShibbolethApacheOwn, "", "apache=done idp=done install=todo register=todo sign-in=todo test=todo"},
		{"somebody else's name", core.ShibbolethApacheOwn, spMetadataOf("https://other.example.org/shibboleth"), "apache=done idp=done install=todo register=todo sign-in=todo test=todo"},
		{"installed", core.ShibbolethApacheOwn, spMetadataOf("https://eln.example.org/shibboleth"), "apache=done idp=done install=done register=todo sign-in=todo test=todo"},
		{"its own name", core.ShibbolethApacheReady, spMetadataOf("https://sp.example.org/sp"), "apache=done install=done register=todo sign-in=todo test=todo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ownFixture(t, tc.apache, tc.metadata, proxy.ProxyAnswer{})
			got, guide := states(t)
			if got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
			if tc.apache == core.ShibbolethApacheReady && guide.Instances[0].EntityID != "https://sp.example.org/sp" {
				t.Errorf("entity ID %q is not the Apache's own", guide.Instances[0].EntityID)
			}
		})
	}
	// Shibboleth needs https at the instance's own address
	ownFixture(t, core.ShibbolethApacheOwn, "", proxy.ProxyAnswer{})
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), "http://eln.example.org")
	if got, _ := states(t); !strings.HasPrefix(got, "apache=problem") {
		t.Errorf("plain http: %s", got)
	}
}

// The ELN believes the headers of every request: it is switched on only
// behind an Apache that sends one without a session to the IdP.
func TestSignInStaysOffBehindAnOpenApache(t *testing.T) {
	for name, tc := range map[string]struct {
		answer proxy.ProxyAnswer
		ok     bool
	}{
		"passes it to the ELN": {proxy.ProxyAnswer{Status: http.StatusFound, Location: "https://eln.example.org/users/sign_up"}, false},
		"not found":            {proxy.ProxyAnswer{Status: http.StatusNotFound}, false},
		"guards it":            {proxy.ProxyAnswer{Status: http.StatusFound, Location: "https://idp.example.org/sso?SAMLRequest=x"}, true},
		"its own handler":      {proxy.ProxyAnswer{Status: http.StatusFound, Location: "/Shibboleth.sso/Login?target=x"}, true},
	} {
		ownFixture(t, core.ShibbolethApacheReady, spMetadataOf("https://sp.example.org/sp"), tc.answer)
		changed, err := SetELNShibboleth("alpha", ELNShibboleth{Enable: true, UID: "uid"})
		if changed != tc.ok || (err == nil) != tc.ok || (err != nil && !errors.Is(err, ErrShibbolethSetup)) {
			t.Errorf("%s: changed %v, %v", name, changed, err)
		}
	}
}

func TestChecksFindAWayPastTheApache(t *testing.T) {
	failed := func() string {
		checks, err := CheckShibboleth("alpha")
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, c := range checks {
			if !c.OK {
				names = append(names, c.Title)
			}
		}
		return strings.Join(names, ", ")
	}
	orig := elnPortOpen
	t.Cleanup(func() { elnPortOpen = orig })
	elnPortOpen = func(uint64) string { return "" }
	asked := ownFixture(t, core.ShibbolethApacheReady, spMetadataOf("https://sp.example.org/sp"), proxy.ProxyAnswer{Status: http.StatusFound, Location: "https://idp.example.org/sso"})
	elnButton = func(string) (string, error) { return "Shibboleth", nil }
	if got := failed(); got != "" {
		t.Errorf("failed: %s", got)
	}
	forged := false
	for _, q := range *asked {
		forged = forged || q.Headers["mail"] != ""
	}
	if !forged {
		t.Error("no request with made-up names was tried")
	}
	elnPortOpen = func(uint64) string { return "192.0.2.1:4000" }
	proxy.AskProxy = func(q proxy.ProxyQuestion) (proxy.ProxyAnswer, error) {
		if q.Headers != nil {
			return proxy.ProxyAnswer{Status: http.StatusFound, Location: "https://eln.example.org/users/sign_up"}, nil
		}
		return proxy.ProxyAnswer{Status: http.StatusFound, Location: "https://idp.example.org/sso"}, nil
	}
	if got := failed(); !strings.Contains(got, "Made-up names") || !strings.Contains(got, "The ELN's own port") {
		t.Errorf("failed: %s", got)
	}
}

func TestChooseShibbolethApache(t *testing.T) {
	shibFixture(t, "type: nginx, ssl: custom", noSignIns, "")
	if _, err := ChooseShibbolethApache(core.ShibbolethApacheOwn, false); !errors.Is(err, ErrShibbolethSetup) {
		t.Errorf("next to chemOrc's own proxy: %v", err)
	}
	if _, err := ChooseShibbolethApache("iis", false); !errors.Is(err, ErrShibbolethSetup) {
		t.Errorf("no Apache: %v", err)
	}
	if err := os.RemoveAll(core.ProxyCompanion.Dir()); err != nil {
		t.Fatal(err)
	}
	if _, err := ChooseShibbolethApache(core.ShibbolethApacheReady, true); err != nil {
		t.Fatal(err)
	}
	if s := core.ReadShibbolethSettings(); s.Apache != core.ShibbolethApacheReady || !s.Elsewhere {
		t.Errorf("stored %+v", s)
	}
	if core.BehindLocalApache("https://eln.example.org") {
		t.Error("an Apache elsewhere can't reach a port on loopback")
	}
	if _, err := os.Stat(filepath.Join(proxy.OwnApacheFolder(), core.ShibbolethInstallFilename)); err != nil {
		t.Error(err)
	}
	if _, err := ChooseShibbolethApache(core.ShibbolethApacheOwn, false); err != nil || !core.BehindLocalApache("https://eln.example.org") {
		t.Errorf("an Apache here: %v", err)
	}
	if core.BehindLocalApache("http://localhost:4000") {
		t.Error("an instance without a public address is not behind that Apache")
	}
}

// Taking the proxy away must not expose an ELN's Shibboleth address:
// an instance counts as showing the button when it says so, when it can't be
// asked although it runs, and when it is stopped but was set up for
// Shibboleth (its setting is read only when it starts again).
func TestShownButtonsFailsClosed(t *testing.T) {
	shibFixture(t, "type: apache", noSignIns, "")
	origUp, origButton := instanceUp, elnButton
	t.Cleanup(func() { instanceUp, elnButton = origUp, origButton })
	up := true
	instanceUp = func(string) bool { return up }

	elnButton = func(string) (string, error) { return "", nil }
	if got := ShownButtons(); len(got) != 0 {
		t.Errorf("running, no button: %v", got)
	}
	elnButton = func(string) (string, error) { return "", errors.New("no answer") }
	if got := ShownButtons(); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("running but can't be asked: %v, want alpha", got)
	}
	up = false
	if got := ShownButtons(); len(got) != 0 {
		t.Errorf("stopped, never set up for Shibboleth: %v", got)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "shibboleth_app_id"), "alpha")
	if got := ShownButtons(); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("stopped, set up for Shibboleth: %v, want alpha", got)
	}
}
