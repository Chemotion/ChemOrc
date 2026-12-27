package signin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/proxy"
)

const testIdpID = "https://idp.example.org/idp"

// shibFixture is the instance alpha at a public address behind a proxy with
// settings; signIns is what its database answers. It returns what the Rails
// command was given.
func shibFixture(t *testing.T, settings, signIns, button string) *map[string]any {
	t.Helper()
	coretest.ConfigBaselineFixture(t)
	coretest.StubDockerOK(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), "https://eln.example.org")
	if settings != "" {
		path := core.ProxyCompanion.ComposePath()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		compose := "x-chemorc-settings: {http_port: 80, https_port: 8443, " + settings + "}\n" + core.ProxyPublicKey + ": {scheme: https, port: 8443}\nservices: {}\n"
		if err := os.WriteFile(path, []byte(compose), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	given := map[string]any{}
	answer := func(_ string, stdin io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case slices.Contains(args, "psql"):
			return []byte(signIns + "\n"), nil
		case slices.Contains(args, "runner"):
			raw, _ := io.ReadAll(stdin)
			if err := json.Unmarshal(raw, &given); err != nil {
				t.Errorf("stdin is no JSON: %v", err)
			}
			return []byte("noise\nsaved\n"), nil
		}
		return []byte("Up 3 minutes\n"), nil
	}
	core.ExecCommandDir = answer
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return answer("", stdin, name, args...)
	}
	origButton, origAsk := elnButton, proxy.AskProxy
	t.Cleanup(func() { elnButton, proxy.AskProxy = origButton, origAsk })
	elnButton = func(string) (string, error) { return button, nil }
	return &given
}

const shibOn = "type: apache, ssl: custom, shibboleth: true, idp_metadata: https://idp.example.org/md, idp_entity_id: " + testIdpID

func states(t *testing.T) (string, ShibbolethGuide) {
	t.Helper()
	guide, err := ShibbolethSetup()
	if err != nil {
		t.Fatal(err)
	}
	var all []string
	for _, s := range guide.Steps {
		all = append(all, s.Key+"="+s.State)
	}
	for _, inst := range guide.Instances {
		if inst.Name == "alpha" {
			for _, s := range inst.Steps {
				all = append(all, s.Key+"="+s.State)
			}
		}
	}
	return strings.Join(all, " "), guide
}

func TestShibbolethSetupSteps(t *testing.T) {
	const none, on = `{"settings":null,"others":[],"accounts":0}`, `{"settings":{"enable":true,"label":"Example"},"others":["github"],"accounts":0}`
	for _, tc := range []struct{ name, settings, signIns, button, want string }{
		{"no proxy", "", none, "", "apache=todo proxy=todo idp=todo register=todo sign-in=todo test=todo"},
		{"nginx", "type: nginx, ssl: custom", none, "", "apache=done proxy=done idp=todo register=todo sign-in=todo test=todo"},
		{"no HTTPS", "type: apache, ssl: none", none, "", "apache=done proxy=problem idp=todo register=todo sign-in=todo test=todo"},
		{"a federation", "type: apache, ssl: custom, shibboleth: true", none, "", "apache=done proxy=done idp=problem register=todo sign-in=todo test=todo"},
		{"ready", shibOn, none, "", "apache=done proxy=done idp=done register=todo sign-in=todo test=todo"},
		{"not restarted", shibOn, on, "", "apache=done proxy=done idp=done register=todo sign-in=waiting test=todo"},
		{"old label", shibOn, on, "Other", "apache=done proxy=done idp=done register=todo sign-in=waiting test=todo"},
		{"button", shibOn, on, "Example", "apache=done proxy=done idp=done register=todo sign-in=done test=todo"},
		{"button without Shibboleth", "type: apache, ssl: custom", on, "Example", "apache=done proxy=done idp=todo register=todo sign-in=problem test=todo"},
		{"used", shibOn, strings.Replace(on, `"accounts":0`, `"accounts":2`, 1), "Example", "apache=done proxy=done idp=done register=todo sign-in=done test=done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shibFixture(t, tc.settings, tc.signIns, tc.button)
			if got, _ := states(t); got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// TestShibbolethRegistration: a registration holds for the address and the
// IdP it was made for.
// The guide promises a change of the proxy's type only where chemOrc makes it.
func TestShibbolethProxyStepFollowsTheTypeChange(t *testing.T) {
	for _, proxyType := range []string{"nginx", "traefik"} {
		step := shibProxyStep(proxy.ProxySettings{Type: proxyType, SSL: core.SSLSelfSigned}, true, true, 1)
		refused := proxy.CheckTypeSwitch(proxyType, "apache") != nil
		if refused != (step.State == StepProblem) || refused == strings.Contains(step.Text, "changes it to Apache") {
			t.Errorf("%s (change refused: %t): %s: %s", proxyType, refused, step.State, step.Text)
		}
	}
}

func TestShibbolethRegistration(t *testing.T) {
	shibFixture(t, shibOn, `{"settings":null,"others":[],"accounts":0}`, "")
	_, guide := states(t)
	mail := guide.Instances[0].MailBody
	for _, want := range []string{"https://eln.example.org/shibboleth", "https://eln.example.org:8443/Shibboleth.sso/SAML2/POST", "https://eln.example.org:8443/Shibboleth.sso/Metadata"} {
		if !strings.Contains(mail, want) {
			t.Errorf("the mail lacks %s:\n%s", want, mail)
		}
	}
	for state, want := range map[string]string{core.ShibbolethSent: "register=waiting", core.ShibbolethConfirmed: "register=done", "": "register=todo"} {
		if err := SetShibbolethRegistration("alpha", state); err != nil {
			t.Fatal(err)
		}
		if got, _ := states(t); !strings.Contains(got, want) {
			t.Errorf("%q: %s", state, got)
		}
	}
	if err := SetShibbolethRegistration("alpha", "maybe"); !errors.Is(err, ErrShibbolethSetup) {
		t.Errorf("unknown state: %v", err)
	}
	if err := SetShibbolethRegistration("alpha", core.ShibbolethConfirmed); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), "https://other.example.org")
	if got, _ := states(t); !strings.Contains(got, "register=todo") {
		t.Errorf("another address keeps the registration: %s", got)
	}
}

func TestSetELNShibboleth(t *testing.T) {
	given := shibFixture(t, shibOn, `{"settings":{"enable":false,"uid":"mail"},"others":["github"],"accounts":0}`, "")
	changed, err := SetELNShibboleth("alpha", ELNShibboleth{Enable: true, Label: " Example ", UID: "eppn"})
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	got, _ := json.Marshal(*given)
	if want := `{"email":null,"enable":true,"first_name":null,"label":"Example","last_name":null,"uid":null}`; string(got) != want {
		t.Errorf("given %s\nwant  %s", got, want)
	}
	if changed, err := SetELNShibboleth("alpha", ELNShibboleth{UID: "mail"}); err != nil || changed {
		t.Errorf("the same setting was written again: %v, %v", changed, err)
	}
	if _, err := SetELNShibboleth("alpha", ELNShibboleth{Enable: true, UID: "employeeNumber"}); !errors.Is(err, ErrShibbolethSetup) {
		t.Errorf("an attribute the proxy drops: %v", err)
	}
	shibFixture(t, "type: apache, ssl: custom", `{"settings":null,"others":[],"accounts":0}`, "")
	if _, err := SetELNShibboleth("alpha", ELNShibboleth{Enable: true}); !errors.Is(err, ErrShibbolethSetup) {
		t.Errorf("a button that leads nowhere: %v", err)
	}
}

// Switching the sign-in on is kept in chem_orc.yml, which stays valid, and
// shows a stopped instance as one with the button.
func TestSetELNShibbolethIsRecordedForAStoppedInstance(t *testing.T) {
	shibFixture(t, shibOn, `{"settings":{"enable":false,"uid":"mail"},"others":[],"accounts":0}`, "")
	origUp := instanceUp
	t.Cleanup(func() { instanceUp = origUp })
	instanceUp = func(string) bool { return false }
	if got := ShownButtons(); len(got) != 0 {
		t.Fatalf("before: %v", got)
	}
	if _, err := SetELNShibboleth("alpha", ELNShibboleth{Enable: true}); err != nil {
		t.Fatal(err)
	}
	if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
		t.Errorf("the stored file is not valid: %v", err)
	}
	onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil || !onDisk.GetBool(core.JoinKey(core.InstancesWord, "alpha", core.ShibbolethEnabledKey)) {
		t.Errorf("not stored: %v", err)
	}
	if got := ShownButtons(); !slices.Equal(got, []string{"alpha"}) {
		t.Errorf("stopped, enabled: %v", got)
	}
	if _, err := SetELNShibboleth("alpha", ELNShibboleth{}); err != nil {
		t.Fatal(err)
	}
	if got := ShownButtons(); len(got) != 0 {
		t.Errorf("stopped, disabled again: %v", got)
	}
}

func TestLeadsTo(t *testing.T) {
	to := []string{"https://idp.example.org/redirect", "https://idp.example.org/post"}
	for want, answer := range map[string]proxy.ProxyAnswer{
		"":                       {Status: http.StatusFound, Location: to[0] + "?SAMLRequest=x"},
		"leads to other.example": {Status: http.StatusFound, Location: "https://other.example/x"},
		"answered 404":           {Status: http.StatusNotFound},
	} {
		if err := leadsTo(answer, to); (want == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), want)) {
			t.Errorf("%+v: %v", answer, err)
		}
	}
	if err := leadsTo(proxy.ProxyAnswer{Status: http.StatusOK, Body: []byte(`<form action="` + to[1] + `">`)}, to); err != nil {
		t.Errorf("a form: %v", err)
	}
	if err := leadsTo(proxy.ProxyAnswer{Status: http.StatusFound, Location: "https://x"}, nil); err == nil {
		t.Error("no address is no success")
	}
}

func TestEnableShibbolethRefusesBeforeChanging(t *testing.T) {
	shibFixture(t, "type: nginx, ssl: custom", "", "")
	before, _ := os.ReadFile(core.ProxyCompanion.ComposePath())
	if _, _, err := EnableShibboleth("", []byte("<html/>"), nil, 0); !errors.Is(err, proxy.ErrIdpMetadata) {
		t.Errorf("useless metadata: %v", err)
	}
	bad := "nobody"
	if _, _, err := EnableShibboleth("", []byte("<html/>"), &bad, 0); !errors.Is(err, ErrShibbolethSetup) {
		t.Errorf("useless contact: %v", err)
	}
	if after, _ := os.ReadFile(core.ProxyCompanion.ComposePath()); string(after) != string(before) {
		t.Error("the proxy was changed")
	}
	shibFixture(t, "", "", "")
	if _, _, err := EnableShibboleth("https://idp.example.org/md", nil, nil, 0); !errors.Is(err, ErrShibbolethSetup) {
		t.Errorf("no proxy: %v", err)
	}
}

// A proxy without HTTPS can't carry the sign-in: it is refused before
// anything is written.
func TestEnableShibbolethRefusesAProxyWithoutHTTPS(t *testing.T) {
	shibFixture(t, "type: nginx, ssl: none", "", "")
	before, _ := os.ReadFile(core.ProxyCompanion.ComposePath())
	_, _, err := EnableShibboleth("", []byte("<html/>"), nil, 0)
	if !errors.Is(err, ErrShibbolethSetup) || !strings.Contains(err.Error(), "HTTPS") {
		t.Errorf("a proxy without https: %v", err)
	}
	if after, _ := os.ReadFile(core.ProxyCompanion.ComposePath()); string(after) != string(before) {
		t.Error("the proxy was changed")
	}
}

// A Traefik proxy can't become Apache: the setup says so as a refusal and
// leaves no IdP file behind.
func TestEnableShibbolethRefusesTypeSwitchBeforeWriting(t *testing.T) {
	shibFixture(t, "type: traefik, ssl: custom", "", "")
	_, _, err := EnableShibboleth("", []byte("<html/>"), nil, 0)
	if !errors.Is(err, ErrShibbolethSetup) || !strings.Contains(err.Error(), "traefik") {
		t.Errorf("traefik to apache: %v", err)
	}
	if files, _ := filepath.Glob(filepath.Join(core.ProxyCompanion.Dir(), "idp-metadata*")); len(files) != 0 {
		t.Errorf("an IdP file was written: %v", files)
	}
}
