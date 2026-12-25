package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// The admin account a new instance gets instead of the default one
// (core.ELNDefaultAdminEmail, a publicly known password): given with the
// --admin-* flags or answered in the guided run, and set up once the
// instance has started and the ELN answers. The password comes from a file
// or the prompt, never from a flag value, and stays in this process only.
const (
	flagAdminEmail        = core.AdminEmailFlag
	flagAdminFirstName    = core.AdminFirstNameFlag
	flagAdminLastName     = core.AdminLastNameFlag
	flagAdminPasswordFile = "admin-password-file"
)

// The questions for the admin's name, whose answers are not logged.
const (
	adminFirstNamePrompt = "First name of the admin"
	adminLastNamePrompt  = "Last name of the admin"
)

// adminFlags are the flags of the admin account, the password file last.
var adminFlags = []string{flagAdminEmail, flagAdminFirstName, flagAdminLastName, flagAdminPasswordFile}

func addAdminFlags(cmd *cobra.Command) {
	cmd.Flags().String(flagAdminEmail, "", "E-mail address of the ELN's admin account, set up instead of the default one once the instance has started (with the other --admin-* flags)")
	cmd.Flags().String(flagAdminFirstName, "", "First name of the ELN's admin account")
	cmd.Flags().String(flagAdminLastName, "", "Last name of the ELN's admin account")
	cmd.Flags().String(flagAdminPasswordFile, "", "File whose first line is the password of the ELN's admin account (asked for when left out, except in quiet mode)")
}

// adminEmailValidate accepts an e-mail address other than the default one.
func adminEmailValidate(input string) error {
	if err := emailValidate(input); err != nil {
		return err
	}
	if strings.EqualFold(strings.TrimSpace(input), core.ELNDefaultAdminEmail) {
		return toError("that is the default admin's address; choose your own")
	}
	return nil
}

// freshAdmin gathers the admin account of a new instance: from the flags
// when one is given (the others are then asked for, or refused missing in
// quiet mode), else in the guided run behind one question whose default
// is no. Only an instance that is started gets one: the account is set up
// on that start. nil means the default admin account stays.
func freshAdmin(cmd *cobra.Command, start bool) (*engine.AdminAccount, error) {
	given := false
	for _, f := range adminFlags {
		given = given || flagChanged(cmd, f)
	}
	if !given {
		if quietMode() || !start {
			return nil, nil
		}
		want, err := prompter.Confirm("Set up the ELN's admin account now, instead of the default one ("+core.ELNDefaultAdminEmail+" with a publicly known password)", false)
		if err != nil || !want {
			return nil, err
		}
	} else if !start {
		return nil, toError("the admin account is set up when the instance starts: leave out --no-start, or change the admin later with `instance users update`")
	}
	a := engine.AdminAccount{}
	for _, f := range []struct {
		flag, question string
		value          *string
		validate       func(string) error
	}{
		{flagAdminEmail, "E-mail address of the admin", &a.Email, adminEmailValidate},
		{flagAdminFirstName, adminFirstNamePrompt, &a.Firstname, nameValidate},
		{flagAdminLastName, adminLastNamePrompt, &a.Lastname, nameValidate},
	} {
		switch {
		case flagChanged(cmd, f.flag):
			*f.value = flagVal(cmd, f.flag)
		case quietMode():
			return nil, toError("in quiet mode the admin account needs every one of --%s", strings.Join(adminFlags, ", --"))
		default:
			answer, err := prompter.String(f.question, f.validate)
			if err != nil {
				return nil, err
			}
			*f.value = answer
		}
	}
	switch {
	case flagChanged(cmd, flagAdminPasswordFile):
		content, err := readSecretFile(cmd, flagAdminPasswordFile)
		if err != nil {
			return nil, err
		}
		first, _, _ := strings.Cut(content, "\n")
		if a.Password = strings.TrimRight(first, "\r\n"); a.Password == "" {
			return nil, toError("the file given with --%s is empty: its first line is the admin's password", flagAdminPasswordFile)
		}
	case quietMode():
		return nil, toError("in quiet mode the admin's password is read from --%s", flagAdminPasswordFile)
	default:
		password, err := prompter.Password("")
		if err != nil {
			return nil, err
		}
		a.Password = password
	}
	a = a.Trimmed()
	if err := a.Validate(); err != nil {
		return nil, err
	}
	core.LogDecision("", "admin account").Str("choice", "given").Msg("An admin account is given for the new instance: it replaces the default one once the instance has started")
	return &a, nil
}

// setUpAdminAccount replaces the default admin account of the instance,
// which has just started, with the one given; a failure is said with the
// way to finish it, and leaves the instance as it is.
var setUpAdminAccount = engine.SetUpAdminAccount

func setUpGivenAdmin(name string, a *engine.AdminAccount) {
	if a == nil {
		return
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would replace the default admin account of %s with the one given", name)
		return
	}
	if err := setUpAdminAccount(name, *a); err != nil {
		core.ZBoth.Warn().Err(engine.WithoutEmails(err)).Msgf("The admin account was not set up; the default one (%s) stays. Change it with `%s instance users update --user %s`.", core.ELNDefaultAdminEmail, core.CommandForCLI, core.ELNDefaultAdminEmail)
		return
	}
	core.ShowDone("The admin account is set up: sign in to the ELN with the e-mail address and password you gave.", "")
}
