package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// stubAdminSetUp records the admin accounts set up, by instance; err is
// what the set-up answers.
func stubAdminSetUp(t *testing.T, err error) map[string]engine.AdminAccount {
	t.Helper()
	got := map[string]engine.AdminAccount{}
	orig := setUpAdminAccount
	t.Cleanup(func() { setUpAdminAccount = orig })
	setUpAdminAccount = func(name string, a engine.AdminAccount) error {
		got[name] = a
		return err
	}
	return got
}

func adminPasswordFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "admin-password")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func adminArgs(t *testing.T) []string {
	return []string{"--admin-email", "boss@example.org", "--admin-first-name", "Ada", "--admin-last-name", "Boss",
		"--admin-password-file", adminPasswordFile(t, "s3cret-Pass\nignored\n")}
}

// The --admin-* flags set up the admin account after the start; the
// password comes from the first line of its file and is written nowhere.
func TestFreshAdminFlagsSetUpTheAccountAfterTheStart(t *testing.T) {
	defer testSetup(t)()
	started := stubFreshStart(t)
	got := stubAdminSetUp(t, nil)
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, adminArgs(t)...)...)...); err != nil {
		t.Fatal(err)
	}
	want := engine.AdminAccount{Email: "boss@example.org", Firstname: "Ada", Lastname: "Boss", Password: "s3cret-Pass"}
	if !slices.Equal(*started, []string{"extra"}) || got["extra"] != want {
		t.Errorf("started %v, set up %+v", *started, got)
	}
	conf, _ := os.ReadFile(core.Conf.ConfigFileUsed())
	if strings.Contains(string(conf), "s3cret-Pass") {
		t.Error("the password is in the configuration")
	}
}

func TestFreshAdminFlagsAreRefusedWhenIncompleteOrNotStarted(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	got := stubAdminSetUp(t, nil)
	for name, extra := range map[string][]string{
		"no password file": {"--admin-email", "boss@example.org", "--admin-first-name", "A", "--admin-last-name", "B"},
		"no last name":     {"--admin-email", "boss@example.org", "--admin-first-name", "A", "--admin-password-file", adminPasswordFile(t, "pw")},
		"default e-mail":   {"--admin-email", core.ELNDefaultAdminEmail, "--admin-first-name", "A", "--admin-last-name", "B", "--admin-password-file", adminPasswordFile(t, "pw")},
		"empty password":   {"--admin-email", "boss@example.org", "--admin-first-name", "A", "--admin-last-name", "B", "--admin-password-file", adminPasswordFile(t, "\n")},
		"no start":         append(adminArgs(t), "--no-start"),
	} {
		if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, extra...)...)...); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if slices.Contains(core.AllInstances(), "extra") {
			t.Fatalf("%s: the instance was made", name)
		}
	}
	if len(got) != 0 {
		t.Errorf("set up: %v", got)
	}
}

// adminPrompter answers the guided run: yes or no to the admin account,
// and its fields.
type adminPrompter struct {
	stubPrompter
	admin   bool
	asked   []string
	answers map[string]string
}

func (p *adminPrompter) Confirm(msg string, def bool) (bool, error) {
	p.asked = append(p.asked, msg)
	if strings.Contains(msg, "admin account") {
		return p.admin, nil
	}
	if strings.Contains(msg, "port and the optional services") {
		return false, nil
	}
	return true, nil
}

func (p *adminPrompter) String(msg string, validate func(string) error, _ ...string) (string, error) {
	for key, answer := range p.answers {
		if strings.Contains(msg, key) {
			if err := validate(answer); err != nil {
				return "", err
			}
			return answer, nil
		}
	}
	return "", errors.New("not expected: " + msg)
}

func (p *adminPrompter) Password(string) (string, error) { return "typed-Pass", nil }

func TestFreshAsksForTheAdminAccountDefaultNo(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	got := stubAdminSetUp(t, nil)
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	p := &adminPrompter{}
	prompter = p
	if _, err := runEncCLI(t, freshArgs(t)...); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(p.asked, func(m string) bool { return strings.Contains(m, "admin account") }) || len(got) != 0 {
		t.Errorf("asked %v, set up %v", p.asked, got)
	}
}

func TestFreshGuidedAdminAccountIsSetUp(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	got := stubAdminSetUp(t, nil)
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	prompter = &adminPrompter{admin: true, answers: map[string]string{
		"E-mail": "boss@example.org", "First name": "Ada", "Last name": "Boss",
	}}
	if _, err := runEncCLI(t, freshArgs(t)...); err != nil {
		t.Fatal(err)
	}
	want := engine.AdminAccount{Email: "boss@example.org", Firstname: "Ada", Lastname: "Boss", Password: "typed-Pass"}
	if got["extra"] != want {
		t.Errorf("set up %+v", got)
	}
}

// The guided run checks the answers as they are typed: the default address
// is refused there.
func TestAdminQuestionsRefuseTheDefaultAddress(t *testing.T) {
	if adminEmailValidate(strings.ToUpper(core.ELNDefaultAdminEmail)) == nil || adminEmailValidate("boss@example.org") != nil {
		t.Error("the e-mail check")
	}
}

// A refusal of the ELN leaves the created and started instance, and says
// how to finish.
func TestFreshAdminFailureIsSaidAndTheInstanceStays(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	stubAdminSetUp(t, errors.New("Email has already been taken"))
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	prompter = &adminPrompter{}
	out, err := runEncCLI(t, freshArgs(t, adminArgs(t)...)...)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(core.AllInstances(), "extra") {
		t.Error("the instance went with the failed admin account")
	}
	if !strings.Contains(out, "instance users update") {
		t.Errorf("the way to finish is not said:\n%s", out)
	}
}

// The onboarding's first instance gets the admin account at its start.
func TestSetUpFirstInstanceSetsUpTheAdminAccount(t *testing.T) {
	defer testSetup(t)()
	started := stubFreshStart(t)
	got := stubAdminSetUp(t, nil)
	origSetup := core.CallVirtualizerDir
	t.Cleanup(func() { core.CallVirtualizerDir = origSetup })
	core.CallVirtualizerDir = func(string, []string) error { return nil }
	a := &engine.AdminAccount{Email: "boss@example.org", Firstname: "Ada", Lastname: "Boss", Password: "pw"}
	if err := setUpFirstInstance(firstInstance{name: "testinst", address: "http://localhost:4000", start: true, admin: a}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*started, []string{"testinst"}) || got["testinst"] != *a {
		t.Errorf("started %v, set up %v", *started, got)
	}
}
