package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// Registering for the Chemotion ELN mailing list (engine/register.go): optional,
// asked in the onboarding and again after every chemOrc upgrade until an address was delivered, and available any time as
// `system telemetry register`. Only the e-mail address is sent; chemOrc keeps
// it nowhere and never logs it.

// registerEmailPrompt asks for the address; the answer to a prompt that
// starts with it is not logged (unloggedAnswer).
const registerEmailPrompt = "E-mail address for the mailing list:"

var telemetryRegisterCmd = &cobra.Command{
	Use:   core.RegisterCommand,
	Args:  cobra.NoArgs,
	Short: "Register an e-mail address for the Chemotion ELN mailing list (optional; sends the address only)",
	Long: engine.RegisterExplained + " " +
		"Nothing else is sent: no install id, no version, nothing about your instances; it works with telemetry off. " +
		core.NameCLI + " does not store the address and does not write it to its log. " +
		"An air-gapped installation cannot register, nor can any while the receiver does not answer yet. If the address cannot be delivered, " +
		"the command fails and you can run it again later; until an address was delivered, " + core.NameCLI + " also asks again after each upgrade. In quiet mode give the address with --" + core.RegisterEmailFlag + ". See " + core.TelemetryPrivacyURL + ".",
	RunE: func(cmd *cobra.Command, _ []string) error {
		if reason := engine.RegisterUnavailable(); reason != "" {
			return toError("%s: nothing can be sent for the mailing list", reason)
		}
		email, err := resolveString(cmd, core.RegisterEmailFlag, registerEmailPrompt, engine.RegisterEmailValidate)
		if err != nil {
			return err
		}
		return sendRegistration(email)
	},
}

// sendRegistration sends the address and says in one line what happened. A
// failed delivery is an error, with how to try again; the question after
// the next upgrade (askMailingListRegistration) also comes back.
func sendRegistration(email string) error {
	if err := engine.RegisterEmailValidate(email); err != nil {
		return err
	}
	switch result, _ := engine.RegisterForMailingList(email); result {
	case engine.RegisterSent:
		core.ZBoth.Info().Msg("Thank you. The address was sent; it will be added to the Chemotion ELN mailing list.")
	case engine.RegisterDryRun:
		core.ZBoth.Info().Msg("[DRY-RUN] The address would be sent for the mailing list; nothing was sent.")
	default:
		return toError("the address could not be sent (details in the log); try again later with `%s system telemetry %s`, or answer the question %s asks after its next upgrade", core.CommandForCLI, core.RegisterCommand, core.NameCLI)
	}
	return nil
}

// askMailingListRegistration asks, after the telemetry question, whether to
// register for the mailing list: when the onboarding didn't, and after every
// chemOrc upgrade until an address was delivered; default no, an empty address means
// no. A failed delivery is one warning line here, never a failed command. Like the telemetry question it doesn't ask in quiet mode, without
// a terminal, in a dry run or while the dashboard holds the configuration,
// and never when nothing could be sent (air-gapped, no receiver address):
// then it says nothing at all. It never fails the command.
func askMailingListRegistration() error {
	if quietMode() || !stdioIsTerminal() || core.DryRun() || !engine.RegisterOfferDue() || !engine.ConfigWritable() {
		return nil
	}
	email, err := askMailingListAddress()
	if err != nil {
		return err
	}
	if errRec := engine.RecordRegisterAsked(); errRec != nil {
		core.ZLog.Warn().Err(errRec).Msg("Could not note that the mailing-list question was answered; it may be asked again.")
	}
	if email == "" {
		return nil
	}
	if err := sendRegistration(email); err != nil {
		core.ZBoth.Warn().Err(err).Msg("The mailing-list registration was not delivered.")
	}
	return nil
}

// askMailingListAddress asks whether to register, default no, and for the
// address; "" means no.
func askMailingListAddress() (string, error) {
	core.ZBoth.Info().Msg(engine.RegisterExplained)
	yes, err := prompter.Confirm("Register for the mailing list? (optional)", false)
	if err != nil || !yes {
		return "", err
	}
	return prompter.String(registerEmailPrompt+" (empty: skip)", func(s string) error {
		if s == "" {
			return nil
		}
		return engine.RegisterEmailValidate(s)
	})
}

func init() {
	telemetryRegisterCmd.Flags().String(core.RegisterEmailFlag, "", "the e-mail address to register (needed in quiet mode); it is sent once and stored nowhere")
	telemetryRootCmd.AddCommand(telemetryRegisterCmd)
}
