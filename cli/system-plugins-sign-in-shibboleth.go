package cli

import (
	"os"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/Chemotion/chemOrc/engine/signin"
	"github.com/spf13/cobra"
)

// The commands of the guided Shibboleth setup. The titles and texts of the
// steps are the engine's (signin.ShibbolethSetup); here they are only printed.

var stateWords = map[string]string{signin.StepDone: "Done", signin.StepTodo: "To do", signin.StepWaiting: "Waiting", signin.StepProblem: "Problem"}

// The flags of the commands.
const (
	flagContact   = "contact"
	flagSave      = "save"
	flagRegState  = "state"
	flagLabel     = "label"
	flagUID       = "uid"
	flagEmail     = "email"
	flagFirstName = "first-name"
	flagLastName  = "last-name"
	flagOff       = "off"
	flagKeyBits   = "key-bits"
	flagElsewhere = "elsewhere"
	flagShow      = "show"
)

var shibbolethPath = []string{"system", "plugins", "sign-in", "shibboleth"}

// printChecklist prints the steps of the Apache and of each instance.
func printChecklist(guide signin.ShibbolethGuide) {
	printStep := func(number int, step signin.SetupStep) {
		consolef("  %d. [%s] %s\n       %s\n", number, stateWords[step.State], step.Title, step.Text)
	}
	consoleln("The Apache in front of the ELN")
	for i, step := range guide.Steps {
		printStep(i+1, step)
	}
	for _, inst := range guide.Instances {
		consolef("\nInstance %s (%s)\n", inst.Name, inst.Address)
		for i, step := range inst.Steps {
			printStep(len(guide.Steps)+i+1, step)
		}
	}
	if len(guide.Instances) == 0 {
		consoleln("\nNo instance has a public address yet. Give one a public address, such as https://eln.example.org (`instance settings address`).")
	}
}

// nextShibbolethItem is the first thing left to do: its menu entry, or false
// when all is done.
func nextShibbolethItem(guide signin.ShibbolethGuide) (menuItem, bool) {
	at := func(sub string, extra ...string) []string {
		return append(append(append([]string{}, shibbolethPath...), sub), extra...)
	}
	for _, step := range guide.Steps {
		if step.State == signin.StepDone {
			continue
		}
		switch step.Key {
		case "apache":
			if step.State == signin.StepTodo && guide.Apache != "" { // it is chosen, an address is missing
				return menuItem{"next: give an instance a public address", []string{"instance", "settings", "address"}}, true
			}
			if step.State == signin.StepProblem {
				return menuItem{"next: change the address to https", []string{"instance", "settings", "address"}}, true
			}
			return menuItem{"next: " + step.Title, at("apache")}, true
		case "install":
			return menuItem{"next: " + step.Title + " (show the commands)", at("apache", "--"+flagShow)}, true
		case "proxy":
			if core.Airgapped() { // nothing to do about it here
				return menuItem{}, false
			}
			if settings, ok := proxy.ReadProxySettings(); ok && settings.Shibboleth {
				return menuItem{"next: start the proxy", []string{"system", "plugins", "proxy", "start"}}, true
			}
			return menuItem{"next: " + step.Title, []string{"system", "plugins", "proxy", "configure", "--type", "apache"}}, true
		}
		return menuItem{"next: " + step.Title, at("idp")}, true
	}
	commands := map[string]string{"register": "register", "sign-in": "sign-in", "test": "check"}
	for _, inst := range guide.Instances {
		for _, step := range inst.Steps {
			if step.State != signin.StepDone && commands[step.Key] != "" {
				return menuItem{"next: " + step.Title + " (" + inst.Name + ")", at(commands[step.Key], "-i", inst.Name)}, true
			}
		}
	}
	return menuItem{}, false
}

var shibbolethCmd = &cobra.Command{
	Use:         "shibboleth",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Set up the Shibboleth sign-in step by step: the Apache, the IdP, the registration, the ELN's button, the test",
	Long: `Set up Shibboleth, so that users sign in to the ELN with their account at your institution. Registering with
the identity provider (IdP) takes days, so the setup is a checklist that shows where you are, from what is there.
First you choose the Apache the browsers reach: chemOrc's own one, or one of your institution. Then come the steps
to make it ready, and three for each instance (register, sign in, test).
Without a subcommand it shows the checklist and a menu whose first entry is the next thing to do.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if quietMode() {
			return toError("`%s` requires a subcommand in quiet mode; see --help", cmd.CommandPath())
		}
		guide, err := signin.ShibbolethSetup()
		if err != nil {
			return toError("could not read the state of the setup: %w", err)
		}
		printChecklist(guide)
		var items []menuItem
		if next, ok := nextShibbolethItem(guide); ok {
			items = append(items, next)
		}
		items = append(items, labeledSubItems(cmd,
			[2]string{"apache", "apache - choose the Apache the browsers reach, show its files"},
			[2]string{"idp", "idp - name your IdP"},
			[2]string{"register", "register - register the instance with the IdP"},
			[2]string{"sign-in", "sign-in - switch the ELN's button on or off"},
			[2]string{"app-id", "app-id - change the instance's applicationId"},
			[2]string{"check", "check - run the checks"},
		)...)
		return runMenu(cmd, items, "Select what to do:")
	},
}

var shibbolethStatusCmd = &cobra.Command{
	Use:         "status",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Show the checklist of the Shibboleth setup for all instances",
	RunE: func(_ *cobra.Command, _ []string) error {
		guide, err := signin.ShibbolethSetup()
		if err != nil {
			return toError("could not read the state of the setup: %w", err)
		}
		printChecklist(guide)
		return nil
	},
}

// printIdpReport prints what the IdP's metadata says.
func printIdpReport(r proxy.IdpReport) {
	consolef("The metadata describes %s\n  Entity ID:       %s\n  Sign-in address: %s\n", r.Name, r.EntityID, strings.Join(r.SignInAddresses, ", "))
	for _, c := range r.Certificates {
		consolef("  Certificate:     %s, valid until %s (%d days)\n", c.Name, c.Until.Format("2006-01-02"), c.DaysLeft)
	}
	for _, w := range r.Warnings {
		consolef("  Warning: %s\n", w)
	}
}

var shibbolethIdpCmd = &cobra.Command{
	Use:   "idp [address or file]",
	Args:  cobra.MaximumNArgs(1),
	Short: "Name your IdP: check its metadata, then use it",
	Long: `Check the metadata of your institution's IdP (an https address, or a file), print what it says, and after you
agree set the Apache up for this IdP. With chemOrc's own one this builds an image, takes some minutes and restarts
the proxy; a proxy of another type becomes an Apache. For an Apache of your institution it makes the files.
Quiet mode proceeds without asking. --` + flagContact + ` is the address the error pages name. --` + flagOff + ` takes
Shibboleth off the Apache again.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if flagOn(cmd, flagOff) {
			return shibbolethOff(cmd, args)
		}
		settings := core.ReadShibbolethSettings()
		source, err := resolvePositionalOrPrompt(args, 0, "Enter the address (https) or the file of the IdP's metadata:")
		if err != nil {
			return err
		}
		var content []byte
		var report proxy.IdpReport
		if info, errStat := os.Stat(source); errStat == nil && !info.IsDir() {
			if content, err = proxy.ReadIdpMetadataFile(source); err != nil {
				return err
			}
			report, err = proxy.CheckIdpMetadataContent(content)
		} else {
			report, err = proxy.CheckIdpMetadata(source)
		}
		if err != nil {
			return err
		}
		printIdpReport(report)
		var contact *string
		if flagChanged(cmd, flagContact) {
			v := flagVal(cmd, flagContact)
			contact = &v
		} else if !quietMode() {
			current := settings.Contact
			if !settings.Own() {
				stored, _ := proxy.ReadProxySettings()
				current = stored.ShibbolethContact
			}
			consoleln(proxy.ShibbolethContactHelp)
			v, errAsk := prompter.String("Enter the contact address for the error pages (empty for none):", proxy.ValidateShibbolethContact, current)
			if errAsk != nil {
				return errAsk
			}
			contact = &v
		}
		keyBits := 0
		if flagChanged(cmd, flagKeyBits) {
			if keyBits, err = cmd.Flags().GetInt(flagKeyBits); err != nil {
				return err
			}
		}
		if settings.Own() {
			consoleln("Using this IdP makes the files for your Apache. You put them in place yourself.")
		} else {
			consoleln("Using this IdP builds an image, takes some minutes and restarts the proxy.")
		}
		use, err := resolveConfirm("Use this IdP?", true)
		if err != nil || !use {
			return err
		}
		oldType, _, err := signin.EnableShibboleth(source, content, contact, keyBits)
		if err != nil {
			return toError("could not set the Apache up for this IdP: %w", err)
		}
		if settings.Own() {
			core.ShowDone("The files for your Apache and %s are ready.", "make the files for your Apache and %s", report.EntityID)
			return showOwnApache()
		}
		core.ShowDone("The proxy sends sign-ins to %s now.", "set the proxy up for the IdP %s", report.EntityID)
		return offerInstanceRestart(oldType, "apache")
	},
}

// shibbolethOff takes Shibboleth off the Apache.
func shibbolethOff(cmd *cobra.Command, args []string) error {
	if len(args) > 0 || flagChanged(cmd, flagContact) || flagChanged(cmd, flagKeyBits) {
		return toError("--%s takes nothing else", flagOff)
	}
	off, err := resolveConfirm("Take Shibboleth off? Nobody can sign in with it any more.", true)
	if err != nil || !off {
		return err
	}
	stillOn, err := signin.DisableShibboleth()
	if err != nil {
		return toError("could not take Shibboleth off: %w", err)
	}
	core.ShowDone("Shibboleth is off.", "take Shibboleth off")
	if len(stillOn) > 0 {
		core.ZBoth.Warn().Msgf("The ELN of %s still shows the button, which leads nowhere now. Switch it off: `%s %s sign-in --%s -i <name>`.", strings.Join(stillOn, ", "), core.CommandForCLI, strings.Join(shibbolethPath, " "), flagOff)
	}
	return nil
}

// shibbolethApaches are the choices, with what the question says.
var shibbolethApaches = [][2]string{
	{core.ShibbolethApacheChemOrc, "chemOrc's own one: it does everything by itself"},
	{core.ShibbolethApacheOwn, "one of your institution, without Shibboleth: chemOrc makes the files for it"},
	{core.ShibbolethApacheReady, "one of your institution that has Shibboleth already"},
}

var shibbolethApacheCmd = &cobra.Command{
	Use:   "apache [" + strings.Join(core.ShibbolethApaches, "|") + "]",
	Args:  cobra.MaximumNArgs(1),
	Short: "Choose the Apache the browsers reach, and show the files and commands for one of your institution",
	Long: `Choose the Apache in front of the ELN. Only Apache can do Shibboleth.
  ` + core.ShibbolethApacheChemOrc + `         chemOrc's own reverse proxy; it does everything by itself
  ` + core.ShibbolethApacheOwn + `             an Apache of your institution, without Shibboleth: chemOrc makes the files for it
  ` + core.ShibbolethApacheReady + `  an Apache of your institution that has Shibboleth already
chemOrc never changes an Apache of your institution: it writes the files into the folder ` + core.ShibbolethWord + ` and shows the
commands to put them in place. --` + flagElsewhere + ` says that this Apache runs on another machine or in a container; without
it the port of the ELN is open on this machine only. --` + flagShow + ` shows the files and commands again.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if flagOn(cmd, flagShow) {
			if len(args) > 0 || flagChanged(cmd, flagElsewhere) {
				return toError("--%s takes nothing else", flagShow)
			}
			return showOwnApache()
		}
		stored := core.ReadShibbolethSettings()
		apache, elsewhere := "", stored.Elsewhere
		if flagChanged(cmd, flagElsewhere) {
			elsewhere, _ = cmd.Flags().GetBool(flagElsewhere)
		}
		switch {
		case len(args) > 0:
			apache = args[0]
		case quietMode():
			return toError("name the Apache in quiet mode: %s", strings.Join(core.ShibbolethApaches, ", "))
		default:
			var options []string
			for _, a := range shibbolethApaches {
				options = append(options, a[0]+" - "+a[1])
			}
			choice, err := prompter.Select("Which Apache do the browsers reach?", currentFirst(options, stored.Apache+" - "))
			if err != nil {
				return err
			}
			apache, _, _ = strings.Cut(choice, " - ")
			if apache != core.ShibbolethApacheChemOrc && !flagChanged(cmd, flagElsewhere) {
				if elsewhere, err = prompter.Confirm("Does it run on another machine, or in a container?", stored.Elsewhere); err != nil {
					return err
				}
			}
		}
		if apache == core.ShibbolethApacheChemOrc && flagOn(cmd, flagElsewhere) {
			return toError("--%s is for an Apache of your institution, not for chemOrc's own", flagElsewhere)
		}
		restart, err := signin.ChooseShibbolethApache(apache, elsewhere)
		if err != nil {
			return toError("could not choose this Apache: %w", err)
		}
		core.ShowDone("The Apache of the Shibboleth sign-in is %s.", "choose the Apache %s", apache)
		if apache != core.ShibbolethApacheChemOrc {
			if elsewhere {
				core.ZBoth.Warn().Msg("Only that Apache may reach the port of the ELN: limit it in the firewall. Whoever else reaches the port can sign in as any user.")
			}
			if err := showOwnApache(); err != nil {
				return err
			}
		}
		for _, name := range restart {
			core.ZBoth.Info().Msgf("The port of %s opens differently after a restart.", name)
			if err := offerConfigRestart(name, true, true); err != nil {
				return err
			}
		}
		return nil
	},
}

// showOwnApache prints what to do with the files for an institution's
// Apache, and the files.
func showOwnApache() error {
	own, err := proxy.DescribeOwnApache(core.ReadShibbolethSettings())
	if err != nil {
		return toError("could not make the files: %w", err)
	}
	if len(own.Files) == 0 {
		consolef("There are no files for an own Apache yet. `%s %s status` says what is missing.\n", core.CommandForCLI, strings.Join(shibbolethPath, " "))
		return nil
	}
	for _, f := range own.Files {
		if f.Name == core.ShibbolethInstallFilename {
			consolef("\n%s\n", f.Text)
		}
	}
	consolef("The files are in %s:\n", own.Folder)
	for _, f := range own.Files {
		consolef("  %s\n", f.Name)
	}
	return nil
}

// currentShibbolethInstance is the setup of the chosen instance.
func currentShibbolethInstance(cmd *cobra.Command) (signin.ShibbolethInstance, signin.ShibbolethGuide, error) {
	name, err := targetInstance(cmd)
	if err != nil {
		return signin.ShibbolethInstance{}, signin.ShibbolethGuide{}, err
	}
	guide, err := signin.ShibbolethSetup()
	if err != nil {
		return signin.ShibbolethInstance{}, guide, toError("could not read the state of the setup: %w", err)
	}
	for _, inst := range guide.Instances {
		if inst.Name == name {
			return inst, guide, nil
		}
	}
	return signin.ShibbolethInstance{}, guide, toError("%s has no public address of its own: give it one first (`%s instance settings address`)", name, core.CommandForCLI)
}

var registerStates = map[string]string{"sent": core.ShibbolethSent, "confirmed": core.ShibbolethConfirmed, "none": ""}

var shibbolethRegisterCmd = &cobra.Command{
	Use:         "register",
	Annotations: traits(usesInstance),
	Args:        cobra.NoArgs,
	Short:       "Show what the IdP's people need for the registration, save the metadata file, note how far it is",
	Long: `Print the values the IdP's people need and the text of the e-mail to them. --` + flagSave + ` <file> writes the
metadata file to attach (it asks before it overwrites a file). --` + flagRegState + ` sent, confirmed or none notes how far the
registration is; interactively you are asked.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		inst, _, err := currentShibbolethInstance(cmd)
		if err != nil {
			return err
		}
		if inst.EntityID == "" { // only that Apache knows its names
			return toError("your Apache doesn't answer yet as the Shibboleth service provider of %s; `%s %s status` says what is missing", inst.Name, core.CommandForCLI, strings.Join(shibbolethPath, " "))
		}
		consolef("Register %s with the IdP.\n  Entity ID:        %s\n  ACS address:      %s\n  Metadata address: %s\n\nSubject: %s\n\n%s\n", inst.Name, inst.EntityID, inst.AnswersTo, inst.MetadataURL, inst.MailSubject, inst.MailBody)
		if file := flagVal(cmd, flagSave); file != "" {
			if err := saveSPMetadata(inst.Name, file); err != nil {
				return err
			}
		}
		state := flagVal(cmd, flagRegState)
		if flagChanged(cmd, flagRegState) {
			value, ok := registerStates[state]
			if !ok {
				return toError("--%s must be sent, confirmed or none", flagRegState)
			}
			return noteRegistration(inst.Name, value)
		}
		if quietMode() || flagChanged(cmd, flagSave) {
			return nil
		}
		choice, err := prompter.Select("What now?", []string{"nothing more", "I have sent it", "They confirmed it", "Start over (forget the registration)", "Save the metadata file"})
		if err != nil {
			return err
		}
		switch choice {
		case "I have sent it":
			return noteRegistration(inst.Name, core.ShibbolethSent)
		case "They confirmed it":
			return noteRegistration(inst.Name, core.ShibbolethConfirmed)
		case "Start over (forget the registration)":
			return noteRegistration(inst.Name, "")
		case "Save the metadata file":
			file, err := prompter.String("Enter the file to write:", newPathValidate, signin.ShibbolethSPMetadataFilename(inst.Name))
			if err != nil {
				return err
			}
			return saveSPMetadata(inst.Name, file)
		}
		return nil
	},
}

func noteRegistration(name, state string) error {
	if err := signin.SetShibbolethRegistration(name, state); err != nil {
		return toError("could not note the registration: %w", err)
	}
	core.ShowDone("Noted the registration of %s.", "note the registration of %s", name)
	return nil
}

// saveSPMetadata writes the instance's metadata file; an existing file only
// when the user agrees.
func saveSPMetadata(name, file string) error {
	if _, err := os.Stat(file); err == nil {
		ok, err := confirmAction(file+" exists. Overwrite it?", false, "remove the file first, or choose another one")
		if err != nil || !ok {
			return err
		}
	}
	content, err := signin.ShibbolethSPMetadata(name)
	if err != nil {
		return toError("could not get the metadata file: %w", err)
	}
	if core.DryRun() {
		core.ZBoth.Info().Msgf("[DRY-RUN] Would write the metadata file to %s.", file)
		return nil
	}
	if err := os.WriteFile(file, content, 0o644); err != nil {
		return toError("could not write %s: %w", file, err)
	}
	core.ZBoth.Info().Msgf("Wrote the metadata file of %s to %s. Attach it to the e-mail.", name, file)
	return nil
}

var shibbolethSignInCmd = &cobra.Command{
	Use:         "sign-in",
	Annotations: traits(usesInstance),
	Args:        cobra.NoArgs,
	Short:       "Switch the ELN's Shibboleth button on or off, and name it",
	Long: `Change the ELN's setting of the Shibboleth button: --` + flagLabel + ` names it ("Login with <label>"), --` + flagUID + `, --` + flagEmail + `,
--` + flagFirstName + ` and --` + flagLastName + ` name the attributes the ELN takes the user's data from (what is not given
stays). --` + flagOff + ` switches the button off. Other sign-in services stay as they are. The ELN reads the setting when it
starts, so the instance has to restart; you are asked.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		inst, guide, err := currentShibbolethInstance(cmd)
		if err != nil {
			return err
		}
		want := inst.SignIn
		fields := map[string]*string{flagLabel: &want.Label, flagUID: &want.UID, flagEmail: &want.Email, flagFirstName: &want.FirstName, flagLastName: &want.LastName}
		given := flagChanged(cmd, flagOff)
		for flag, target := range fields {
			if flagChanged(cmd, flag) {
				*target, given = flagVal(cmd, flag), true
			}
		}
		switch {
		case flagOn(cmd, flagOff):
			want.Enable = false
		case given:
			want.Enable = true
		case quietMode():
			return toError("give --%s, --%s or an attribute flag in quiet mode", flagLabel, flagOff)
		default:
			if want.Enable, err = prompter.Confirm("Show a Shibboleth button on the start page of "+inst.Name+"?", true); err != nil {
				return err
			}
			if want.Enable {
				if want.Label, err = prompter.String("Name on the button (it reads \"Login with <name>\"):", nameValidate, want.Label); err != nil {
					return err
				}
				if more, errAsk := prompter.Confirm("Change which attributes the ELN uses?", false); errAsk != nil || more {
					if errAsk != nil {
						return errAsk
					}
					for _, f := range []struct {
						text   string
						target *string
					}{{"ID of the user", &want.UID}, {"E-mail address", &want.Email}, {"First name", &want.FirstName}, {"Last name", &want.LastName}} {
						if guide.Apache == core.ShibbolethApacheReady { // it may pass on any
							if *f.target, err = prompter.String(f.text+":", textValidate, *f.target); err != nil {
								return err
							}
							continue
						}
						if *f.target, err = prompter.Select(f.text+":", currentFirst(guide.Attributes, *f.target)); err != nil {
							return err
						}
					}
				}
			}
		}
		if len(inst.OtherSignIns) > 0 {
			consolef("Other sign-in services (%s) stay as they are.\n", strings.Join(inst.OtherSignIns, ", "))
		}
		wasRunning := core.InstanceStatus(inst.Name) == core.StatusUp
		changed, err := signin.SetELNShibboleth(inst.Name, want)
		if err != nil {
			return toError("could not change the sign-in: %w", err)
		}
		if !changed {
			core.ZBoth.Info().Msgf("The sign-in of %s is already like this.", inst.Name)
			return nil
		}
		core.ShowDone("The sign-in of %s is saved.", "change the sign-in of %s", inst.Name)
		if core.DryRun() {
			return nil
		}
		return offerConfigRestart(inst.Name, wasRunning, true)
	},
}

var shibbolethAppIDCmd = &cobra.Command{
	Use:         "app-id [id]",
	Annotations: traits(usesInstance),
	Args:        cobra.MaximumNArgs(1),
	Short:       "Change the instance's applicationId, a name only inside the Apache",
	Long: `Change the applicationId of the instance: only a name inside the Apache, not the one the IdP knows. Change it
only when it has to match an existing set-up.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		name, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		appID, err := resolvePositionalOrPrompt(args, 0, "Enter the applicationId of "+name+":")
		if err != nil {
			return err
		}
		if err := signin.ChangeShibbolethAppID(name, appID); err != nil {
			return toError("could not change the applicationId: %w", err)
		}
		core.ShowDone("The applicationId of %s is %s now.", "change the applicationId of %s to %s", name, appID)
		return nil
	},
}

var shibbolethCheckCmd = &cobra.Command{
	Use:         "check",
	Annotations: traits(readOnly, usesInstance),
	Args:        cobra.NoArgs,
	Short:       "Run the checks of the finished setup; fails when one fails",
	Long: `Check what can be checked without a person who signs in: the IdP's metadata, the Apache's Shibboleth service,
the ELN's button, the way from the button to the IdP, and that nobody gets past the Apache to the ELN. The exit status is not zero when a check fails.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		checks, err := signin.CheckShibboleth(name)
		if err != nil {
			return toError("could not run the checks: %w", err)
		}
		failed := 0
		for _, c := range checks {
			word := "OK    "
			if !c.OK {
				word, failed = "FAILED", failed+1
			}
			consolef("[%s] %s: %s\n", word, c.Title, c.Text)
		}
		if failed > 0 {
			return toError("%d of %d checks failed", failed, len(checks))
		}
		consoleln("Now sign in yourself: open a private browser window, sign in with an existing account, then with a new one.")
		return nil
	},
}

func init() {
	shibbolethIdpCmd.Flags().String(flagContact, "", "Address the Shibboleth error pages name as contact (kept when not given, empty for none)")
	shibbolethIdpCmd.Flags().Int(flagKeyBits, core.ShibbolethSPKeyBits, toSprintf("RSA size of a new service provider key: %s (chemOrc's own Apache only; an existing key is kept)", core.ShibbolethSPKeyBitsList()))
	shibbolethIdpCmd.Flags().Bool(flagOff, false, "Take Shibboleth off the Apache")
	shibbolethApacheCmd.Flags().Bool(flagElsewhere, false, "This Apache runs on another machine or in a container")
	shibbolethApacheCmd.Flags().Bool(flagShow, false, "Show the files and commands for an Apache of your institution again")
	shibbolethRegisterCmd.Flags().String(flagSave, "", "Write the metadata file for the IdP to this file")
	shibbolethRegisterCmd.Flags().String(flagRegState, "", "Note how far the registration is: sent, confirmed or none")
	shibbolethSignInCmd.Flags().String(flagLabel, "", "Name on the button: it reads \"Login with <label>\"")
	shibbolethSignInCmd.Flags().String(flagUID, "", "Attribute the ELN takes the user's ID from")
	shibbolethSignInCmd.Flags().String(flagEmail, "", "Attribute the ELN takes the e-mail address from")
	shibbolethSignInCmd.Flags().String(flagFirstName, "", "Attribute the ELN takes the first name from")
	shibbolethSignInCmd.Flags().String(flagLastName, "", "Attribute the ELN takes the last name from")
	shibbolethSignInCmd.Flags().Bool(flagOff, false, "Switch the button off")
	shibbolethCmd.AddCommand(shibbolethStatusCmd, shibbolethApacheCmd, shibbolethIdpCmd, shibbolethRegisterCmd, shibbolethSignInCmd, shibbolethAppIDCmd, shibbolethCheckCmd)
}
