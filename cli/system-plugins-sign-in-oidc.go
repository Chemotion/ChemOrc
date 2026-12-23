package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/signin"
	"github.com/spf13/cobra"
)

// The commands of the guided OpenID Connect sign-in. The titles and texts of
// the steps are the engine's (signin.OIDCSetup); here they are only printed. The
// client secret is asked for hidden, or read from a file: never from a flag.

// The flags of the commands.
const (
	flagIssuer     = "issuer"
	flagClientID   = "client-id"
	flagSecretFile = "secret-file"
)

var oidcPath = []string{"system", "plugins", "sign-in", "oidc"}

// oidcInstancePaths are the commands that read -i, for the warning of
// `system`.
func oidcInstancePaths() []string {
	var paths []string
	for _, sub := range []string{"show", "set", "test", "disable"} {
		paths = append(paths, strings.Join(append(append([]string{}, oidcPath...), sub), " "))
	}
	return paths
}

// printOIDCSteps prints the steps of one instance.
func printOIDCSteps(inst signin.OIDCInstance) {
	consolef("Instance %s (%s)\n", inst.Name, inst.Address)
	for i, step := range inst.Steps {
		consolef("  %d. [%s] %s\n       %s\n", i+1, stateWords[step.State], step.Title, step.Text)
	}
}

// nextOIDCItem is the first thing left to do: its menu entry, or false when
// all is done.
func nextOIDCItem(guide signin.OIDCGuide) (menuItem, bool) {
	at := func(sub string, extra ...string) []string {
		return append(append(append([]string{}, oidcPath...), sub), extra...)
	}
	commands := map[string]string{"address": "show", "register": "show", "sign-in": "set", "test": "test"}
	for _, inst := range guide.Instances {
		for _, step := range inst.Steps {
			if step.State != signin.StepDone && commands[step.Key] != "" {
				return menuItem{"next: " + step.Title + " (" + inst.Name + ")", at(commands[step.Key], "-n", inst.Name)}, true
			}
		}
	}
	return menuItem{}, false
}

var oidcCmd = &cobra.Command{
	Use:   "oidc",
	Args:  cobra.NoArgs,
	Short: "Set up the OpenID Connect sign-in step by step: register the ELN, save the sign-in, test it",
	Long: `Set up OpenID Connect, so that users sign in to the ELN with an account at a provider such as your institution's
login service. The ELN has to be registered with the provider first (that can take days), so the setup is a checklist
that shows where you are, from what is there. There are four steps for each instance: an https address, the
registration, the sign-in in the ELN, the test. This works with any reverse proxy, or none.
Without a subcommand it shows the checklist and a menu whose first entry is the next thing to do.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if quietMode() {
			return toError("`%s` requires a subcommand in quiet mode; see --help", cmd.CommandPath())
		}
		guide, err := signin.OIDCSetup()
		if err != nil {
			return toError("could not read the state of the setup: %w", err)
		}
		for i, inst := range guide.Instances {
			if i > 0 {
				consoleln()
			}
			printOIDCSteps(inst)
		}
		var items []menuItem
		if next, ok := nextOIDCItem(guide); ok {
			items = append(items, next)
		}
		items = append(items, labeledSubItems(cmd,
			[2]string{"show", "show - the steps, the return address and the text for the provider"},
			[2]string{"set", "set - save the sign-in in the ELN"},
			[2]string{"test", "test - run the checks"},
			[2]string{"disable", "disable - switch the sign-in off"},
		)...)
		return runMenu(cmd, items, "Select what to do:")
	},
}

// currentOIDCInstance is the setup of the chosen instance.
func currentOIDCInstance(cmd *cobra.Command) (signin.OIDCInstance, error) {
	name, err := getTargetInstance(cmd)
	if err != nil {
		return signin.OIDCInstance{}, err
	}
	guide, err := signin.OIDCSetup()
	if err != nil {
		return signin.OIDCInstance{}, toError("could not read the state of the setup: %w", err)
	}
	for _, inst := range guide.Instances {
		if inst.Name == name {
			return inst, nil
		}
	}
	return signin.OIDCInstance{}, toError("there is no instance named %s", name)
}

var oidcShowCmd = &cobra.Command{
	Use:   "show",
	Args:  cobra.NoArgs,
	Short: "Show the steps of the OpenID Connect sign-in, the return address and the text to send to the provider",
	Long: `Show where the OpenID Connect set-up of the instance is, the return address (redirect URI) the provider needs,
and the text of the message to the people who run the provider. The client secret is never shown.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		inst, err := currentOIDCInstance(cmd)
		if err != nil {
			return err
		}
		printOIDCSteps(inst)
		consolef("\nRegister %s with the provider.\n  Return address (redirect URI): %s\n  Scopes:                        %s\n  Client type:                   confidential (client ID and client secret)\n", inst.Name, inst.RedirectURI, "openid email profile")
		if s := inst.SignIn; s.ClientID != "" {
			consolef("\nSaved in the ELN: issuer %s, client ID %s, secret %s, button %q, %s.\n", s.Issuer, s.ClientID, map[bool]string{true: "saved", false: "missing"}[s.HasSecret], s.Label, map[bool]string{true: "on", false: "off"}[s.Enable])
		}
		if len(inst.OtherSignIns) > 0 {
			consolef("Other sign-in services switched on: %s.\n", strings.Join(inst.OtherSignIns, ", "))
		}
		consolef("\nSubject: %s\n\n%s\n", inst.MailSubject, inst.MailBody)
		return nil
	},
}

// secretFromFile is the first line of the file named by --secret-file.
func secretFromFile(cmd *cobra.Command) (string, error) {
	content, err := readSecretFile(cmd, flagSecretFile)
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(content, "\n")
	if first = strings.TrimSpace(first); first == "" {
		return "", toError("the file given with --%s is empty: its first line is the client secret", flagSecretFile)
	}
	return first, nil
}

var oidcSetCmd = &cobra.Command{
	Use:   "set",
	Args:  cobra.NoArgs,
	Short: "Save the OpenID Connect sign-in in the ELN and switch it on",
	Long: `Read the provider's description from its issuer address, check that the ELN can work with it, and save the
sign-in in the ELN: --` + flagIssuer + ` (an https address), --` + flagClientID + ` and the client secret, both from the provider, and --` + flagLabel + `, the
name on the button ("Login with <label>"). What is not given stays as it is. The client secret is asked for
without showing it, or read from the first line of the file given with --` + flagSecretFile + `. It is never a
flag, and left empty it stays as it is. Other sign-in services stay as they are. The ELN reads the setting when it starts, so
the instance has to restart; you are asked.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		inst, err := currentOIDCInstance(cmd)
		if err != nil {
			return err
		}
		want, secret := inst.SignIn, ""
		for flag, target := range map[string]*string{flagIssuer: &want.Issuer, flagClientID: &want.ClientID, flagLabel: &want.Label} {
			if flagChanged(cmd, flag) {
				*target = flagVal(cmd, flag)
			}
		}
		if flagChanged(cmd, flagSecretFile) {
			if secret, err = secretFromFile(cmd); err != nil {
				return err
			}
		}
		want.Enable = true
		if quietMode() {
			if want.Issuer == "" || want.ClientID == "" || (secret == "" && !want.HasSecret) {
				return toError("give --%s, --%s and --%s in quiet mode (the secret may stay as it is when one is saved)", flagIssuer, flagClientID, flagSecretFile)
			}
		} else {
			consolef("Return address to register at the provider: %s\n", inst.RedirectURI)
			if !flagChanged(cmd, flagIssuer) {
				if want.Issuer, err = prompter.String("Enter the issuer of the provider (an https address):", textValidate, want.Issuer); err != nil {
					return err
				}
			}
			if !flagChanged(cmd, flagClientID) {
				if want.ClientID, err = prompter.String("Enter the client ID:", textValidate, want.ClientID); err != nil {
					return err
				}
			}
			if !flagChanged(cmd, flagSecretFile) {
				message := "Enter the client secret (it is not shown):"
				if want.HasSecret {
					message = "Enter the client secret (it is not shown; leave it empty to keep the saved one):"
				}
				if secret, err = hiddenInput(message); err != nil {
					return err
				}
			}
			if !flagChanged(cmd, flagLabel) {
				if want.Label, err = prompter.String("Name on the button (it reads \"Login with <name>\"):", nameValidate, want.Label); err != nil {
					return err
				}
			}
		}
		if len(inst.OtherSignIns) > 0 {
			consolef("Other sign-in services (%s) stay as they are.\n", strings.Join(inst.OtherSignIns, ", "))
		}
		wasRunning := core.InstanceStatus(inst.Name) == core.StatusUp
		changed, err := signin.SetELNOIDC(inst.Name, want, secret)
		if err != nil {
			return toError("could not save the sign-in: %w", err)
		}
		if !changed {
			core.ZBoth.Info().Msgf("The sign-in of %s is already like this.", inst.Name)
			return nil
		}
		core.ShowDone("The OpenID Connect sign-in of %s is saved.", "save the OpenID Connect sign-in of %s", inst.Name)
		if core.DryRun() {
			return nil
		}
		return offerConfigRestart(inst.Name, wasRunning, true)
	},
}

var oidcDisableCmd = &cobra.Command{
	Use:   "disable",
	Args:  cobra.NoArgs,
	Short: "Switch the OpenID Connect sign-in off; what is saved stays, so that it can be switched on again",
	Long: `Switch the OpenID Connect button off in the ELN. The issuer, the client ID and the client secret stay saved, and
other sign-in services stay as they are. The ELN reads the setting when it starts, so the instance has to restart; you
are asked.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		wasRunning := core.InstanceStatus(name) == core.StatusUp
		changed, err := signin.DisableELNOIDC(name)
		if err != nil {
			return toError("could not switch the sign-in off: %w", err)
		}
		if !changed {
			core.ZBoth.Info().Msgf("The OpenID Connect sign-in of %s is off already.", name)
			return nil
		}
		core.ShowDone("The OpenID Connect sign-in of %s is switched off.", "switch the OpenID Connect sign-in of %s off", name)
		if core.DryRun() {
			return nil
		}
		return offerConfigRestart(name, wasRunning, true)
	},
}

var oidcTestCmd = &cobra.Command{
	Use:   "test",
	Args:  cobra.NoArgs,
	Short: "Run the checks of the finished OpenID Connect sign-in; fails when one fails",
	Long: `Check what can be checked without a person who signs in: the provider's description, that the ELN's container
reaches the provider, the ELN's button, and that the button leads to the provider with the right client ID and return
address. The ELN is asked at its own port, so this works behind any proxy. The exit status is not zero when a check fails.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		name, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		checks, err := signin.CheckOIDC(name)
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
		consoleln("Now sign in yourself: open a private browser window and use the button. Sign in with an existing account, then with a new one.")
		return nil
	},
}

func init() {
	for _, c := range []*cobra.Command{oidcShowCmd, oidcSetCmd, oidcDisableCmd, oidcTestCmd} {
		c.Flags().StringP("name", "n", "", "Name of the instance")
	}
	oidcSetCmd.Flags().String(flagIssuer, "", "Issuer of the provider: an https address")
	oidcSetCmd.Flags().String(flagClientID, "", "Client ID the provider gave the ELN")
	oidcSetCmd.Flags().String(flagLabel, "", "Name on the button: it reads \"Login with <label>\"")
	oidcSetCmd.Flags().String(flagSecretFile, "", "File whose first line is the client secret (else asked for without showing it; empty keeps the saved one)")
	oidcCmd.AddCommand(oidcShowCmd, oidcSetCmd, oidcTestCmd, oidcDisableCmd)
}
