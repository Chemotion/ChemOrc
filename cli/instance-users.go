package cli

import (
	"fmt"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

func updateUserInteraction(givenName, email string, firstname *string, lastname *string, abbreviation *string, password *string) error {
	details, err := engine.GetUserDetails(givenName, email)
	if err != nil {
		return err
	}
	ask := func(field, current string, target *string) error {
		if *target != "" {
			return nil
		}
		change, err := prompter.Confirm("Do you wish to change the "+field+" for the user (current value is: "+current+")", false)
		if err != nil {
			return err
		}
		if change {
			if *target, err = prompter.String("Please enter new value of "+field+" for the user", nameValidate); err != nil {
				return err
			}
		}
		return nil
	}
	if err := ask("firstname", details["firstname"], firstname); err != nil {
		return err
	}
	if err := ask("lastname", details["lastname"], lastname); err != nil {
		return err
	}
	if err := ask("abbreviation", details["abbreviation"], abbreviation); err != nil {
		return err
	}
	if *password == "" {
		change, err := prompter.Confirm("Do you wish to change the password for the user", false)
		if err != nil {
			return err
		}
		if change {
			if *password, err = prompter.Password(""); err != nil {
				return err
			}
		}
	}
	return nil
}

// userActions are the subcommands of `instance users`, in menu order.
var userActions = []string{"list", "describe", "create", "update", "unlock", "reset-2fa", "delete"}

var userInstanceRootCmd = &cobra.Command{
	Use:   "users",
	Args:  cobra.NoArgs,
	Short: "Manage users such as create, update and delete users and unlock them for " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if status, up := engine.InstanceUpStatus(core.CurrentInstance); !up {
			return toError("cannot perform user operations on %s: instance is %s (must be Up)", core.CurrentInstance, status)
		}
		return runMenu(cmd, subItems(cmd, userActions...), "Choose a user operation:")
	},
}

// newUserActionCmd builds the subcommand for one user action; all of them
// share runUserAction and the flags the single `user` command had.
func newUserActionCmd(action, short string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   action,
		Args:  cobra.NoArgs,
		Short: short,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runUserAction(cmd, action)
		},
	}
	if action == "reset-2fa" {
		cmd.Long = "Switch off the two-factor sign-in of a user who lost the phone. The user signs in with the password only, and can turn two-factor sign-in on again in the profile.\n\n" +
			"First make sure the request really comes from that person: call them, or see them.\n\n" +
			"The password does not change, and neither do API tokens or open sessions. If the phone was stolen rather than lost, change the password as well (`instance users update`)."
	}
	if action == "create" {
		cmd.Flags().String("email", "", "email address of the new user")
	} else {
		cmd.Flags().String("email", "", "email address of the user (the same as --user, which also takes the abbreviation)")
	}
	if action != "list" && action != "create" {
		cmd.Flags().String("user", "", "email address or abbreviation of the user")
	}
	if action == "create" || action == "update" {
		cmd.Flags().String("firstname", "", "(updated) firstname of the new (existing) user")
		cmd.Flags().String("lastname", "", "(updated) lastname of the new (existing) user")
		cmd.Flags().String("password", "<random string>", "new password for the user; give it as --password=my_password; a bare --password generates one and shows it (refused in quiet mode)")
		cmd.Flags().Lookup("password").NoOptDefVal = "<random string>"
		cmd.Flags().String("abbreviation", "", "new/updated abbreviation for the user (with `update` the new one; the user is named by --user)")
	}
	if action == "create" {
		cmd.Flags().Bool("admin", false, "make the new user an Admin (default: a Person; asked when prompting)")
	}
	if action == "list" {
		cmd.Flags().Int("inactive", 0, "only users who did not sign in for at least this many days (users who never signed in count)")
	}
	return cmd
}

var userActionCmds = []*cobra.Command{
	newUserActionCmd("list", "List the users of an instance with days since their last sign-in and their disk space"),
	newUserActionCmd("describe", "Show the details of a user"),
	newUserActionCmd("create", "Create a user"),
	newUserActionCmd("update", "Update a user's name, abbreviation or password"),
	newUserActionCmd("unlock", "Unlock a locked user"),
	newUserActionCmd("reset-2fa", "Switch off a user's two-factor sign-in, for a user who lost the phone"),
	newUserActionCmd("delete", "Delete a user"),
}

// runUserAction is the handler of every user subcommand.
func runUserAction(cmd *cobra.Command, selected string) error {
	{
		if status, up := engine.InstanceUpStatus(core.CurrentInstance); !up {
			return toError("cannot perform user operations on %s: instance is %s (must be Up)", core.CurrentInstance, status)
		}
		firstname, lastname, email, password, abbreviation, typeOfUser := "", "", "", "", "", "Person"
		// userKey names an existing user: --user, or --email as before
		userKey := ""
		passwordFlagUsed, passwordFlagValueProvided := false, false

		createOrUpdate := []string{"create", "update"}
		allButList := []string{"create", "update", "describe", "delete", "unlock", "reset-2fa"}
		listOnly := []string{"list"}

		// firstname, lastname, abbreviation and password are flags of create
		// and update only; email is not one of list's.
		validations := []struct {
			flag               string
			uselessOn, applyOn []string
			target             *string
			validate           func(string) error
			errFmt             string
		}{
			{"firstname", nil, createOrUpdate, &firstname, nameValidate, "firstname is invalid: %w"},
			{"lastname", nil, createOrUpdate, &lastname, nameValidate, "lastname is invalid: %w"},
			{"email", listOnly, allButList, &email, emailValidate, "invalid email address: %w"},
			{"abbreviation", nil, createOrUpdate, &abbreviation, nameValidate, "abbreviation is invalid: %w"},
		}
		for _, v := range validations {
			if !flagChanged(cmd, v.flag) {
				continue
			}
			if core.ElementInSlice(selected, &v.uselessOn) != -1 {
				core.ZBoth.Warn().Err(toError("useless flag")).Msgf("The flag --%s is useless when used with `%s`", v.flag, selected)
				continue
			}
			if core.ElementInSlice(selected, &v.applyOn) != -1 {
				*v.target = flagVal(cmd, v.flag)
				if err := v.validate(*v.target); err != nil {
					return toError(v.errFmt, err)
				}
			}
		}

		if flagChanged(cmd, "user") {
			userKey = strings.TrimSpace(flagVal(cmd, "user"))
			if err := engine.UserKeyValidate(userKey); err != nil {
				return toError("invalid --user: %w", err)
			}
			if email != "" {
				return toError("give the user with --user or with --email, not both")
			}
		}
		if selected != "create" && userKey == "" {
			userKey = email
		}

		if flagChanged(cmd, "password") {
			switch selected {
			case "create", "update":
				passwordFlagUsed = true
				password = flagVal(cmd, "password")
				if password == "<random string>" {
					// Quiet mode prints nothing, so nobody could learn a
					// generated password (and it never goes to the log).
					if quietMode() {
						return toError("quiet mode can't show a generated password: pass --password=<value>")
					}
					password = core.GetNewPassword()
					passwordFlagValueProvided = false
				} else {
					passwordFlagValueProvided = true
				}
				if err := passwordValidate(password); err != nil {
					return toError("password is invalid: %w", err)
				}
			}
		}

		switch selected {
		case "list":
			inactive, _ := cmd.Flags().GetInt("inactive")
			if inactive < 0 {
				return toError("--inactive must be 0 or more days, got %d", inactive)
			}
			if core.DryRun() {
				dryRunUserAction("list the users of")
				break
			}
			users, err := engine.ListUsers(core.CurrentInstance, inactive)
			if err != nil {
				return err
			}
			if len(users) == 0 {
				core.ZBoth.Warn().Err(toError("no users found")).Msgf("No users were gathered from the instance %s.", core.CurrentInstance)
				break
			}
			// The table goes to the terminal only: emails are personal data
			// and stay out of the log at info (the count is logged by engine).
			consolef("%s", formatUserTable(users))
		case "unlock":
			var err error
			if userKey, err = promptString(userKey, "--user", "Please enter email address or abbreviation of the user you wish to unlock", engine.UserKeyValidate); err != nil {
				return err
			}
			if core.DryRun() {
				dryRunUserAction("unlock a user of")
				break
			}
			if _, _, err := engine.UnlockUser(core.CurrentInstance, userKey); err != nil {
				return err
			}
		case "reset-2fa":
			var err error
			if userKey, err = promptString(userKey, "--user", "Please enter email address or abbreviation of the user whose two-factor sign-in you wish to reset", engine.UserKeyValidate); err != nil {
				return err
			}
			if core.DryRun() {
				dryRunUserAction("reset the two-factor sign-in of a user of")
				break
			}
			ref, err := engine.FindUser(core.CurrentInstance, userKey)
			if err != nil {
				return err
			}
			// who is reset is shown by name, address and abbreviation, not as typed
			if !quietMode() {
				sure, err := prompter.Confirm(toSprintf("Switch off two-factor sign-in of %s on %s? First make sure the request really comes from that person (call them, or see them).", ref, core.CurrentInstance), false)
				if err != nil {
					return err
				}
				if !sure {
					core.LogInfo("Nothing was reset.")
					break
				}
			}
			if _, _, err := engine.ResetTwoFactor(core.CurrentInstance, ref.Email); err != nil {
				return toError("failed to reset two-factor sign-in: %w", err)
			}
		case "create":
			var err error
			if core.ToBool(flagVal(cmd, "admin")) {
				typeOfUser = "Admin"
			}
			if email == "" && !quietMode() {
				if email, err = prompter.String("Please enter email address of the user you wish to create", emailValidate); err != nil {
					return err
				}
				if typeOfUser != "Admin" {
					admin, err := prompter.Confirm("Is this user an Admin?", false)
					if err != nil {
						return err
					}
					if admin {
						typeOfUser = "Admin"
					}
				}
			}
			core.ZLog.Debug().Str("type", typeOfUser).Msg("User type for the new user")
			if email == "" {
				return toError("--email is required in quiet mode")
			}
			if core.DryRun() {
				dryRunUserAction("create a user in")
				break
			}
			if engine.UserExists(core.CurrentInstance, email) {
				return toError("a user with email %s already exists in instance %s", email, core.CurrentInstance)
			}
			if firstname, err = promptString(firstname, "--firstname", "Please enter first name for the user", nameValidate); err != nil {
				return err
			}
			if lastname, err = promptString(lastname, "--lastname", "Please enter last name for the user", nameValidate); err != nil {
				return err
			}
			if abbreviation, err = promptString(abbreviation, "--abbreviation", "Please enter abbreviation name for the user", nameValidate); err != nil {
				return err
			}
			if passwordFlagUsed {
				if !passwordFlagValueProvided {
					consolef("Setting password for %s. Please take note - this will not be stored in logs. Password is:\n%s\n", email, password)
				}
			} else if !quietMode() {
				if password, err = prompter.Password(""); err != nil {
					return err
				}
			} else {
				// Quiet mode can't prompt; an empty password would go to
				// the ELN, which rejects it only after the fact.
				return toError("--password is required in quiet mode: give one with --password='...', or --password=<value>")
			}
			if err := engine.CreateUser(core.CurrentInstance, email, firstname, lastname, typeOfUser, abbreviation, password); err != nil {
				return toError("failed to create user: %w", err)
			}
		case "describe":
			var err error
			if userKey, err = promptString(userKey, "--user", "Please enter email address or abbreviation of the user you wish to describe", engine.UserKeyValidate); err != nil {
				return err
			}
			if core.DryRun() {
				dryRunUserAction("show the details of a user of")
				break
			}
			details, err := engine.GetUserDetails(core.CurrentInstance, userKey)
			if err != nil {
				return err
			}
			consoleln("The user has following details: ")
			for _, k := range engine.SortedKeys(details) {
				consolef("%s: %s\n", k, details[k])
			}
		case "update":
			var err error
			if userKey, err = promptString(userKey, "--user", "Please enter email address or abbreviation of the user you wish to update", engine.UserKeyValidate); err != nil {
				return err
			}
			if quietMode() && firstname == "" && lastname == "" && abbreviation == "" && !passwordFlagUsed {
				return toError("in quiet mode `update` needs --user and at least one of --firstname, --lastname, --abbreviation, --password")
			}
			if core.DryRun() {
				dryRunUserAction("update a user of")
				break
			}
			// the user is found once; the changes go by the email address, as
			// an abbreviation change would lose the key typed
			ref, err := engine.FindUser(core.CurrentInstance, userKey)
			if err != nil {
				return err
			}
			email = ref.Email
			if !quietMode() && firstname == "" && lastname == "" && abbreviation == "" && password == "" {
				if err := updateUserInteraction(core.CurrentInstance, email, &firstname, &lastname, &abbreviation, &password); err != nil {
					return err
				}
			}
			if firstname != "" {
				if _, err := engine.UpdateUser(core.CurrentInstance, email, map[string]any{"first_name": firstname}); err != nil {
					return toError("failed to change user's firstname: %w", err)
				}
				core.ZBoth.Info().Msgf("Firstname changed successfully.")
			}
			if lastname != "" {
				if _, err := engine.UpdateUser(core.CurrentInstance, email, map[string]any{"last_name": lastname}); err != nil {
					return toError("failed to change user's lastname: %w", err)
				}
				core.ZBoth.Info().Msgf("Lastname changed successfully.")
			}
			if abbreviation != "" {
				if _, err := engine.UpdateUser(core.CurrentInstance, email, map[string]any{"name_abbreviation": abbreviation}); err != nil {
					return toError("failed to change user's abbreviation (ensure all conditions are met): %w", err)
				}
				core.ZBoth.Info().Msgf("Abbreviation changed successfully.")
			}
			if password != "" {
				if _, err := engine.UpdateUser(core.CurrentInstance, email, map[string]any{"password": password}); err != nil {
					return toError("failed to change user's password (ensure all conditions are met): %w", err)
				}
				if passwordFlagUsed && !passwordFlagValueProvided {
					consolef("Setting password as for %s. Please take note - this will not be stored in logs. Password is:\n%s\n", email, password)
				}
				core.ZBoth.Info().Msgf("Password changed successfully.")
			}
		case "delete":
			var err error
			if userKey, err = promptString(userKey, "--user", "Please enter email address or abbreviation of the user you wish to delete", engine.UserKeyValidate); err != nil {
				return err
			}
			if core.DryRun() {
				dryRunUserAction("delete a user of")
				break
			}
			ref, err := engine.FindUser(core.CurrentInstance, userKey)
			if err != nil {
				return err
			}
			// who is deleted is shown by name, address and abbreviation, not as typed
			if !quietMode() {
				sure, err := prompter.Confirm(toSprintf("Delete the user %s of %s?", ref, core.CurrentInstance), false)
				if err != nil {
					return err
				}
				if !sure {
					core.LogInfo("Nothing was deleted.")
					break
				}
			}
			if _, err := engine.DeleteUser(core.CurrentInstance, ref.Email); err != nil {
				return toError("failed to delete user: %w", err)
			}
		}
		return nil
	}
}

// dryRunUserAction says what a user command would do: the users live in the
// instance's database, which a dry run does not ask. The address stays out of
// the message, as it does from the log elsewhere.
func dryRunUserAction(what string) {
	core.LogInfo("[DRY-RUN] Would %s %s.", what, core.CurrentInstance)
}

func init() {
	userInstanceRootCmd.AddCommand(userActionCmds...)
}

// formatUserTable lays the user statistics out as an aligned table.
func formatUserTable(users []engine.UserStat) string {
	var b strings.Builder
	w := tabwriter.NewWriter(&b, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "EMAIL\tABBREVIATION\tDAYS SINCE LOGIN\tUSED SPACE\tALLOCATED SPACE")
	for _, u := range users {
		days := core.UserNeverSignedIn
		if u.DaysSinceLogin != nil {
			days = strconv.Itoa(*u.DaysSinceLogin)
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", u.Email, u.Abbreviation, days, u.UsedSpace, u.AllocatedSpace)
	}
	w.Flush()
	return b.String()
}
