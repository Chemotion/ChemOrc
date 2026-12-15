package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/signin"
)

const (
	oidcTestIssuer = "https://login.example.org/realms/main"
	oidcTestSecret = "a-client-secret-for-the-test"
	oidcTestNone   = `{"settings":null,"others":["shibboleth"],"accounts":0}`
	oidcTestSet    = `{"settings":{"enable":true,"label":"Example","issuer":"` + oidcTestIssuer + `","clientId":"eln","hasSecret":true},"others":[],"accounts":0}`
)

// oidcCLIFixture is testinst at an https address, running, whose database
// answers signIns; the provider answers with its description; the write into
// the ELN is recorded.
func oidcCLIFixture(t *testing.T, signIns string) (block *map[string]any, secret *string) {
	t.Helper()
	shibCLIFixture(t, "", signIns)
	got, gotSecret := map[string]any{}, ""
	document := `{"issuer":"` + oidcTestIssuer + `","authorization_endpoint":"https://login.example.org/auth","token_endpoint":"https://login.example.org/token"}`
	t.Cleanup(signin.SetOIDCSeamsForTest(
		func(string) ([]byte, int, error) { return []byte(document), 200, nil },
		func(_ string, b map[string]any, s string) (bool, error) {
			got, gotSecret = b, s
			return true, nil
		}))
	return &got, &gotSecret
}

func oidcRun(t *testing.T, args ...string) (string, error) {
	t.Helper()
	quiet := false
	rest := []string{}
	for _, a := range args {
		if a == "--quiet" {
			quiet = true
		} else {
			rest = append(rest, a)
		}
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), quiet)
	line := append(append([]string{}, oidcPath...), rest...)
	if quiet {
		line = append([]string{"--quiet"}, line...)
	}
	origArgs := os.Args
	os.Args = append([]string{origArgs[0]}, line...)
	defer func() { os.Args = origArgs }()
	return runEncCLI(t, line...)
}

func TestOIDCShowAndQuiet(t *testing.T) {
	defer testSetup(t)()
	oidcCLIFixture(t, oidcTestNone)
	out, err := oidcRun(t, "show")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Instance testinst (https://eln.example.org)", "Give the instance an https address", "https://eln.example.org/users/auth/openid_connect/callback", "openid email profile", "Subject: Registration of an OpenID Connect client", "[To do]", "Other sign-in services switched on: shibboleth"} {
		if !strings.Contains(out, want) {
			t.Errorf("show lacks %q:\n%s", want, out)
		}
	}
	if out, err = oidcRun(t, "show", "--quiet"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("quiet show prints nothing: %q, %v", out, err)
	}
	if _, err = oidcRun(t, "--quiet"); err == nil || !strings.Contains(err.Error(), "requires a subcommand") {
		t.Errorf("quiet group: %v", err)
	}
	if _, err = oidcRun(t, "show", "-n", "nobody", "--quiet"); err == nil {
		t.Error("an instance that does not exist")
	}
}

func TestOIDCMenuOffersTheNextStepFirst(t *testing.T) {
	defer testSetup(t)()
	oidcCLIFixture(t, oidcTestNone)
	var first []string
	prompter = stubPrompter{selectFn: func(options []string) string {
		first = options
		return core.ColoredExit
	}}
	_, _ = oidcRun(t)
	if len(first) == 0 || !strings.HasPrefix(first[0], "next: Register the ELN with the provider") {
		t.Errorf("menu = %v", first)
	}
}

func TestOIDCSet(t *testing.T) {
	defer testSetup(t)()
	block, secret := oidcCLIFixture(t, oidcTestNone)
	file := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(file, []byte(oidcTestSecret+"\nsecond line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := oidcRun(t, "set", "--quiet"); err == nil || !strings.Contains(err.Error(), "--issuer") {
		t.Errorf("nothing given in quiet mode: %v", err)
	}
	if _, err := oidcRun(t, "set", "--issuer", oidcTestIssuer, "--client-id", "eln", "--quiet"); err == nil || !strings.Contains(err.Error(), "--secret-file") {
		t.Errorf("no secret in quiet mode: %v", err)
	}
	if _, err := oidcRun(t, "set", "--issuer", "http://login.example.org", "--client-id", "eln", "--secret-file", file, "--quiet"); err == nil || !strings.Contains(err.Error(), "https") {
		t.Errorf("http issuer: %v", err)
	}
	if _, err := oidcRun(t, "set", "--issuer", oidcTestIssuer, "--client-id", "eln", "--secret-file", filepath.Join(t.TempDir(), "nothing"), "--quiet"); err == nil {
		t.Error("a secret file that is not there")
	}
	out, err := oidcRun(t, "set", "--issuer", oidcTestIssuer, "--client-id", "eln", "--label", "Example", "--secret-file", file, "--quiet")
	if err != nil {
		t.Fatal(err)
	}
	if *secret != oidcTestSecret || (*block)["client_id"] != "eln" || (*block)["label"] != "Example" || (*block)["enable"] != true {
		t.Errorf("the ELN was given %v, secret ok: %t", *block, *secret == oidcTestSecret)
	}
	if strings.Contains(out, oidcTestSecret) {
		t.Error("the secret is in the output")
	}
	if flag := oidcSetCmd.Flags().Lookup("secret"); flag != nil {
		t.Error("the secret must not be a flag")
	}
}

func TestOIDCSetAsksForTheSecretHidden(t *testing.T) {
	defer testSetup(t)()
	block, secret := oidcCLIFixture(t, oidcTestNone)
	prompter = stubPrompter{
		stringFn:   func() string { return "Example" },
		passwordFn: func() string { return oidcTestSecret },
		confirmFn:  func() bool { return false },
	}
	if _, err := oidcRun(t, "set", "--issuer", oidcTestIssuer, "--client-id", "eln"); err != nil {
		t.Fatal(err)
	}
	if *secret != oidcTestSecret || (*block)["label"] != "Example" {
		t.Errorf("block %v, secret asked for ok: %t", *block, *secret == oidcTestSecret)
	}
}

func TestOIDCSetKeepsTheSavedSecret(t *testing.T) {
	defer testSetup(t)()
	block, secret := oidcCLIFixture(t, oidcTestSet)
	prompter = stubPrompter{passwordFn: func() string { return "" }, confirmFn: func() bool { return false }}
	if _, err := oidcRun(t, "set", "--issuer", oidcTestIssuer, "--client-id", "eln", "--label", "Other"); err != nil {
		t.Fatal(err)
	}
	if *secret != "" || (*block)["label"] != "Other" {
		t.Errorf("block %v, secret %q", *block, *secret)
	}
	if _, err := oidcRun(t, "set", "--label", "Other", "--quiet"); err != nil {
		t.Errorf("quiet mode with everything saved: %v", err)
	}
}

func TestOIDCDisableAndTest(t *testing.T) {
	defer testSetup(t)()
	block, _ := oidcCLIFixture(t, oidcTestSet)
	if _, err := oidcRun(t, "disable", "--quiet"); err != nil {
		t.Fatal(err)
	}
	if (*block)["enable"] != false || len(*block) != 1 {
		t.Errorf("the ELN was given %v", *block)
	}
	out, err := oidcRun(t, "test")
	if err == nil || !strings.Contains(err.Error(), "checks failed") {
		t.Errorf("failing checks give an error: %v", err)
	}
	if !strings.Contains(out, "FAILED") || !strings.Contains(out, "The provider's description") {
		t.Errorf("test output:\n%s", out)
	}
}
