package engine

import (
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// TestListUsers_IgnoresBootNoise proves the end-to-end fix: ListUsers must
// return the actual email list, not fragments of the Rails boot log.
func TestListUsers_IgnoresBootNoise(t *testing.T) {
	coretest.CoreTestFixture(t)
	origExecCommandDir := core.ExecCommandDir
	defer func() {
		core.ExecCommandDir = origExecCommandDir
	}()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(`Deleting all reccuring jobs: ["%InitCronJobsJob%", "%PubchemCidJob%"]
2026-07-22 15:17:17 +0200, [INFO]: Rescheduling reccuring jobs
[{"email":"eln-admin@example.org","abbr":"EA","current":null,"last":null,"has_space":true,"used":0,"allocated":0},{"email":"second@example.org","abbr":"SE","current":"2026-12-01T10:00:00Z","last":null,"has_space":true,"used":2048,"allocated":0}]
`), nil
	}

	users, err := ListUsers("inst1", 0)
	if err != nil {
		t.Fatalf("ListUsers: %v", err)
	}
	want := []string{"second@example.org", "eln-admin@example.org"} // signed in first, never last
	if len(users) != len(want) {
		t.Fatalf("expected %d users, got %d: %v", len(want), len(users), users)
	}
	for i, u := range users {
		if u.Email != want[i] {
			t.Errorf("expected user[%d] = %q, got %q (full list: %v)", i, want[i], u.Email, users)
		}
	}
}

// userRemainingTestSetup wires up the standard WorkDir/Conf test fixture used
// throughout this package's tests and returns a func to restore ExecCommandDir
// stubs plus the original values via t.Cleanup.
func userRemainingTestSetup(t *testing.T) {
	t.Helper()
	coretest.CoreTestFixture(t)
	origExecCommandDir := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = origExecCommandDir })

	core.Conf.Set(core.JoinKey(core.InstancesWord, "inst1", "name"), "inst1-123")
}

// userRemainingTestBootNoise is a representative slice of the Rails boot
// logging that precedes every script's final `puts` output, matching the
// fixture used in instance-users_test.go.
const userRemainingTestBootNoise = `Deleting all reccuring jobs: ["%InitCronJobsJob%", "%CollectDataFromMailJob%"]
2026-07-22 15:17:17 +0200, [INFO]: Rescheduling reccuring jobs
2026-07-22 15:17:17 +0200, [WARN]: Creating scope :open. Overwriting existing method SampleTask.open.
`

// userRemainingTestStubOutput builds a stub ExecCommandDir returning the
// given last line prefixed with representative boot noise.
func userRemainingTestStubOutput(lastLine string) func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
	return func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return []byte(userRemainingTestBootNoise + lastLine + "\n"), nil
	}
}

// userRemainingTestStubError builds a stub ExecCommandDir that fails.
func userRemainingTestStubError(errMsg string) func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
	return func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		return nil, core.ToError(errMsg)
	}
}

func TestUserExists(t *testing.T) {
	userRemainingTestSetup(t)

	t.Run("user found", func(t *testing.T) {
		core.ExecCommandDir = userRemainingTestStubOutput("jane@example.org")
		if found, err := UserExists("inst1", "jane@example.org"); err != nil || !found {
			t.Errorf("expected UserExists to return true")
		}
	})

	t.Run("user not found", func(t *testing.T) {
		core.ExecCommandDir = userRemainingTestStubOutput("nil")
		if found, err := UserExists("inst1", "jane@example.org"); err != nil || found {
			t.Errorf("expected UserExists to return false without error")
		}
	})

	t.Run("exec error", func(t *testing.T) {
		core.ExecCommandDir = userRemainingTestStubError("boom")
		if found, err := UserExists("inst1", "jane@example.org"); err == nil || found {
			t.Errorf("expected UserExists to return the error on exec failure")
		}
	})
}

func TestUserExistsReportsOutputNotUnderstood(t *testing.T) {
	userRemainingTestSetup(t)
	core.ExecCommandDir = userRemainingTestStubOutput("garbage")
	if found, err := UserExists("inst1", "jane@example.org"); err == nil || found {
		t.Errorf("expected an error for an output that is neither nil nor the address, got %v %v", found, err)
	}
}

func TestCreateUser(t *testing.T) {
	userRemainingTestSetup(t)

	t.Run("success", func(t *testing.T) {
		core.ExecCommandDir = userRemainingTestStubOutput("true")
		err := CreateUser("inst1", "jane@example.org", "Jane", "Doe", "Person", "JD", "secret")
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("validation error from rails", func(t *testing.T) {
		core.ExecCommandDir = userRemainingTestStubOutput("ERROR: Email has already been taken")
		err := CreateUser("inst1", "jane@example.org", "Jane", "Doe", "Person", "JD", "secret")
		if err == nil {
			t.Fatalf("expected an error, got nil")
		}
	})

	t.Run("an answer that confirms nothing is an error", func(t *testing.T) {
		core.ExecCommandDir = userRemainingTestStubOutput("something else 100%d")
		if err := CreateUser("inst1", "jane@example.org", "Jane", "Doe", "Person", "JD", "secret"); err == nil {
			t.Fatalf("expected an error, got nil")
		}
	})

	t.Run("exec error propagates", func(t *testing.T) {
		core.ExecCommandDir = userRemainingTestStubError("boom")
		err := CreateUser("inst1", "jane@example.org", "Jane", "Doe", "Person", "JD", "secret")
		if err == nil {
			t.Fatalf("expected exec error to propagate")
		}
	})
}

// userStub answers the Rails command with one reply line (after boot noise)
// and keeps the script and the JSON the command was given.
type userStub struct {
	script, stdin string
	calls         int
}

func (u *userStub) install(reply string) {
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		u.calls++
		u.script = args[len(args)-1]
		if stdin != nil {
			b, _ := io.ReadAll(stdin)
			u.stdin = string(b)
		}
		return []byte(userRemainingTestBootNoise + reply + "\n"), nil
	}
}

const (
	janeJSON  = `{"id":7,"email":"jane@example.org","abbr":"JD","name":"Jane Doe"}`
	janeTwoJS = `{"id":8,"email":"jd@example.com","abbr":"jd","name":"John Doe"}`
)

// Every action finds its user with the same helper, the key travels by
// stdin and never in the script text, an email and an abbreviation both go.
func TestUserActionsUseTheFinderAndSendTheKeyByStdin(t *testing.T) {
	for _, key := range []string{"jane@example.org", "JD", "weird'; system('x') #"} {
		for name, act := range map[string]func() error{
			"find":     func() error { _, err := FindUser("inst1", key); return err },
			"update":   func() error { _, err := UpdateUser("inst1", key, map[string]any{"first_name": "Janet"}); return err },
			"unlock":   func() error { _, _, err := UnlockUser("inst1", key); return err },
			"delete":   func() error { _, err := DeleteUser("inst1", key); return err },
			"reset2fa": func() error { _, _, err := ResetTwoFactor("inst1", key); return err },
			"show":     func() error { _, err := GetUserDetails("inst1", key); return err },
		} {
			userRemainingTestSetup(t)
			var stub userStub
			stub.install(`{"found":[` + janeJSON + `],"result":"true","details":{}}`)
			if name == "unlock" {
				stub.install(`{"found":[` + janeJSON + `],"result":"unlocked"}`)
			}
			if name == "delete" {
				stub.install(`{"found":[` + janeJSON + `],"result":"@deleted"}`)
			}
			if name == "reset2fa" {
				stub.install(`{"found":[` + janeJSON + `],"result":"reset"}`)
			}
			if err := act(); err != nil {
				t.Fatalf("%s %q: %v", name, key, err)
			}
			if !strings.HasPrefix(stub.script, userFinderScript) {
				t.Errorf("%s: the script does not start with the finder", name)
			}
			if strings.Contains(stub.script, key) {
				t.Errorf("%s: the key %q is in the script text", name, key)
			}
			var in map[string]any
			if err := json.Unmarshal([]byte(stub.stdin), &in); err != nil || in["user"] != key {
				t.Errorf("%s: stdin %q does not carry the key %q", name, stub.stdin, key)
			}
		}
	}
}

// The finder matches e-mail as given, then lower-cased; an abbreviation as
// given, then regardless of case; only people and admins; no key in the text.
func TestUserFinderScriptRules(t *testing.T) {
	for _, want := range []string{
		"key.include?('@')", "people.where(email: key)", "key.downcase", "name_abbreviation: key",
		"LOWER(name_abbreviation) = ?", "type: %w[Person Admin]", "unless found.size == 1",
	} {
		if !strings.Contains(userFinderScript, want) {
			t.Errorf("the finder lacks %q", want)
		}
	}
}

func TestFindUserAnswers(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub

	stub.install(`{"found":[` + janeJSON + `]}`)
	ref, err := FindUser("inst1", "jd")
	if err != nil || ref.Email != "jane@example.org" || ref.ID != 7 {
		t.Fatalf("one match: %+v, %v", ref, err)
	}
	if got := ref.String(); got != "Jane Doe <jane@example.org> (JD)" {
		t.Errorf("String() = %q", got)
	}

	stub.install(`{"found":[]}`)
	_, err = FindUser("inst1", "nobody")
	var nf *UserNotFoundError
	if !errors.Is(err, ErrUserNotFound) || !errors.As(err, &nf) || !strings.Contains(err.Error(), `"nobody"`) {
		t.Errorf("no match: %v", err)
	}

	stub.install(`{"found":[` + janeJSON + `,` + janeTwoJS + `]}`)
	_, err = FindUser("inst1", "jd")
	if amb, ok := errors.AsType[*AmbiguousUserError](err); !ok || len(amb.Matches) != 2 {
		t.Fatalf("several: %v", err)
	}
	for _, want := range []string{"jane@example.org", "jd@example.com", "Jane Doe", "John Doe", "(JD)", "(jd)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal does not list %q: %v", want, err)
		}
	}

	stub.install("not json")
	if _, err = FindUser("inst1", "jd"); err == nil || errors.Is(err, ErrUserNotFound) {
		t.Errorf("garbage: %v", err)
	}

	core.ExecCommandDir = userRemainingTestStubError("boom")
	if _, err = FindUser("inst1", "jd"); err == nil {
		t.Errorf("exec error must propagate")
	}
}

// A refused lookup stops every action; none of them goes on.
func TestActionsStopWhenNoOneOrSeveralMatch(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub
	for _, reply := range []string{`{"found":[]}`, `{"found":[` + janeJSON + `,` + janeTwoJS + `]}`} {
		stub.install(reply)
		if _, err := UpdateUser("inst1", "x", map[string]any{"first_name": "A"}); err == nil {
			t.Errorf("update went on after %s", reply)
		}
		if _, _, err := UnlockUser("inst1", "x"); err == nil {
			t.Errorf("unlock went on after %s", reply)
		}
		if _, err := DeleteUser("inst1", "x"); err == nil {
			t.Errorf("delete went on after %s", reply)
		}
		if _, _, err := ResetTwoFactor("inst1", "x"); err == nil {
			t.Errorf("reset-2fa went on after %s", reply)
		}
		if _, err := GetUserDetails("inst1", "x"); err == nil {
			t.Errorf("describe went on after %s", reply)
		}
	}
}

func TestUpdateUser(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub

	stub.install(`{"found":[` + janeJSON + `],"result":"true"}`)
	ref, err := UpdateUser("inst1", "JD", map[string]any{"first_name": "Janet"})
	if err != nil || ref.Email != "jane@example.org" {
		t.Fatalf("success: %+v, %v", ref, err)
	}
	if !strings.Contains(stub.stdin, `"first_name":"Janet"`) {
		t.Errorf("the update is not in stdin: %s", stub.stdin)
	}

	// a new e-mail address takes effect at once, through the ELN's own
	// model (its checks still run), instead of waiting as unconfirmed
	stub.install(`{"found":[` + janeJSON + `],"result":"true"}`)
	if _, err := UpdateUser("inst1", "JD", map[string]any{"email": "janet@example.org"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stub.script, "skip_reconfirmation!") || !strings.Contains(stub.script, "respond_to?(:skip_reconfirmation!)") || !strings.Contains(stub.script, "user.update(") || !strings.Contains(stub.stdin, `"email":"janet@example.org"`) {
		t.Errorf("an e-mail change: script %s, stdin %s", stub.script, stub.stdin)
	}

	stub.install(`{"found":[` + janeJSON + `],"result":"ERROR: Name abbreviation is already in use."}`)
	if _, err := UpdateUser("inst1", "JD", map[string]any{"name_abbreviation": "XX"}); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Errorf("a refusal of the ELN must come back: %v", err)
	}

	core.ExecCommandDir = userRemainingTestStubError("boom")
	if _, err := UpdateUser("inst1", "JD", nil); err == nil {
		t.Errorf("exec error must propagate")
	}
}

func TestGetUserDetails(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub

	stub.install(`{"found":[` + janeJSON + `],"details":{"firstname":"Jane","lastname":"Doe","type":"Person","twofactor":"on"}}`)
	details, err := GetUserDetails("inst1", "jane@example.org")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"firstname": "Jane", "lastname": "Doe", "fullname": "Jane Doe",
		"email": "jane@example.org", "abbreviation": "JD", "type": "Person", "twofactor": "on",
	}
	for k, v := range want {
		if details[k] != v {
			t.Errorf("details[%q] = %q, want %q", k, details[k], v)
		}
	}
	if got := strings.Join(SortedKeys(details), ","); got != "abbreviation,email,firstname,fullname,lastname,twofactor,type" {
		t.Errorf("SortedKeys = %s", got)
	}

	core.ExecCommandDir = userRemainingTestStubError("boom")
	if _, err := GetUserDetails("inst1", "x"); err == nil {
		t.Errorf("exec error must propagate")
	}
}

func TestUnlockUser(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub

	stub.install(`{"found":[` + janeJSON + `],"result":"unlocked"}`)
	ref, was, err := UnlockUser("inst1", "JD")
	if err != nil || !was || ref.Email != "jane@example.org" {
		t.Errorf("locked: %+v %v %v", ref, was, err)
	}
	if stub.calls != 1 {
		t.Errorf("an unlock is one Rails call, got %d", stub.calls)
	}

	stub.install(`{"found":[` + janeJSON + `],"result":"already"}`)
	if _, was, err := UnlockUser("inst1", "JD"); err != nil || was {
		t.Errorf("unlocked already: %v %v", was, err)
	}

	core.ExecCommandDir = userRemainingTestStubError("boom")
	if _, _, err := UnlockUser("inst1", "JD"); err == nil {
		t.Errorf("exec error must propagate")
	}
}

func TestDeleteUser(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub

	stub.install(`{"found":[` + janeJSON + `],"result":"@deleted"}`)
	ref, err := DeleteUser("inst1", "jd")
	if err != nil || ref.Email != "jane@example.org" {
		t.Errorf("deleted: %+v %v", ref, err)
	}

	stub.install(`{"found":[` + janeJSON + `],"result":"ERROR: cannot be deleted while the sole admin of: Lab"}`)
	if _, err := DeleteUser("inst1", "jd"); err == nil || !strings.Contains(err.Error(), "did not delete") {
		t.Errorf("a refusal of the ELN must come back: %v", err)
	}

	core.ExecCommandDir = userRemainingTestStubError("boom")
	if _, err := DeleteUser("inst1", "jd"); err == nil {
		t.Errorf("exec error must propagate")
	}
}

func TestUserKeyValidate(t *testing.T) {
	for key, ok := range map[string]bool{"jd": true, "JD": true, "a@example.org": true, "": false, "a@b": false, "o'brien@example.org": true, "jürgen@example.org": true, "a b@example.org": false, "@example.org": false, " ": false} {
		if err := UserKeyValidate(key); (err == nil) != ok {
			t.Errorf("UserKeyValidate(%q) = %v, want ok=%t", key, err, ok)
		}
	}
}

// The list and the lookups see the same users: people and admins, not groups.
func TestListScriptSkipsGroups(t *testing.T) {
	if !strings.Contains(listUsersScript, "type: %w[Person Admin]") || !strings.Contains(userFinderScript, "type: %w[Person Admin]") {
		t.Errorf("the list and the finder must both keep to people and admins")
	}
}

// The list carries each user's name, for the dashboard's search.
func TestListUsersCarriesTheName(t *testing.T) {
	stats, err := ParseUserStats(`[{"email":"a@example.org","abbr":"AB","name":"Ann Bell","current":null,"last":null,"has_space":false,"used":null,"allocated":null}]`, time.Now())
	if err != nil || len(stats) != 1 || stats[0].Name != "Ann Bell" {
		t.Errorf("%+v %v", stats, err)
	}
	if !strings.Contains(listUsersScript, "name: [u.first_name, u.last_name].join(' ')") {
		t.Errorf("the list script does not ask for the name")
	}
}

func TestResetTwoFactor(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub

	stub.install(`{"found":[` + janeJSON + `],"result":"reset"}`)
	ref, was, err := ResetTwoFactor("inst1", "JD")
	if err != nil || !was || ref.Email != "jane@example.org" {
		t.Errorf("on: %+v %v %v", ref, was, err)
	}
	if stub.calls != 1 {
		t.Errorf("a reset is one Rails call, got %d", stub.calls)
	}

	stub.install(`{"found":[` + janeJSON + `],"result":"off"}`)
	if _, was, err := ResetTwoFactor("inst1", "JD"); err != nil || was {
		t.Errorf("off already: %v %v", was, err)
	}

	stub.install(`{"found":[` + janeJSON + `],"result":"ERROR: boom"}`)
	if _, _, err := ResetTwoFactor("inst1", "JD"); err == nil {
		t.Errorf("a failed reset must be an error")
	}

	core.ExecCommandDir = userRemainingTestStubError("boom")
	if _, _, err := ResetTwoFactor("inst1", "JD"); err == nil {
		t.Errorf("exec error must propagate")
	}
}

// The Ruby command nils every column that holds the secret or the backup
// codes, writes them without validations, and never reads the secret (reading
// it raises when the ELN's key changed).
func TestResetTwoFactorScript(t *testing.T) {
	userRemainingTestSetup(t)
	var stub userStub
	stub.install(`{"found":[` + janeJSON + `],"result":"reset"}`)
	if _, _, err := ResetTwoFactor("inst1", "JD"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"user.update(", "otp_required_for_login: false", "otp_secret: nil",
		"otp_backup_codes: nil", "consumed_timestep: nil", "discard_undecryptable_otp_secret!", "errors.full_messages",
	} {
		if !strings.Contains(stub.script, want) {
			t.Errorf("the script lacks %q: %s", want, stub.script)
		}
	}
	// through the model and its checks, and nothing prints the secret
	for _, never := range []string{"update_columns", "user.otp_secret", "encrypted_otp"} {
		if strings.Contains(stub.script, never) {
			t.Errorf("the script has %q: %s", never, stub.script)
		}
	}
	if strings.Contains(stub.script, "otp_backup_codes.") || strings.Contains(stub.script, "user.otp_backup_codes") {
		t.Errorf("the script reads the backup codes: %s", stub.script)
	}
}

// Changing a user never writes an e-mail address to the log, at any level:
// not the user's, not the new one, not in a refusal or a failed lookup.
func TestUpdateUserKeepsEmailAddressesOutOfTheLog(t *testing.T) {
	userRemainingTestSetup(t)
	buf, _ := coretest.CaptureLog(t)
	var stub userStub
	updates := map[string]any{"email": "janet@example.org", "first_name": "Janet"}

	stub.install(`{"found":[` + janeJSON + `],"result":"true"}`)
	if _, err := UpdateUser("inst1", "jane@example.org", updates); err != nil {
		t.Fatal(err)
	}
	stub.install(`{"found":[` + janeJSON + `],"result":"ERROR: Email has already been taken"}`)
	if _, err := UpdateUser("inst1", "jane@example.org", updates); err == nil {
		t.Fatal("a refusal was taken for success")
	}
	stub.install(`{"found":[],"result":"true"}`)
	if _, err := UpdateUser("inst1", "jane@example.org", updates); err == nil {
		t.Fatal("a missing user was taken for success")
	}
	stub.install(`{"found":[` + janeJSON + `,` + janeJSON + `],"result":"true"}`)
	_, _ = UpdateUser("inst1", "jane@example.org", updates)

	if log := buf.String(); strings.Contains(log, "@example.org") {
		t.Errorf("an e-mail address is in the log:\n%s", log)
	}
}

// Nor do unlocking, a reset of the two-factor sign-in and deleting write a
// name or an e-mail address to the log.
func TestUserActionsKeepNamesOutOfTheLog(t *testing.T) {
	userRemainingTestSetup(t)
	buf, _ := coretest.CaptureLog(t)
	var stub userStub
	for _, result := range []string{"unlocked", "already", "reset", "off", "@deleted", "ERROR: jane@example.org is locked"} {
		stub.install(`{"found":[` + janeJSON + `],"result":"` + result + `"}`)
		_, _, _ = UnlockUser("inst1", "jane@example.org")
		_, _, _ = ResetTwoFactor("inst1", "jane@example.org")
		_, _ = DeleteUser("inst1", "jane@example.org")
	}
	stub.install(`{"found":[]}`)
	_, _, _ = UnlockUser("inst1", "jane@example.org")
	_, _, _ = ResetTwoFactor("inst1", "jane@example.org")
	_, _ = DeleteUser("inst1", "jane@example.org")
	log := buf.String()
	if strings.Contains(log, "jane@") || strings.Contains(log, "Jane") || !strings.Contains(log, "JD") {
		t.Errorf("the log:\n%s", log)
	}
}
