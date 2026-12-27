package cli

import (
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/Chemotion/chemOrc/engine/signin"
)

const shibSettings = "type: apache, ssl: custom, shibboleth: true, idp_metadata: https://idp.example.org/md, idp_entity_id: https://idp.example.org/idp"

// shibCLIFixture is testinst at a public address behind a proxy with the
// settings (none when ""), running, whose database answers signIns. It
// returns what the Rails command was given.
func shibCLIFixture(t *testing.T, settings, signIns string) *map[string]any {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "accessAddress"), "https://eln.example.org")
	testRunningState = true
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
	before := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = before })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		switch {
		case slices.Contains(args, "psql") && slices.Contains(args, "-tA"):
			return []byte(signIns + "\n"), nil
		case slices.Contains(args, "runner"):
			raw, _ := io.ReadAll(stdin)
			_ = json.Unmarshal(raw, &given)
			return []byte("saved\n"), nil
		}
		return before(dir, stdin, name, args...)
	}
	origAsk := proxy.AskProxy
	t.Cleanup(func() { proxy.AskProxy = origAsk })
	proxy.AskProxy = func(proxy.ProxyQuestion) (proxy.ProxyAnswer, error) {
		return proxy.ProxyAnswer{Status: 200, Body: []byte(`<EntityDescriptor entityID="https://eln.example.org/shibboleth"/>`)}, nil
	}
	return &given
}

func shibRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	front := []string{}
	rest := []string{}
	for _, a := range args {
		if a == "--quiet" {
			front = append(front, a)
		} else {
			rest = append(rest, a)
		}
	}
	// a first run pins quiet in this process's configuration: say it each time
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), len(front) > 0)
	line := append(append(front, "system", "plugins", "sign-in", "shibboleth"), rest...)
	origArgs := os.Args
	os.Args = append([]string{origArgs[0]}, line...)
	defer func() { os.Args = origArgs }()
	return runEncCLI(t, line...)
}

func TestShibbolethStatusAndQuiet(t *testing.T) {
	defer testSetup(t)()
	shibCLIFixture(t, shibSettings, `{"settings":null,"others":["openid_connect"],"accounts":2}`)

	out, err := shibRun(t, "status")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"The Apache in front of the ELN", "Choose the Apache the browsers reach", "Prepare the reverse proxy", "Instance testinst (https://eln.example.org:8443)", "[Waiting]", "[To do]", "Register the instance with the IdP"} {
		if !strings.Contains(out, want) {
			t.Errorf("status lacks %q:\n%s", want, out)
		}
	}
	if out, err = shibRun(t, "status", "--quiet"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("quiet status prints nothing: %q, %v", out, err)
	}
	if _, err = shibRun(t, "--quiet"); err == nil || !strings.Contains(err.Error(), "requires a subcommand") {
		t.Errorf("quiet group: %v", err)
	}
}

func TestShibbolethMenuOffersTheNextStepFirst(t *testing.T) {
	defer testSetup(t)()
	shibCLIFixture(t, shibSettings, `{"settings":null,"others":[],"accounts":0}`)
	var first []string
	prompter = stubPrompter{selectFn: func(options []string) string {
		first = options
		return core.ColoredExit
	}}
	_, _ = shibRun(t)
	if len(first) == 0 || !strings.HasPrefix(first[0], "next: Register the instance with the IdP") {
		t.Errorf("menu = %v", first)
	}
}

func TestShibbolethIdpRefusesBeforeChanging(t *testing.T) {
	defer testSetup(t)()
	shibCLIFixture(t, "type: nginx, ssl: custom", "")
	federation := filepath.Join(t.TempDir(), "federation.xml")
	var b strings.Builder
	b.WriteString(`<EntitiesDescriptor xmlns="urn:oasis:names:tc:SAML:2.0:metadata">`)
	for _, id := range []string{"a", "b"} {
		b.WriteString(`<EntityDescriptor entityID="https://` + id + `.example.org"><IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol"><SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://` + id + `.example.org/sso"/></IDPSSODescriptor></EntityDescriptor>`)
	}
	b.WriteString(`</EntitiesDescriptor>`)
	if err := os.WriteFile(federation, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := shibRun(t, "idp", federation, "--quiet"); err == nil || !strings.Contains(err.Error(), "federation") {
		t.Errorf("federation file: %v", err)
	}
	if _, err := shibRun(t, "idp", "--quiet"); err == nil {
		t.Error("no source in quiet mode")
	}
	if _, err := shibRun(t, "idp", "http://idp.example.org/md", "--quiet"); err == nil {
		t.Error("plain http")
	}
	if now, _ := proxy.ReadProxySettings(); now.Type != "nginx" || now.Shibboleth {
		t.Errorf("the proxy was changed: %+v", now)
	}
}

func TestShibbolethRegister(t *testing.T) {
	defer testSetup(t)()
	shibCLIFixture(t, shibSettings, `{"settings":null,"others":[],"accounts":0}`)

	out, err := shibRun(t, "register")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"https://eln.example.org/shibboleth", "https://eln.example.org:8443/Shibboleth.sso/SAML2/POST", "Subject: Registration of a SAML 2 service provider"} {
		if !strings.Contains(out, want) {
			t.Errorf("register lacks %q", want)
		}
	}
	if _, err := shibRun(t, "register", "--state", "later", "--quiet"); err == nil || !strings.Contains(err.Error(), "sent, confirmed or none") {
		t.Errorf("bad state: %v", err)
	}
	if _, err := shibRun(t, "register", "--state", "sent", "--quiet"); err != nil {
		t.Fatal(err)
	}
	guide, _ := signin.ShibbolethSetup()
	if r := guide.Instances[0].Registration; r == nil || r.State != core.ShibbolethSent {
		t.Errorf("registration = %+v", r)
	}
	if _, err := shibRun(t, "register", "--state", "none", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if guide, _ = signin.ShibbolethSetup(); guide.Instances[0].Registration != nil && guide.Instances[0].Registration.State != "" {
		t.Error("the registration was not forgotten")
	}

	file := filepath.Join(t.TempDir(), "sp.xml")
	if _, err := shibRun(t, "register", "--save", file, "--quiet"); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(file); !strings.Contains(string(got), "eln.example.org/shibboleth") {
		t.Errorf("file = %q", got)
	}
	if _, err := shibRun(t, "register", "--save", file, "--quiet"); err == nil {
		t.Error("overwrote a file in quiet mode")
	}
	prompter = stubPrompter{confirmFn: func() bool { return false }}
	if _, err := shibRun(t, "register", "--save", file); err != nil {
		t.Errorf("declining the overwrite is no error: %v", err)
	}
}

func TestShibbolethSignIn(t *testing.T) {
	defer testSetup(t)()
	given := shibCLIFixture(t, shibSettings, `{"settings":{"enable":false,"label":"Old"},"others":["openid_connect"],"accounts":0}`)

	if _, err := shibRun(t, "sign-in", "--quiet"); err == nil || !strings.Contains(err.Error(), "--label") {
		t.Errorf("nothing given in quiet mode: %v", err)
	}
	if _, err := shibRun(t, "sign-in", "--uid", "nonsense", "--quiet"); err == nil || !strings.Contains(err.Error(), "nonsense") {
		t.Errorf("unknown attribute: %v", err)
	}
	if _, err := shibRun(t, "sign-in", "--label", "Example University", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if (*given)["enable"] != true || (*given)["label"] != "Example University" {
		t.Errorf("the ELN was given %v", *given)
	}
	if _, ok := (*given)["uid"]; !ok {
		t.Error("the default attribute is sent as null, to be removed")
	}
}

// --off=false is no --off: a button that is on stays on.
func TestShibbolethSignInOffFalseKeepsTheButton(t *testing.T) {
	defer testSetup(t)()
	given := shibCLIFixture(t, shibSettings, `{"settings":{"enable":true,"label":"Example University"},"others":[],"accounts":0}`)
	if _, err := shibRun(t, "sign-in", "--off=false", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if enable, sent := (*given)["enable"]; sent && enable != true {
		t.Errorf("--off=false switched the button off: %v", *given)
	}
}

func TestShibbolethAppIDAndCheck(t *testing.T) {
	defer testSetup(t)()
	shibCLIFixture(t, shibSettings, `{"settings":null,"others":[],"accounts":0}`)

	if _, err := shibRun(t, "app-id", "a b", "--quiet"); err == nil || !strings.Contains(err.Error(), "applicationId") {
		t.Errorf("bad id: %v", err)
	}
	if _, err := shibRun(t, "app-id", "--quiet"); err == nil {
		t.Error("no id in quiet mode")
	}
	if _, err := shibRun(t, "app-id", "chem-eln", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "testinst", "shibbolethAppID")); got == "" {
		guide, _ := signin.ShibbolethSetup()
		if guide.Instances[0].AppID != "chem-eln" {
			t.Errorf("applicationId = %q", guide.Instances[0].AppID)
		}
	}

	out, err := shibRun(t, "check")
	if err == nil || !strings.Contains(err.Error(), "checks failed") {
		t.Errorf("failing checks give an error: %v", err)
	}
	if !strings.Contains(out, "FAILED") || !strings.Contains(out, "The IdP's metadata") {
		t.Errorf("check output:\n%s", out)
	}
}

func TestShibbolethNeedsAPublicAddress(t *testing.T) {
	defer testSetup(t)()
	if _, err := shibRun(t, "register", "--quiet"); err == nil || !strings.Contains(err.Error(), "public address") {
		t.Errorf("got %v", err)
	}
}

// goodIdpMetadata is a file with the metadata of one IdP.
func goodIdpMetadata(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := proxy.GenerateSelfSignedCert(filepath.Join(dir, "c.pem"), filepath.Join(dir, "k.pem")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "c.pem"))
	if err != nil {
		t.Fatal(err)
	}
	block, _ := pem.Decode(raw)
	file := filepath.Join(dir, "idp.xml")
	content := `<EntityDescriptor xmlns="urn:oasis:names:tc:SAML:2.0:metadata" xmlns:ds="http://www.w3.org/2000/09/xmldsig#" entityID="https://idp.example.org/idp"><IDPSSODescriptor protocolSupportEnumeration="urn:oasis:names:tc:SAML:2.0:protocol"><KeyDescriptor use="signing"><ds:KeyInfo><ds:X509Data><ds:X509Certificate>` +
		base64.StdEncoding.EncodeToString(block.Bytes) + `</ds:X509Certificate></ds:X509Data></ds:KeyInfo></KeyDescriptor><SingleSignOnService Binding="urn:oasis:names:tc:SAML:2.0:bindings:HTTP-Redirect" Location="https://idp.example.org/sso"/></IDPSSODescriptor></EntityDescriptor>`
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

// With chemOrc's own proxy: the IdP makes it an Apache with Shibboleth, the
// flags are stored and kept, and configuring the proxy again keeps Shibboleth.
func TestShibbolethIdpOfTheProxy(t *testing.T) {
	defer testSetup(t)()
	shibCLIFixture(t, "type: nginx, ssl: self-signed", "")
	idp := goodIdpMetadata(t)
	stored := func() proxy.ProxySettings {
		settings, _ := proxy.ReadProxySettings()
		return settings
	}
	if _, err := shibRun(t, "idp", idp, "--key-bits=1000", "--quiet"); err == nil || !strings.Contains(err.Error(), "1000") {
		t.Errorf("a size that is not allowed: %v", err)
	}
	if _, err := shibRun(t, "idp", idp, "--contact=nobody", "--quiet"); err == nil || stored().Type != "nginx" {
		t.Errorf("a contact that is no address: %v, proxy %s", err, stored().Type)
	}
	for _, step := range []struct {
		args    []string
		contact string
		bits    int
	}{
		{nil, "", core.ShibbolethSPKeyBits},
		{[]string{"--contact=support@example.org", "--key-bits=4096"}, "support@example.org", 4096},
		{nil, "support@example.org", 4096},
		{[]string{"--contact="}, "", 4096},
		{[]string{"--contact=support@example.org"}, "support@example.org", 4096},
	} {
		if _, err := shibRun(t, append([]string{"idp", idp, "--quiet"}, step.args...)...); err != nil {
			t.Fatal(err)
		}
		if s := stored(); s.Type != "apache" || !s.Shibboleth || s.IdpEntityID != "https://idp.example.org/idp" || s.ShibbolethContact != step.contact || s.ShibbolethKeyBits != step.bits {
			t.Errorf("%v: stored %+v", step.args, s)
		}
	}
	if _, err := runEncCLI(t, "--quiet", "system", "plugins", "proxy", "configure", "--http-port=8080"); err != nil {
		t.Fatal(err)
	}
	if s := stored(); !s.Shibboleth || s.HTTPPort != 8080 || s.ShibbolethContact != "support@example.org" || s.ShibbolethKeyBits != 4096 {
		t.Errorf("configuring the ports changed Shibboleth's settings: %+v", s)
	}
	if _, err := shibRun(t, "idp", "--off", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if s := stored(); s.Shibboleth || s.Type != "apache" {
		t.Errorf("after --off: %+v", s)
	}
	if _, err := shibRun(t, "idp", "--off", "--quiet"); err == nil {
		t.Error("took Shibboleth off twice")
	}
}

func TestShibbolethOwnApache(t *testing.T) {
	defer testSetup(t)()
	shibCLIFixture(t, "", `{"settings":null,"others":[],"accounts":0}`)
	if _, err := shibRun(t, "apache", "--quiet"); err == nil || !strings.Contains(err.Error(), "own-shibboleth") {
		t.Errorf("no choice in quiet mode: %v", err)
	}
	if _, err := shibRun(t, "apache", "own", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if _, err := shibRun(t, "idp", goodIdpMetadata(t), "--key-bits=4096", "--quiet"); err == nil {
		t.Error("the key of an own Apache is not chemOrc's to make")
	}
	if _, err := shibRun(t, "idp", goodIdpMetadata(t), "--contact=support@example.org", "--quiet"); err != nil {
		t.Fatal(err)
	}
	out, err := shibRun(t, "apache", "--show")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"shib-keygen", "shibboleth2.xml", "idp-metadata.xml", "eln.example.org.conf", "Include "} {
		if !strings.Contains(out, want) {
			t.Errorf("--show lacks %q:\n%s", want, out)
		}
	}
	if _, ok := proxy.ReadProxySettings(); ok {
		t.Error("a proxy of chemOrc's own was set up")
	}
	if _, err := shibRun(t, "sign-in", "--label=Example", "--quiet"); err == nil || !strings.Contains(err.Error(), "doesn't guard") {
		t.Errorf("switched on behind an Apache that answers itself: %v", err)
	}
}
