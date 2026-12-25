package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// `system telemetry`: the monthly report to the chemOrc developers, off
// unless the user says yes (engine/telemetry.go; docs/reference/privacy-telemetry.md).
var telemetryRootCmd = &cobra.Command{
	Use:         "telemetry",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Report, with your consent, how many instances run and which versions (off by default)",
	Long: "With your consent " + core.NameCLI + " reports once a month how many instances it manages, their ELN versions, " +
		"each instance's address and how many users signed in within " + fmt.Sprint(core.TelemetryActiveMonths) + " months in each running instance. " +
		"No instance names, computer names, user names or e-mail addresses are sent. `preview` shows exactly what would be sent. " +
		"An air-gapped installation never sends. See " + core.TelemetryPrivacyURL + ".",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"status", "status - whether telemetry is on, and when it last reported"},
			[2]string{"preview", "preview - the report that would be sent"},
			[2]string{"enable", "enable - agree to the monthly report"},
			[2]string{"disable", "disable - stop reporting (a withdrawal notice is sent)"},
			[2]string{"register", "register - register an e-mail address for the Chemotion ELN mailing list"},
		), "Select telemetry action:")
	},
}

// telemetryPrint shows out on the terminal; quiet mode prints nothing and
// writes it to the log.
func telemetryPrint(out string) {
	if quietMode() {
		core.ZLog.Info().Msg(strings.TrimSpace(out))
		return
	}
	console(out)
}

var telemetryStatusCmd = &cobra.Command{
	Use:         "status",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Show whether telemetry is on and when it last reported",
	RunE: func(_ *cobra.Command, _ []string) error {
		st := engine.GetTelemetryState()
		var b strings.Builder
		if st.Enabled {
			b.WriteString("Telemetry is on.\n")
		} else {
			b.WriteString("Telemetry is off. Nothing is sent.\n")
		}
		if st.Airgapped {
			b.WriteString("This installation is air-gapped: telemetry is never sent.\n")
		} else if !st.EndpointSet {
			b.WriteString("This build has no telemetry address: nothing is sent.\n")
		} else if st.ReceiverSilent {
			b.WriteString(receiverSilentText + "\n")
		}
		if st.TestInstall {
			b.WriteString("This is a test installation: its reports are marked so the receiver keeps them out of its statistics.\n")
		}
		if st.InstallID != "" {
			fmt.Fprintf(&b, "Install id: %s\n", st.InstallID)
			fmt.Fprintf(&b, "Signature: %s\n", st.KeyAlg)
		}
		if st.Enabled {
			if st.LastSent == "" {
				b.WriteString("Last report: none yet\n")
			} else {
				fmt.Fprintf(&b, "Last report: %s\n", st.LastSent)
			}
			if st.Failures > 0 {
				fmt.Fprintf(&b, "Reports that failed in a row: %d\n", st.Failures)
			}
			switch {
			case !st.ScheduleSupported:
				b.WriteString("Reports go out with the first command of a month.\n")
			case st.ScheduleInstalled:
				b.WriteString("A daily job (cron) sends the report when the month's is due.\n")
			default:
				b.WriteString("The daily job (cron) is not installed: run `system telemetry enable` again.\n")
			}
		}
		fmt.Fprintf(&b, "What is sent: `%s system telemetry preview`. Privacy: %s\n", core.CommandForCLI, core.TelemetryPrivacyURL)
		telemetryPrint(b.String())
		return nil
	},
}

var telemetryPreviewCmd = &cobra.Command{
	Use:         "preview",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Show the exact report that would be sent now (sends nothing)",
	Long: "Show the report as it would be sent now. The public key and the nonce are shown as " + core.TelemetryPreviewRedacted + " (the report that is sent carries the real values), and the signature headers, which are added when it is sent, are left out. Nothing is sent and nothing is stored. " +
		"The install id is this installation's id, which exists from the first run; it leaves this machine only in a report, so only with telemetry on.",
	RunE: func(_ *cobra.Command, _ []string) error {
		body, _, example, err := engine.TelemetryPreview()
		if err != nil {
			return err
		}
		shown := engine.TelemetryPreviewDisplay(body)
		var pretty bytes.Buffer
		if json.Indent(&pretty, shown, "", "  ") != nil {
			pretty.Reset()
			pretty.Write(shown)
		}
		out := pretty.String() + "\n" + core.TelemetryPreviewNote + "\n"
		switch {
		case example:
			out += "(This installation has no identity key yet: the install id and key are an example, made now; nothing is sent.)\n"
		case !engine.TelemetryEnabled():
			out += "(Telemetry is off: nothing is sent.)\n"
		}
		telemetryPrint(out)
		return nil
	},
}

var telemetryEnableCmd = &cobra.Command{
	Use:   "enable",
	Args:  cobra.NoArgs,
	Short: "Agree to the monthly report (makes the install's key, schedules the daily job)",
	RunE: func(_ *cobra.Command, _ []string) error {
		if err := engine.EnableTelemetry(); err != nil {
			return err
		}
		core.ShowDone(toSprintf("Telemetry is on. See what is sent with `%s system telemetry preview`; turn it off with `%s system telemetry disable`.", core.CommandForCLI, core.CommandForCLI), "turn telemetry on")
		return nil
	},
}

var telemetryDisableCmd = &cobra.Command{
	Use:   "disable",
	Args:  cobra.NoArgs,
	Short: "Stop reporting: sends a withdrawal notice, then turns telemetry off",
	RunE: func(_ *cobra.Command, _ []string) error {
		delivered, err := engine.DisableTelemetry()
		if err != nil {
			return err
		}
		if core.DryRun() {
			core.ShowDone("", "send the withdrawal notice and turn telemetry off")
		} else if delivered {
			core.ZBoth.Info().Msg("Telemetry is off; the withdrawal notice was delivered.")
		} else {
			core.ZBoth.Info().Msg("Telemetry is off; the withdrawal notice could not be delivered (see the log), which does not matter for turning it off.")
		}
		return nil
	},
}

// receiverSilentText says that reports wait for the receiver.
const receiverSilentText = "The telemetry receiver does not answer yet: reports wait until it does."

// telemetrySendCmd is what the daily cron job runs. It is hidden and in no
// menu: it sends only when this month's report has not gone out.
var telemetrySendCmd = &cobra.Command{
	Use: "send",
	// it sends beside a running dashboard too, and then notes that only when
	// it can
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Hidden:      true,
	Short:       "Send this month's telemetry report if it is due (run by the daily job)",
	RunE: func(_ *cobra.Command, _ []string) error {
		_, err := engine.SendTelemetry(false)
		return err
	},
}

// isTelemetryCommand reports whether cmd is below `system telemetry`.
func isTelemetryCommand(cmd *cobra.Command) bool {
	return strings.HasPrefix(commandPath(cmd), "system telemetry")
}

// telemetryAtStart is the telemetry part of the root pre-run, once per
// top-level invocation: the one-line notice after repeated failures, the
// consent prompt, the one-time mailing-list question, and on Windows the
// monthly background send. It never fails
// the command; quiet mode prints and asks nothing.
func telemetryAtStart(cmd *cobra.Command) error {
	if quietMode() || isTelemetryCommand(cmd) {
		return nil
	}
	if engine.TelemetryFailureNoticeDue() {
		core.ZBoth.Warn().Msgf("The last %d telemetry reports could not be delivered (see the log). `%s system telemetry disable` turns it off.", core.TelemetryFailureNotice, core.CommandForCLI)
		engine.TelemetryFailureNoticeShown()
	}
	// Before the first instance, both questions are a step of the onboarding.
	if len(core.AllInstances()) > 0 {
		if err := askTelemetryConsent(); err != nil {
			return err
		}
		if err := askMailingListRegistration(); err != nil {
			return err
		}
	}
	engine.StartTelemetryBackgroundSend()
	return nil
}

// askTelemetryConsent asks once, interactively, default no, when the
// onboarding didn't, and again after each chemOrc upgrade while telemetry is
// off. It doesn't
// ask in quiet mode, without a terminal, air-gapped, in a dry run or while
// the dashboard holds the configuration (then it asks next time).
func askTelemetryConsent() error {
	if quietMode() || !stdioIsTerminal() || core.DryRun() || !engine.TelemetryConsentDue() || !engine.ConfigWritable() {
		return nil
	}
	yes, err := confirmTelemetry()
	if err != nil {
		return err
	}
	if yes {
		if err := engine.EnableTelemetry(); err != nil {
			core.ZBoth.Warn().Err(err).Msg("Could not turn telemetry on.")
		} else {
			core.ShowDone("Thank you. Telemetry is on.", "turn telemetry on")
		}
		return nil
	}
	if err := engine.RecordTelemetryAsked(); err != nil {
		core.ZLog.Warn().Err(err).Msg("Could not note the answer; you will be asked again.")
	}
	return nil
}

// confirmTelemetry is the question itself, after what the report holds.
func confirmTelemetry() (bool, error) {
	core.ZBoth.Info().Msgf("%s See what exactly with `%s system telemetry preview`; the privacy notice is at %s.", engine.TelemetryExplained, core.CommandForCLI, core.TelemetryPrivacyURL)
	return prompter.Confirm("Send this report to help the developers? (you can change this any time)", false)
}

func init() {
	telemetryRootCmd.AddCommand(telemetryStatusCmd, telemetryPreviewCmd, telemetryEnableCmd, telemetryDisableCmd, telemetrySendCmd)
}
