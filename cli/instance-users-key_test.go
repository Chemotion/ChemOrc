package cli

import (
	"io"
	"strings"
	"sync"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

const (
	keyTestJane = `{"id":1,"email":"jane@example.org","abbr":"JD","name":"Jane Doe"}`
	keyTestJohn = `{"id":2,"email":"john@example.org","abbr":"jd","name":"John Doe"}`
)

// keyRails answers the user scripts with the given matches and records the
// JSON each Rails call got by stdin.
type keyRails struct {
	mu    sync.Mutex
	stdin []string
	// off makes a reset report that the user has no two-factor sign-in
	off bool
}

func (k *keyRails) twoFactor() string {
	if k.off {
		return "off"
	}
	return "reset"
}

func (k *keyRails) calls() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string(nil), k.stdin...)
}

func (k *keyRails) install(t *testing.T, found string) {
	t.Helper()
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	core.ExecCommandDir = func(dir string, in io.Reader, name string, args ...string) ([]byte, error) {
		joined := strings.Join(args, " ")
		if !strings.Contains(joined, "rails runner") {
			return orig(dir, in, name, args...)
		}
		if in != nil {
			b, _ := io.ReadAll(in)
			k.mu.Lock()
			k.stdin = append(k.stdin, string(b))
			k.mu.Unlock()
		}
		switch {
		case found == "[]" || strings.Contains(found, "},{"):
			return []byte(`{"found":` + found + `}`), nil
		case strings.Contains(joined, "user.destroy"):
			return []byte(`{"found":` + found + `,"result":"@deleted"}`), nil
		case strings.Contains(joined, "locked_at"):
			return []byte(`{"found":` + found + `,"result":"unlocked"}`), nil
		case strings.Contains(joined, "otp_backup_codes: nil"):
			return []byte(`{"found":` + found + `,"result":"` + k.twoFactor() + `"}`), nil
		case strings.Contains(joined, "user.update"):
			return []byte(`{"found":` + found + `,"result":"true"}`), nil
		case strings.Contains(joined, "user.type"):
			return []byte(`{"found":` + found + `,"details":{"firstname":"Jane","lastname":"Doe","type":"Person","twofactor":"on"}}`), nil
		}
		return []byte(`{"found":` + found + `}`), nil
	}
}

func runUsers(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var err error
	// the global flags go first, as they do in the tests of the other commands
	var global, rest []string
	for _, a := range args {
		if a == "--quiet" || a == "--dry-run" {
			global = append(global, a)
		} else {
			rest = append(rest, a)
		}
	}
	out := captureOutput(func() {
		rootCmd.SetArgs(append(append(global, "instance", "users"), rest...))
		err = rootCmd.Execute()
	})
	return out, err
}

// describe, unlock, update and delete take the abbreviation with --user and
// the address with --user or --email.
func TestUsersTakeEitherKey(t *testing.T) {
	for _, flags := range [][]string{{"--user", "jd"}, {"--user", "jane@example.org"}, {"--email", "jane@example.org"}} {
		teardown := testSetup(t)
		testRunningState = true
		var rails keyRails
		rails.install(t, "["+keyTestJane+"]")
		prompter = stubPrompter{confirmFn: func() bool { return true }}

		out, err := runUsers(t, append([]string{"describe"}, flags...)...)
		if err != nil || !strings.Contains(out, "email: jane@example.org") || !strings.Contains(out, "abbreviation: JD") || !strings.Contains(out, "twofactor: on") {
			t.Errorf("describe %v: %v\n%s", flags, err, out)
		}
		if got := rails.calls(); len(got) != 1 || !strings.Contains(got[0], `"user":"`+flags[1]+`"`) {
			t.Errorf("describe %v sent %v", flags, got)
		}
		if _, err := runUsers(t, append([]string{"unlock"}, flags...)...); err != nil {
			t.Errorf("unlock %v: %v", flags, err)
		}
		if _, err := runUsers(t, append([]string{"reset-2fa"}, flags...)...); err != nil {
			t.Errorf("reset-2fa %v: %v", flags, err)
		}
		if _, err := runUsers(t, append([]string{"delete"}, flags...)...); err != nil {
			t.Errorf("delete %v: %v", flags, err)
		}
		teardown()
	}
}

// On update --abbreviation stays the new value: the user is found once by
// the key and all changes go in one call by the address found.
func TestUsersUpdateByAbbreviationKeepsTheNewValue(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")

	_, err := runUsers(t, "--quiet", "update", "--user", "jd", "--abbreviation", "JX", "--firstname", "Janet", "--password=Secret123!")
	if err != nil {
		t.Fatal(err)
	}
	got := rails.calls()
	if len(got) != 2 {
		t.Fatalf("want 1 lookup and 1 update, got %d: %v", len(got), got)
	}
	if !strings.Contains(got[0], `"user":"jd"`) {
		t.Errorf("the lookup did not use the typed key: %s", got[0])
	}
	for _, c := range got[1:] {
		if !strings.Contains(c, `"user":"jane@example.org"`) {
			t.Errorf("a change went by the typed key, not the address: %s", c)
		}
	}
	if !strings.Contains(strings.Join(got, "\n"), `"name_abbreviation":"JX"`) {
		t.Errorf("the new abbreviation was not sent: %v", got)
	}
}

func TestUsersRefuseBothKeys(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")

	for _, action := range []string{"describe", "update", "unlock", "reset-2fa", "delete"} {
		args := []string{"--quiet", action, "--user", "jd", "--email", "jane@example.org"}
		if action == "update" {
			args = append(args, "--firstname", "x")
		}
		_, err := runUsers(t, args...)
		if err == nil || !strings.Contains(err.Error(), "not both") {
			t.Errorf("%s: no clear refusal: %v", action, err)
		}
	}
	if n := len(rails.calls()); n != 0 {
		t.Errorf("%d Rails calls although the keys were refused", n)
	}
}

// create has --email only.
func TestUsersCreateHasNoUserFlag(t *testing.T) {
	if cmd := findCommand(t, "instance users create"); cmd.Flags().Lookup("user") != nil {
		t.Errorf("create offers --user")
	}
}

// A key that matches no one or several users stops the command, naming the
// key and listing the matches; nothing is changed or deleted.
func TestUsersNotFoundAndSeveral(t *testing.T) {
	for found, want := range map[string][]string{
		"[]": {`"jd"`, "testinst"},
		"[" + keyTestJane + "," + keyTestJohn + "]": {"Jane Doe", "jane@example.org", "(JD)", "John Doe", "john@example.org", "(jd)"},
	} {
		for _, action := range []string{"describe", "update", "unlock", "reset-2fa", "delete"} {
			teardown := testSetup(t)
			testRunningState = true
			var rails keyRails
			rails.install(t, found)
			prompter = stubPrompter{confirmFn: func() bool { return true }}

			args := []string{action, "--user", "jd"}
			if action == "update" {
				args = append(args, "--firstname", "x")
			}
			_, err := runUsers(t, args...)
			if err == nil {
				t.Errorf("%s with %s did not fail", action, found)
			} else {
				for _, w := range want {
					if !strings.Contains(err.Error(), w) {
						t.Errorf("%s: the error lacks %q: %v", action, w, err)
					}
				}
			}
			for _, c := range rails.calls() {
				if strings.Contains(c, "updates") {
					t.Errorf("%s changed something after a refused lookup: %s", action, c)
				}
			}
			teardown()
		}
	}
}

// askPrompter records what is asked.
type askPrompter struct {
	stubPrompter
	confirms, strings []string
	yes               bool
}

func (a *askPrompter) Confirm(msg string, def bool) (bool, error) {
	a.confirms = append(a.confirms, msg)
	return a.yes, nil
}

func (a *askPrompter) String(msg string, validate func(string) error, suggestions ...string) (string, error) {
	a.strings = append(a.strings, msg)
	return "JD", nil
}

// Before a delete the user is shown whom it is, by name, address and
// abbreviation; declining deletes nothing; quiet mode asks nothing.
func TestUsersDeleteNamesTheResolvedPerson(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")

	ask := &askPrompter{}
	prompter = ask
	if _, err := runUsers(t, "delete", "--user", "jd"); err != nil {
		t.Fatal(err)
	}
	if len(ask.confirms) != 1 || !strings.Contains(ask.confirms[0], "Jane Doe <jane@example.org> (JD)") {
		t.Errorf("the confirmation does not name the person: %v", ask.confirms)
	}
	for _, c := range rails.calls() {
		if strings.Contains(c, "user") && !strings.Contains(c, `"user":"jd"`) {
			t.Errorf("a call went on after the answer no: %s", c)
		}
	}
	if len(rails.calls()) != 1 {
		t.Errorf("declining must leave it at the lookup: %v", rails.calls())
	}

	ask.yes = true
	rails.stdin = nil
	if _, err := runUsers(t, "delete", "--user", "jd"); err != nil {
		t.Fatal(err)
	}
	if got := rails.calls(); len(got) != 2 || !strings.Contains(got[1], `"user":"jane@example.org"`) {
		t.Errorf("the delete did not go by the address found: %v", got)
	}

}

// Quiet mode asks nothing and prints nothing; a missing key is an error.
func TestUsersQuietDeleteAsksAndPrintsNothing(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")
	ask := &askPrompter{}
	prompter = ask

	out, err := runUsers(t, "--quiet", "delete", "--user", "jd")
	if err != nil || len(ask.confirms) != 0 || strings.Contains(out, "Jane") || strings.Contains(out, "deleted") {
		t.Errorf("quiet delete: %v, asked %v, printed %q", err, ask.confirms, out)
	}
	if len(rails.calls()) != 2 {
		t.Errorf("quiet delete did not delete: %v", rails.calls())
	}
}

// The question for the key names both; a dry run asks nothing of the ELN.
func TestUsersAskForAddressOrAbbreviationAndDryRun(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")
	ask := &askPrompter{yes: true}
	prompter = ask

	if _, err := runUsers(t, "describe"); err != nil {
		t.Fatal(err)
	}
	if len(ask.strings) != 1 || !strings.Contains(ask.strings[0], "email address or abbreviation") {
		t.Errorf("the question: %v", ask.strings)
	}
	if got := rails.calls(); len(got) != 1 || !strings.Contains(got[0], `"user":"JD"`) {
		t.Errorf("the typed answer was not the key: %v", got)
	}

	rails.stdin = nil
}

func TestUsersDryRunAsksNothingOfTheELN(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")
	if _, err := runUsers(t, "--dry-run", "delete", "--user", "jd"); err != nil {
		t.Fatal(err)
	}
	if len(rails.calls()) != 0 {
		t.Errorf("a dry run asked the ELN: %v", rails.calls())
	}
}

func TestUsersQuietNeedsAKey(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	if _, err := runUsers(t, "--quiet", "describe"); err == nil || !strings.Contains(err.Error(), "--user") {
		t.Errorf("quiet describe without a key: %v", err)
	}
}

// Before a reset the user is shown by name, address and abbreviation and the
// question warns to check who asks; declining changes nothing; quiet mode
// asks and prints nothing; a user without two-factor sign-in is told so.
func TestUsersResetTwoFactor(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")

	ask := &askPrompter{}
	prompter = ask
	if _, err := runUsers(t, "reset-2fa", "--user", "jd"); err != nil {
		t.Fatal(err)
	}
	if len(ask.confirms) != 1 || !strings.Contains(ask.confirms[0], "Jane Doe <jane@example.org> (JD)") || !strings.Contains(ask.confirms[0], "really comes from that person") {
		t.Errorf("the confirmation does not name the person or warn: %v", ask.confirms)
	}
	if len(rails.calls()) != 1 {
		t.Errorf("declining must leave it at the lookup: %v", rails.calls())
	}

	ask.yes = true
	rails.stdin = nil
	out, err := runUsers(t, "reset-2fa", "--user", "jd")
	if err != nil {
		t.Fatal(err)
	}
	if got := rails.calls(); len(got) != 2 || !strings.Contains(got[1], `"user":"jane@example.org"`) {
		t.Errorf("the reset did not go by the address found: %v", got)
	}
	if !strings.Contains(out, "Two-factor sign-in of Jane Doe <jane@example.org> (JD) is off. They sign in with their password only, and can turn it on again in their profile.") {
		t.Errorf("success message: %q", out)
	}

	rails.off = true
	out, err = runUsers(t, "reset-2fa", "--user", "jd")
	if err != nil || !strings.Contains(out, "(JD) doesn't use two-factor sign-in; nothing to reset.") {
		t.Errorf("no two-factor: %v %q", err, out)
	}
}

// Quiet mode asks nothing and prints nothing about the user.
func TestUsersQuietResetTwoFactorAsksNothing(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")
	ask := &askPrompter{}
	prompter = ask

	out, err := runUsers(t, "--quiet", "reset-2fa", "--user", "jd")
	if err != nil || len(ask.confirms) != 0 || strings.Contains(out, "Jane") || strings.Contains(out, "Two-factor") {
		t.Errorf("quiet reset: %v, asked %v, printed %q", err, ask.confirms, out)
	}
	if len(rails.calls()) != 2 {
		t.Errorf("quiet reset did not reset: %v", rails.calls())
	}
}

// --new-email goes in the same single update as the other changes.
func TestUsersUpdateNewEmail(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	var rails keyRails
	rails.install(t, "["+keyTestJane+"]")
	if _, err := runUsers(t, "--quiet", "update", "--user", "jd", "--new-email", "not an address"); err == nil {
		t.Error("a malformed new address was accepted")
	}
	_, err := runUsers(t, "--quiet", "update", "--user", "jd", "--new-email", "janet@example.org", "--firstname", "Janet")
	if err != nil {
		t.Fatal(err)
	}
	got := rails.calls()
	if len(got) != 2 || !strings.Contains(got[1], `"email":"janet@example.org"`) || !strings.Contains(got[1], `"first_name":"Janet"`) || !strings.Contains(got[1], `"user":"jane@example.org"`) {
		t.Errorf("calls: %v", got)
	}
}
