package signin

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

const testSecret = "s3cr3t-value-of-the-client"

// oidcDocument is a provider's description for the issuer.
func oidcDocument(issuer string, extra string) string {
	return `{"issuer":"` + issuer + `","authorization_endpoint":"https://login.example.org/auth","token_endpoint":"https://login.example.org/token"` + extra + `}`
}

// oidcProviderFixture makes the provider at the issuer answer with body.
func oidcProviderFixture(t *testing.T, status int, body string) *[]string {
	t.Helper()
	asked := &[]string{}
	orig := fetchOIDCDocument
	t.Cleanup(func() { fetchOIDCDocument = orig })
	fetchOIDCDocument = func(address string) ([]byte, int, error) {
		*asked = append(*asked, address)
		return []byte(body), status, nil
	}
	return asked
}

func TestReadOIDCProvider(t *testing.T) {
	const issuer = "https://login.example.org/realms/main"
	for _, tc := range []struct{ name, issuer, doc, want string }{
		{"fine", issuer, oidcDocument(issuer, `,"response_types_supported":["code","id_token"],"scopes_supported":["openid","email","profile"]`), ""},
		{"no lists", issuer, oidcDocument(issuer, ""), ""},
		{"slash at the end", issuer + "/", oidcDocument(issuer, ""), "differ by a slash"},
		{"slash only in the document", issuer, oidcDocument(issuer+"/", ""), "Use exactly"},
		{"another issuer", issuer, oidcDocument("https://other.example.org", ""), "refuses answers"},
		{"http", "http://login.example.org", "", "https"},
		{"empty", " ", "", "empty"},
		{"user info", "https://me:x@login.example.org", "", "user name"},
		{"query", issuer + "?a=b", "", "query"},
		{"fragment", issuer + "#a", "", "fragment"},
		{"no code flow", issuer, oidcDocument(issuer, `,"response_types_supported":["token"]`), "authorization code"},
		{"no openid", issuer, oidcDocument(issuer, `,"scopes_supported":["email"]`), "openid"},
		{"endpoint over http", issuer, strings.Replace(oidcDocument(issuer, ""), "https://login.example.org/token", "http://login.example.org/token", 1), "token_endpoint"},
		{"no JSON", issuer, "<html>", "no JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			asked := oidcProviderFixture(t, http.StatusOK, tc.doc)
			p, err := ReadOIDCProvider(tc.issuer)
			if tc.want == "" {
				if err != nil || p.Host != "login.example.org" || p.TokenEndpoint != "https://login.example.org/token" || p.Scheme != "https" {
					t.Fatalf("%+v, %v", p, err)
				}
				if !slices.Equal(*asked, []string{issuer + "/.well-known/openid-configuration"}) {
					t.Errorf("asked %v", *asked)
				}
				return
			}
			if !errors.Is(err, ErrOIDCSetup) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("%v, want %q", err, tc.want)
			}
			if tc.doc == "" && len(*asked) > 0 {
				t.Errorf("an unfit issuer was asked: %v", *asked)
			}
		})
	}
	t.Run("another port", func(t *testing.T) {
		const issuer = "https://login.example.org:8443/realms/main"
		asked := oidcProviderFixture(t, http.StatusOK, oidcDocument(issuer, ""))
		if p, err := ReadOIDCProvider(issuer); err != nil || p.Issuer != issuer || !slices.Equal(*asked, []string{issuer + "/.well-known/openid-configuration"}) {
			t.Errorf("%+v, %v, asked %v", p, err, *asked)
		}
	})
	t.Run("warns about missing scopes", func(t *testing.T) {
		oidcProviderFixture(t, http.StatusOK, oidcDocument(issuer, `,"scopes_supported":["openid"]`))
		if p, err := ReadOIDCProvider(issuer); err != nil || len(p.Warnings) != 2 {
			t.Errorf("%+v, %v", p, err)
		}
	})
	t.Run("answer 404", func(t *testing.T) {
		oidcProviderFixture(t, http.StatusNotFound, "")
		if _, err := ReadOIDCProvider(issuer); err == nil || !strings.Contains(err.Error(), "404") {
			t.Error(err)
		}
	})
	t.Run("too large", func(t *testing.T) {
		oidcProviderFixture(t, http.StatusOK, strings.Repeat(" ", core.OIDCDiscoveryMaxBytes+1))
		if _, err := ReadOIDCProvider(issuer); err == nil || !strings.Contains(err.Error(), "larger") {
			t.Error(err)
		}
	})
	t.Run("not reachable", func(t *testing.T) {
		orig := fetchOIDCDocument
		t.Cleanup(func() { fetchOIDCDocument = orig })
		fetchOIDCDocument = func(string) ([]byte, int, error) { return nil, 0, errors.New("no route") }
		if _, err := ReadOIDCProvider(issuer); !errors.Is(err, ErrOIDCSetup) || !strings.Contains(err.Error(), "no route") {
			t.Error(err)
		}
	})
}

// oidcFixture is the instance alpha at an address, running, whose database
// answers signIns. The write seam records what it is given. probe is what
// the ELN's container prints for the address test.
func oidcFixture(t *testing.T, address, signIns, button string) (block *map[string]any, secret *string) {
	t.Helper()
	coretest.ConfigBaselineFixture(t)
	coretest.StubDockerOK(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "alpha", "accessAddress"), address)
	answer := func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
		switch {
		case slices.Contains(args, "psql"):
			return []byte(signIns + "\n"), nil
		case slices.Contains(args, "sh"):
			return []byte("login.example.org 0 200 0.1\n"), nil
		}
		return []byte("Up 3 minutes\n"), nil
	}
	core.ExecCommandDir = answer
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		return answer("", stdin, name, args...)
	}
	got, gotSecret := map[string]any{}, ""
	origButton, origWrite, origStart := elnOIDCButton, writeELNOIDC, elnOIDCStart
	t.Cleanup(func() { elnOIDCButton, writeELNOIDC, elnOIDCStart = origButton, origWrite, origStart })
	elnOIDCButton = func(string) (string, error) { return button, nil }
	writeELNOIDC = func(_ string, b map[string]any, s string) (bool, error) {
		got, gotSecret = b, s
		return true, nil
	}
	oidcProviderFixture(t, http.StatusOK, oidcDocument("https://login.example.org/realms/main", ""))
	return &got, &gotSecret
}

const (
	oidcNone = `{"settings":null,"others":[],"accounts":0}`
	oidcSet  = `{"settings":{"enable":true,"label":"Example","issuer":"https://login.example.org/realms/main","clientId":"eln","hasSecret":true},"others":["github"],"accounts":0}`
)

func oidcStates(t *testing.T) (string, OIDCInstance) {
	t.Helper()
	guide, err := OIDCSetup()
	if err != nil {
		t.Fatal(err)
	}
	for _, inst := range guide.Instances {
		if inst.Name == "alpha" {
			var all []string
			for _, s := range inst.Steps {
				all = append(all, s.Key+"="+s.State)
			}
			return strings.Join(all, " "), inst
		}
	}
	t.Fatal("no alpha")
	return "", OIDCInstance{}
}

func TestOIDCSetupSteps(t *testing.T) {
	for _, tc := range []struct{ name, address, signIns, button, want string }{
		{"nothing", "https://eln.example.org", oidcNone, "", "address=done register=todo sign-in=todo test=todo"},
		{"plain http", "http://eln.example.org", oidcNone, "", "address=problem register=todo sign-in=todo test=todo"},
		{"localhost", "http://localhost:4000", oidcNone, "", "address=done register=todo sign-in=todo test=todo"},
		{"not restarted", "https://eln.example.org", oidcSet, "", "address=done register=done sign-in=waiting test=todo"},
		{"old label", "https://eln.example.org", oidcSet, "Other", "address=done register=done sign-in=waiting test=todo"},
		{"button", "https://eln.example.org", oidcSet, "Example", "address=done register=done sign-in=done test=todo"},
		{"used", "https://eln.example.org", strings.Replace(oidcSet, `"accounts":0`, `"accounts":3`, 1), "Example", "address=done register=done sign-in=done test=done"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oidcFixture(t, tc.address, tc.signIns, tc.button)
			got, inst := oidcStates(t)
			if got != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
			if !strings.HasSuffix(inst.RedirectURI, "/users/auth/openid_connect/callback") || !strings.Contains(inst.MailBody, inst.RedirectURI) {
				t.Errorf("redirect %q, mail:\n%s", inst.RedirectURI, inst.MailBody)
			}
		})
	}
}

func TestSetELNOIDC(t *testing.T) {
	block, secret := oidcFixture(t, "https://eln.example.org", oidcNone, "")
	s := ELNOIDC{Enable: true, Label: " Example ", Issuer: "https://login.example.org/realms/main", ClientID: "eln"}
	if _, err := SetELNOIDC("alpha", s, ""); !errors.Is(err, ErrOIDCSetup) || !strings.Contains(err.Error(), "no client secret") {
		t.Errorf("no secret stored or given: %v", err)
	}
	changed, err := SetELNOIDC("alpha", s, testSecret)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	want := map[string]any{"enable": true, "label": "Example", "issuer": s.Issuer, "scheme": "https", "host": "login.example.org",
		"authorization_endpoint": "https://login.example.org/auth", "token_endpoint": "https://login.example.org/token",
		"client_id": "eln", "redirect_uri": "https://eln.example.org/users/auth/openid_connect/callback"}
	if len(*block) != len(want) {
		t.Errorf("block %v", *block)
	}
	for k, v := range want {
		if (*block)[k] != v {
			t.Errorf("%s = %v, want %v", k, (*block)[k], v)
		}
	}
	if *secret != testSecret {
		t.Error("the secret did not reach the seam")
	}
	if _, ok := (*block)["client_secret"]; ok {
		t.Error("the secret is in the block")
	}
}

func TestSetELNOIDCKeepsAndRefuses(t *testing.T) {
	block, secret := oidcFixture(t, "https://eln.example.org", oidcSet, "")
	s := ELNOIDC{Enable: true, Label: "Example", Issuer: "https://login.example.org/realms/main", ClientID: "eln"}
	// the same answers again still reach the ELN: the address of the instance
	// may have changed, and with it the return address
	if _, err := SetELNOIDC("alpha", s, ""); err != nil || (*block)["redirect_uri"] != "https://eln.example.org/users/auth/openid_connect/callback" {
		t.Errorf("the return address was not written: %v, %v", err, *block)
	}
	write := writeELNOIDC
	writeELNOIDC = func(string, map[string]any, string) (bool, error) { return false, nil }
	if changed, err := SetELNOIDC("alpha", s, ""); err != nil || changed {
		t.Errorf("the ELN says nothing is different: %v, %v", changed, err)
	}
	writeELNOIDC = write
	s.Label = "Other"
	if changed, err := SetELNOIDC("alpha", s, ""); err != nil || !changed || (*block)["label"] != "Other" || *secret != "" {
		t.Errorf("a new label with the stored secret: %v, %v, %v, %q", changed, err, *block, *secret)
	}
	for name, change := range map[string]func(*ELNOIDC){
		"client ID missing": func(s *ELNOIDC) { s.ClientID = " " },
		"client ID spaces":  func(s *ELNOIDC) { s.ClientID = "a b" },
		"label too long":    func(s *ELNOIDC) { s.Label = strings.Repeat("x", core.OIDCLabelMaxLength+1) },
		"label line break":  func(s *ELNOIDC) { s.Label = "a\nb" },
		"issuer http":       func(s *ELNOIDC) { s.Issuer = "http://login.example.org" },
	} {
		bad := s
		change(&bad)
		if _, err := SetELNOIDC("alpha", bad, ""); !errors.Is(err, ErrOIDCSetup) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := SetELNOIDC("alpha", s, "two\nlines"); !errors.Is(err, ErrOIDCSetup) || strings.Contains(err.Error(), "two") {
		t.Errorf("a secret with a line break: %v", err)
	}
	if _, err := SetELNOIDC("nobody", s, testSecret); !errors.Is(err, ErrOIDCSetup) {
		t.Errorf("no such instance: %v", err)
	}
}

func TestSetELNOIDCRefusesAnAddressThatCannotWork(t *testing.T) {
	block, _ := oidcFixture(t, "http://eln.example.org", oidcNone, "")
	s := ELNOIDC{Enable: true, Issuer: "https://login.example.org/realms/main", ClientID: "eln"}
	if _, err := SetELNOIDC("alpha", s, testSecret); !errors.Is(err, ErrOIDCSetup) || !strings.Contains(err.Error(), "https") || len(*block) != 0 {
		t.Errorf("%v, %v", err, *block)
	}
}

// TestOIDCSecretStaysOut: not in what the seam's error says, and the seam
// that is not written yet fails plainly.
func TestOIDCSecretStaysOut(t *testing.T) {
	oidcFixture(t, "https://eln.example.org", oidcNone, "")
	s := ELNOIDC{Enable: true, Issuer: "https://login.example.org/realms/main", ClientID: "eln"}
	writeELNOIDC = func(string, map[string]any, string) (bool, error) {
		return false, errors.New("failed with " + testSecret)
	}
	if _, err := SetELNOIDC("alpha", s, testSecret); err == nil || strings.Contains(err.Error(), testSecret) {
		t.Errorf("the error says the secret: %v", err)
	}
	if got := scrubSecret(errors.New("x"), ""); got.Error() != "x" {
		t.Error(got)
	}
}

func TestWriteELNOIDC(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	answer, argv, sent := "saved", "", map[string]any{}
	core.ExecCommandDir = func(_ string, in io.Reader, name string, args ...string) ([]byte, error) {
		argv = name + " " + strings.Join(args, " ")
		sent = map[string]any{}
		if err := json.NewDecoder(in).Decode(&sent); err != nil {
			t.Fatal(err)
		}
		return []byte("boot noise\n" + answer + "\n"), nil
	}
	block := map[string]any{"enable": true, "client_id": "eln"}
	if changed, err := writeELNOIDC("alpha", block, testSecret); err != nil || !changed {
		t.Fatalf("%v, %v", changed, err)
	}
	if strings.Contains(argv, testSecret) || sent["client_secret"] != testSecret || sent["client_id"] != "eln" {
		t.Errorf("the secret goes on standard input only: %s, %v", argv, sent)
	}
	if !strings.Contains(argv, "m.save!") {
		t.Errorf("the ELN's model saves it: %s", argv)
	}
	if _, there := block["client_secret"]; there {
		t.Error("the caller's block got the secret")
	}
	answer = "same"
	if changed, err := writeELNOIDC("alpha", block, ""); err != nil || changed {
		t.Errorf("nothing different: %v, %v", changed, err)
	}
	if _, there := sent["client_secret"]; there {
		t.Error("an empty secret must not be sent: it would replace the stored one")
	}
	answer = "something else"
	if _, err := writeELNOIDC("alpha", block, ""); err == nil {
		t.Error("an answer that confirms nothing is an error")
	}
}

func TestDisableELNOIDC(t *testing.T) {
	block, _ := oidcFixture(t, "https://eln.example.org", oidcSet, "")
	if changed, err := DisableELNOIDC("alpha"); err != nil || !changed || len(*block) != 1 || (*block)["enable"] != false {
		t.Errorf("%v, %v, %v", changed, err, *block)
	}
	*block = map[string]any{}
	oidcFixture(t, "https://eln.example.org", strings.Replace(oidcSet, `"enable":true`, `"enable":false`, 1), "")
	if changed, err := DisableELNOIDC("alpha"); err != nil || changed {
		t.Errorf("already off: %v, %v", changed, err)
	}
	if _, err := DisableELNOIDC("nobody"); !errors.Is(err, ErrOIDCSetup) {
		t.Errorf("no such instance: %v", err)
	}
}

func TestCheckOIDC(t *testing.T) {
	const redirect = "https://eln.example.org/users/auth/openid_connect/callback"
	leads := func(location string) {
		elnOIDCStart = func(string) (oidcStartAnswer, error) {
			return oidcStartAnswer{Status: http.StatusFound, Location: location}, nil
		}
	}
	for _, tc := range []struct{ name, button, location, want string }{
		{"all good", "Example", "https://login.example.org/auth?client_id=eln&redirect_uri=https%3A%2F%2Feln.example.org%2Fusers%2Fauth%2Fopenid_connect%2Fcallback", "OK OK OK OK"},
		{"no button", "", "", "OK OK FAILED FAILED"},
		{"other client", "Example", "https://login.example.org/auth?client_id=old&redirect_uri=" + redirect, "OK OK OK FAILED"},
		{"other return address", "Example", "https://login.example.org/auth?client_id=eln&redirect_uri=https%3A%2F%2Fold.example.org%2Fcb", "OK OK OK FAILED"},
		{"other host", "Example", "https://evil.example.net/auth?client_id=eln&redirect_uri=" + redirect, "OK OK OK FAILED"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oidcFixture(t, "https://eln.example.org", oidcSet, tc.button)
			leads(tc.location)
			if tc.location == "" {
				elnOIDCStart = func(string) (oidcStartAnswer, error) { return oidcStartAnswer{Status: http.StatusNotFound}, nil }
			}
			checks, err := CheckOIDC("alpha")
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, c := range checks {
				word := "OK"
				if !c.OK {
					word = "FAILED"
				}
				got = append(got, word)
			}
			if strings.Join(got, " ") != tc.want {
				t.Errorf("%s: %+v", strings.Join(got, " "), checks)
			}
		})
	}
	t.Run("provider unreachable from the container", func(t *testing.T) {
		oidcFixture(t, "https://eln.example.org", oidcSet, "Example")
		core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
			switch {
			case slices.Contains(args, "psql"):
				return []byte(oidcSet), nil
			case slices.Contains(args, "sh"):
				return []byte("login.example.org 6 0 0\n"), nil
			}
			return []byte("Up 3 minutes\n"), nil
		}
		elnOIDCStart = func(string) (oidcStartAnswer, error) { return oidcStartAnswer{Status: 404}, nil }
		checks, err := CheckOIDC("alpha")
		if err != nil || checks[1].OK || !strings.Contains(checks[1].Text, "name not found") {
			t.Errorf("%+v, %v", checks, err)
		}
	})
	t.Run("nothing saved", func(t *testing.T) {
		oidcFixture(t, "https://eln.example.org", oidcNone, "")
		if _, err := CheckOIDC("alpha"); !errors.Is(err, ErrOIDCSetup) {
			t.Error(err)
		}
	})
}
