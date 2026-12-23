package engine

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
)

// AdminAccount is what replaces the admin account every new ELN comes with
// (core.ELNDefaultAdminEmail, a publicly known password): given when the
// instance is created, it is applied once the instance has started and the
// ELN answers (SetUpAdminAccount). The password is a secret: it is kept in
// memory only, never written to chem_orc.yml, the log, the history or an
// operation record. The account keeps the ELN's own abbreviation for it
// (core.ELNDefaultAdminAbbreviation), by which developers know it.
type AdminAccount struct {
	Email     string
	Firstname string
	Lastname  string
	Password  string
}

// Trimmed is the account with the spaces around its fields taken off (not
// around the password, whose spaces count).
func (a AdminAccount) Trimmed() AdminAccount {
	return AdminAccount{
		Email:     strings.TrimSpace(a.Email),
		Firstname: strings.TrimSpace(a.Firstname),
		Lastname:  strings.TrimSpace(a.Lastname),
		Password:  a.Password,
	}
}

// Validate says what is wrong with the account, field by field, as the
// Users page's "Secure the admin account" card checks it: a valid e-mail
// address other than the default one, a first and last name,
// and a password. The ELN's own
// checks (a taken address, a short password) run when it is applied.
func (a AdminAccount) Validate() error {
	if err := core.EmailValidate(a.Email); err != nil {
		return core.ToError("the admin's e-mail address: %w", err)
	}
	if strings.EqualFold(a.Email, core.ELNDefaultAdminEmail) {
		return core.ToError("the admin's e-mail address must not be the default one (%s)", core.ELNDefaultAdminEmail)
	}
	for _, f := range []struct{ label, value string }{
		{"first name", a.Firstname}, {"last name", a.Lastname},
	} {
		if err := core.NameValidate(f.value); err != nil {
			return core.ToError("the admin's %s: %w", f.label, err)
		}
	}
	if err := core.PasswordValidate(a.Password); err != nil {
		return core.ToError("the admin's password: %w", err)
	}
	return nil
}

// SetUpAdminAccount replaces the default admin account of a running
// instance with the account given: the same user update as `instance users
// update --new-email ...` (the ELN's own model and checks, one update for
// every field). The instance must be up and its ELN answer.
func SetUpAdminAccount(givenName string, a AdminAccount) error {
	_, err := UpdateUser(givenName, core.ELNDefaultAdminEmail, map[string]any{
		"email":      a.Email,
		"first_name": a.Firstname,
		"last_name":  a.Lastname,
		"password":   a.Password,
	})
	if err != nil {
		core.LogDecision(givenName, "admin account").Str("choice", "failed").Err(WithoutEmails(err)).
			Msg("The admin account given at creation was not set up; the default admin account stays")
		return err
	}
	core.LogDecision(givenName, "admin account").Str("choice", "done").
		Msg("The default admin account is replaced by the one given at creation")
	return nil
}
