package cli

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

// Quiet mode prints nothing, so it cannot show a generated password: a bare
// --password is refused with a hint to pass --password=<value>, and nothing
// is printed or created. Interactive mode still shows it
// (TestManageUserPasswordSentinelVsExplicit).
func TestManageUserQuietModeRefusesGeneratedPassword(t *testing.T) {
	for _, sub := range []string{"create", "update"} {
		t.Run(sub, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			testRunningState = true

			var err error
			output := captureOutput(func() {
				rootCmd.SetArgs([]string{"--quiet", "instance", "users", sub, "--email", "gen@example.com", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab", "--password"})
				err = rootCmd.Execute()
			})
			if err == nil {
				t.Fatalf("expected quiet-mode `users %s` with a bare --password to fail", sub)
			}
			if !strings.Contains(err.Error(), "--password=<value>") {
				t.Errorf("the error should tell the caller to pass --password=<value>, got: %v", err)
			}
			if strings.Contains(output, "Password is") || strings.Contains(output, "Setting password") {
				t.Errorf("quiet mode printed %q", output)
			}
		})
	}
}

// TestManageUserQuietModeMissingEmailOnCreate covers the quiet-mode error
// path for `manage user create` with no --email (non-quiet, all-flags-given invocations are
// TestUserCommands in root_test.go).
func TestManageUserQuietModeMissingEmailOnCreate(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true

	rootCmd.SetArgs([]string{"--quiet", "instance", "users", "create", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for `manage user create` with no --email in quiet mode")
	} else if !strings.Contains(err.Error(), "--email is required in quiet mode") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestManageUserQuietModeUpdateNoFieldsGiven covers the quiet-mode error
// path for `manage user update` with --email but no field to actually
// change.
func TestManageUserQuietModeUpdateNoFieldsGiven(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true

	rootCmd.SetArgs([]string{"--quiet", "instance", "users", "update", "--email", "test@example.com"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected an error for quiet-mode `update` with no fields to change")
	} else if !strings.Contains(err.Error(), "needs --user and at least one of") {
		t.Errorf("unexpected error: %v", err)
	}
}

// TestManageUserPasswordSentinelVsExplicit covers --password's NoOptDefVal
// sentinel behavior (cli/instance-users.go): a bare `--password` flag (no
// value) generates and PRINTS a random password (since the caller never
// supplied one, it must be shown at least once); an explicit
// `--password=value` must NOT print it back (it's already known to the
// caller). Neither path was tested before this.
func TestManageUserPasswordSentinelVsExplicit(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true

	// Bare --password (NoOptDefVal kicks in => sentinel "<random string>"):
	// the generated password must be printed since nobody else knows it.
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "create", "--email", "sentinel@example.com", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab", "--password"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("user create with bare --password failed: %v", err)
		}
	})
	if !strings.Contains(output, "Setting password for sentinel@example.com") || !strings.Contains(output, "Password is:") {
		t.Errorf("expected the generated password to be printed, got: %s", output)
	}
	// ... and it is a 256-bit one (GetNewPassword), not two uuid groups (64 bits)
	if _, after, _ := strings.Cut(output, "Password is:\n"); len(strings.Fields(after)) == 0 || len(strings.Fields(after)[0]) != len(core.GetNewPassword()) {
		t.Errorf("generated password is not a GetNewPassword() one: %q", after)
	}
	resetCommandFlagsRecursively(rootCmd)

	// Explicit --password=value (the `=` form is required for a flag with
	// NoOptDefVal — a space-separated `--password value` is parsed as a
	// bare --password plus a positional arg instead): must NOT be echoed
	// back, since the caller already knows the value they gave.
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "create", "--email", "explicit@example.com", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab", "--password=my-explicit-secret"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("user create with explicit --password failed: %v", err)
		}
	})
	if strings.Contains(output, "Setting password for explicit@example.com") {
		t.Errorf("did not expect an explicitly-provided password to be echoed back, got: %s", output)
	}
}

// Quiet mode can't prompt for a password; creating a user without
// --password must refuse up front. Sending an empty password to
// the ELN would get the user rejected only after the fact.
func TestManageUserQuietModeCreateRequiresPassword(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true

	rootCmd.SetArgs([]string{"--quiet", "instance", "users", "create", "--email", "nopw@example.com", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab"})
	if err := rootCmd.Execute(); err == nil {
		t.Errorf("expected quiet-mode `manage user create` without --password to fail")
	} else if !strings.Contains(err.Error(), "--password is required in quiet mode") {
		t.Errorf("unexpected error: %v", err)
	}
}

// Changing several details of a user is one update in the ELN, so a refusal
// leaves the user as it was.
func TestUserUpdateIsOneCall(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true
	testUserExists = true

	inner := core.ExecCommandDir
	var updates []string
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		var body []byte
		if stdin != nil {
			body, _ = io.ReadAll(stdin)
		}
		if strings.Contains(strings.Join(args, " "), "user.update(") {
			updates = append(updates, string(body))
		}
		return inner(dir, strings.NewReader(string(body)), name, args...)
	}
	rootCmd.SetArgs([]string{"instance", "users", "update", "--email", "test@example.com", "--new-email", "new@example.com", "--firstname", "Fn", "--lastname", "Ln"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatal(err)
	}
	if len(updates) != 1 {
		t.Fatalf("%d updates, want one: %v", len(updates), updates)
	}
	for _, want := range []string{`"email":"new@example.com"`, `"first_name":"Fn"`, `"last_name":"Ln"`} {
		if !strings.Contains(updates[0], want) {
			t.Errorf("the update lacks %s: %s", want, updates[0])
		}
	}
}

// The console may repeat the address that was typed, the log may not.
func TestUserFailureKeepsTheAddressOutOfTheLog(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	origLog := core.ZLog
	defer func() { core.ZLog = origLog }()
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	var logged bytes.Buffer
	console := captureOutput(func() {
		core.ZLog = zerolog.New(&logged)
		logCommandFailure(userActionCmds[2], errors.New("a user with email jane@example.org already exists in instance lab"))
	})
	if !strings.Contains(console, "jane@example.org") {
		t.Errorf("the console does not name the address: %s", console)
	}
	if text := logged.String(); strings.Contains(text, "jane") || !strings.Contains(text, "already exists in instance lab") || !strings.Contains(text, `"ref"`) {
		t.Errorf("log line: %s", text)
	}
}

func TestUserCommands(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	testRunningState = true // Simulate running instance

	// user list
	outList := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "list"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList, "test@example.com") {
		t.Errorf("user list failed, output: %s", outList)
	}

	// user create
	outCreate := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "create", "--email", "test@example.com", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outCreate, "User created successfully") {
		t.Errorf("user create failed, output: %s", outCreate)
	}

	// user describe
	outDescribe := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "describe", "--email", "test@example.com"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outDescribe, "firstname") && !strings.Contains(outDescribe, "lastname") {
		t.Errorf("user describe failed, output: %s", outDescribe)
	}

	// user update
	outUpdate := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "update", "--email", "test@example.com", "--firstname", "newname"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outUpdate, "Firstname changed successfully") {
		t.Errorf("user update failed, output: %s", outUpdate)
	}

	// user unlock
	outUnlock := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "unlock", "--email", "test@example.com"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outUnlock, "unlocked successfully") && !strings.Contains(outUnlock, "unlocked state") {
		t.Errorf("user unlock failed, output: %s", outUnlock)
	}

	// user delete
	outDelete := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "delete", "--email", "test@example.com"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outDelete, "deleted successfully") {
		t.Errorf("user delete failed, output: %s", outDelete)
	}
}
