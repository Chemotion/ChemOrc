package engine

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

func goodAdminAccount() AdminAccount {
	return AdminAccount{Email: "boss@example.org", Firstname: "Ada", Lastname: "Boss", Password: "s3cret-Pass"}
}

// The admin account given at creation is checked as the Users page's card
// checks it: every field there, and not the default address.
func TestAdminAccountValidate(t *testing.T) {
	if err := goodAdminAccount().Validate(); err != nil {
		t.Fatalf("a good account refused: %v", err)
	}
	for name, change := range map[string]func(*AdminAccount){
		"bad e-mail":     func(a *AdminAccount) { a.Email = "not-an-address" },
		"default e-mail": func(a *AdminAccount) { a.Email = strings.ToUpper(core.ELNDefaultAdminEmail) },
		"no first name":  func(a *AdminAccount) { a.Firstname = "" },
		"no last name":   func(a *AdminAccount) { a.Lastname = "" },
		"no password":    func(a *AdminAccount) { a.Password = "" },
	} {
		a := goodAdminAccount()
		change(&a)
		if err := a.Validate(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAdminAccountTrimmedKeepsThePassword(t *testing.T) {
	a := AdminAccount{Email: " boss@example.org ", Firstname: " Ada", Lastname: "Boss ", Password: " pw "}.Trimmed()
	if a.Email != "boss@example.org" || a.Firstname != "Ada" || a.Lastname != "Boss" || a.Password != " pw " {
		t.Errorf("trimmed: %+v", a)
	}
}

// Setting up the admin account is one user update of the default admin,
// through the ELN's model; neither the password nor an e-mail address
// reaches the log.
func TestSetUpAdminAccountUpdatesTheDefaultAdmin(t *testing.T) {
	userRemainingTestSetup(t)
	buf, _ := coretest.CaptureLog(t)
	var stub userStub
	stub.install(`{"found":[` + janeJSON + `],"result":"true"}`)
	if err := SetUpAdminAccount("inst1", goodAdminAccount()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"user":"` + core.ELNDefaultAdminEmail + `"`, `"email":"boss@example.org"`, `"first_name":"Ada"`,
		`"last_name":"Boss"`, `"password":"s3cret-Pass"`,
	} {
		if !strings.Contains(stub.stdin, want) {
			t.Errorf("%s is not in the update: %s", want, stub.stdin)
		}
	}
	if strings.Contains(stub.stdin, "name_abbreviation") {
		t.Errorf("the abbreviation is changed too: %s", stub.stdin)
	}
	if !strings.Contains(stub.script, "user.update(") {
		t.Errorf("not the user update: %s", stub.script)
	}

	stub.install(`{"found":[` + janeJSON + `],"result":"ERROR: Email has already been taken"}`)
	if err := SetUpAdminAccount("inst1", goodAdminAccount()); err == nil {
		t.Error("a refusal of the ELN was taken for success")
	}
	log := buf.String()
	if strings.Contains(log, "s3cret-Pass") || strings.Contains(log, "@example.org") {
		t.Errorf("a secret or an address is in the log:\n%s", log)
	}
	if !strings.Contains(log, `"decision":"admin account"`) {
		t.Errorf("the decision is not logged:\n%s", log)
	}
}
