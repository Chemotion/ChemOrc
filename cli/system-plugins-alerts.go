package cli

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/alerts"
	"github.com/spf13/cobra"
)

// `system plugins alerts`: a message to an administrator elsewhere when a
// scheduled job fails (engine/alerts). Off until it is set up. Secrets are
// asked for hidden, or read from a file: never from a flag.

// The flags of the commands.
const (
	flagAlertTo       = "to"
	flagAlertFrom     = "from"
	flagAlertHost     = "host"
	flagAlertPort     = "port"
	flagAlertSecurity = "security"
	flagAlertUser     = "username"
	flagAlertPassword = "password-file"
	flagAlertURL      = "url-file"
	flagAlertLike     = "settings-of"

	// alertUserPrompt asks for a login; the answer is not logged
	alertUserPrompt = "User name at the mail server?"
)

var alertsCmd = &cobra.Command{
	Use:         core.AlertsCommand,
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Tell an administrator when a scheduled job fails, by e-mail or through a webhook (off until set up)",
	Long: "Send a message when a scheduled job of " + core.NameCLI + " fails (a backup, its clean-up, the daily check), by e-mail, through a webhook, or both. " +
		"A job that keeps failing is told about once a day, and when it works again that is told too. " +
		"The message holds the job, the instance, the time, the reason, and the name and folder of this computer. " +
		"An air-gapped installation sends nothing. A computer that is off, or whose schedule does not run, can't send an alert.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"status", "status - what is set up"},
			[2]string{"mail", "mail - send alerts by e-mail"},
			[2]string{"webhook", "webhook - post alerts to a chat or another program"},
			[2]string{"test", "test - send a test alert now"},
			[2]string{"remove", "remove - stop the alerts by e-mail or through the webhook"},
		), "Select what to do with the alerts:")
	},
}

// alertSignedIn says as whom the mail is sent, "" without a sign-in.
func alertSignedIn(s alerts.Status) string {
	if s.Mail == nil || s.Mail.Username == "" {
		return ""
	}
	return "; signs in as " + s.Mail.Username
}

var alertsStatusCmd = &cobra.Command{
	Use:         "status",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Show where alerts about failed scheduled jobs go",
	RunE: func(_ *cobra.Command, _ []string) error {
		s := alerts.GetStatus()
		var b strings.Builder
		if s.Mail == nil && !s.Webhook {
			b.WriteString("No alerts are set up: a failed scheduled job is told at the next start of " + core.NameCLI + " and in the dashboard.\n")
		}
		if m := s.Mail; m != nil {
			b.WriteString(core.ToSprintf("By e-mail to %s, from %s, through %s:%d (encryption: %s", strings.Join(m.To, ", "), m.From, m.Host, m.Port, m.Security))
			b.WriteString(alertSignedIn(s) + ").\n")
		}
		if s.Webhook {
			b.WriteString("Through a webhook at " + s.WebhookHost + ".\n")
		}
		if s.Problem != "" {
			b.WriteString("Problem: " + s.Problem + "\n")
		}
		if s.Airgapped {
			b.WriteString("This installation is air-gapped: no alert is sent.\n")
		}
		if quietMode() { // the log, which leaves out who gets them
			core.ZLog.Info().Msg(core.WithoutEmails(strings.TrimSpace(strings.ReplaceAll(b.String(), alertSignedIn(s), ""))))
			return nil
		}
		console(b.String())
		return nil
	},
}

// alertMailAnswers are the settings from the flags, on top of the stored
// ones or those of an ELN (like, an instance), asked for where the run may ask.
func alertMailAnswers(cmd *cobra.Command) (m alerts.MailSettings, password, like string, err error) {
	stored := alerts.GetStatus()
	if stored.Mail != nil {
		m = *stored.Mail
	}
	given := func(flag string) bool { return flagChanged(cmd, flag) }
	ask := !quietMode() && !slices.ContainsFunc([]string{flagAlertTo, flagAlertFrom, flagAlertHost}, given)
	var source alerts.MailSource
	if given(flagAlertLike) {
		if source, err = alerts.MailSourceOf(flagVal(cmd, flagAlertLike)); err != nil {
			return m, "", "", err
		}
	} else if ask {
		if source, err = offerELNMail(alerts.MailSources()); err != nil {
			return m, "", "", err
		}
	}
	if like = source.Instance; like != "" {
		to := m.To
		m = source.Mail
		m.To = to
	}
	texts := []struct {
		flag, question, help string
		value                *string
		required             bool
	}{
		{flagAlertTo, "Where do the alerts go?", "One or more e-mail addresses, with commas between them.", new(string), true},
		{flagAlertFrom, "Which address do they come from?", "The sender; the mail server must accept it.", &m.From, true},
		{flagAlertHost, "Which mail server sends them?", "For example smtp.example.org.", &m.Host, true},
		{flagAlertSecurity, "", "", &m.Security, false},
		{flagAlertUser, alertUserPrompt, "Leave empty if it takes mail without a sign-in.", &m.Username, false},
	}
	*texts[0].value = strings.Join(m.To, ", ")
	hostBefore, securityBefore := m.Host, m.Security
	for _, q := range texts {
		switch {
		case given(q.flag):
			*q.value = flagVal(cmd, q.flag)
		case ask && q.flag == flagAlertSecurity:
			if *q.value, err = askMailSecurity(m.Security); err != nil {
				return m, "", like, err
			}
		case ask:
			if *q.value, err = stringDescribed(q.question, q.help, *q.value, func(s string) error {
				if q.required && strings.TrimSpace(s) == "" {
					return toError("this is needed")
				}
				return nil
			}); err != nil {
				return m, "", like, err
			}
		case q.required && *q.value == "":
			return m, "", like, toError("give --%s, --%s and --%s", flagAlertTo, flagAlertFrom, flagAlertHost)
		}
	}
	m.To = []string{*texts[0].value}
	if given(flagAlertPort) {
		m.Port, _ = cmd.Flags().GetInt(flagAlertPort)
	} else if m.Host != hostBefore || m.Security != securityBefore {
		m.Port = 0 // the usual one of the encryption
	}
	if ask {
		usual, errCheck := m.Checked()
		if errCheck != nil {
			return m, "", like, errCheck
		}
		port, errPort := stringDescribed("Which port?", "The usual one for this encryption is filled in.", strconv.Itoa(usual.Port), func(s string) error {
			if n, err := strconv.Atoi(strings.TrimSpace(s)); err != nil || n < 1 || n > 65535 {
				return toError("%q is not a port", s)
			}
			return nil
		})
		if errPort != nil {
			return m, "", like, errPort
		}
		m.Port, _ = strconv.Atoi(strings.TrimSpace(port))
	}
	if m.Username == "" {
		if given(flagAlertPassword) {
			return m, "", like, toError("--%s is the password of a user name: give --%s too", flagAlertPassword, flagAlertUser)
		}
		return m, "", like, nil
	}
	if given(flagAlertPassword) {
		content, err := readSecretFile(cmd, flagAlertPassword)
		return m, strings.TrimRight(content, "\r\n"), like, err
	}
	if ask {
		question := "Password of " + m.Username + " at " + m.Host
		if source.HasPassword && m.Host == hostBefore && source.Mail.Username == m.Username {
			question += " (empty: the one " + like + " uses)"
		} else if stored.HasPassword && stored.Mail != nil && stored.Mail.Host == m.Host && stored.Mail.Username == m.Username {
			question += " (empty: keep the stored one)"
		}
		password, err = hiddenInput(question)
	}
	return m, password, like, err
}

// offerELNMail asks whether to start from the e-mail settings of an ELN; an
// empty answer means no, or that no ELN has any.
func offerELNMail(sources []alerts.MailSource) (alerts.MailSource, error) {
	if len(sources) == 0 {
		return alerts.MailSource{}, nil
	}
	options := []string{"No, enter them"}
	for _, s := range sources {
		options = append(options, toSprintf("Those of %s (%s); you can change them", s.Instance, s.Mail.Host))
	}
	chosen, err := prompter.Select("Start from the e-mail settings of an ELN?", options)
	if i := slices.Index(options, chosen); err == nil && i > 0 {
		return sources[i-1], nil
	}
	return alerts.MailSource{}, err
}

func askMailSecurity(now string) (string, error) {
	labels := map[string]string{
		core.AlertMailStartTLS: "STARTTLS (port 587, the usual one)",
		core.AlertMailTLS:      "TLS from the start (port 465)",
		core.AlertMailPlain:    "none (only for a server in your own network that takes mail without a sign-in)",
	}
	order := []string{core.AlertMailStartTLS, core.AlertMailTLS, core.AlertMailPlain}
	slices.SortStableFunc(order, func(a, b string) int { // the stored one first
		return map[bool]int{true: 0, false: 1}[a == now] - map[bool]int{true: 0, false: 1}[b == now]
	})
	var options []string
	for _, o := range order {
		options = append(options, labels[o])
	}
	chosen, err := prompter.Select("How is the connection encrypted?", options)
	if err != nil {
		return "", err
	}
	return order[max(0, slices.Index(options, chosen))], nil
}

// offerAlertTest asks whether to try what was just set up.
func offerAlertTest() error {
	if quietMode() || core.DryRun() || core.Airgapped() {
		return nil
	}
	yes, err := prompter.Confirm("Send a test alert now?", true)
	if err != nil || !yes {
		return err
	}
	return sendAlertTest()
}

func sendAlertTest() error {
	sent, err := alerts.Test()
	if len(sent) > 0 {
		core.ZBoth.Info().Msgf("Sent a test alert (%s). Check that it arrived.", strings.Join(sent, ", "))
	}
	if err != nil && len(sent) > 0 {
		return toError("the test alert was not delivered everywhere: %w", err)
	}
	if err != nil {
		return toError("the test alert was not delivered: %w", err)
	}
	if core.DryRun() {
		core.ShowDone("", "send a test alert")
	}
	return nil
}

var alertsMailCmd = &cobra.Command{
	Use:   "mail",
	Args:  cobra.NoArgs,
	Short: "Send alerts about failed scheduled jobs by e-mail",
	Long: "Send alerts by e-mail through a mail server of your choice. Without flags it asks. The password is asked for hidden or read from a file (--" + flagAlertPassword + "), and kept in " + core.CredentialsFilename + ". " +
		"A stored password is kept as long as the server and the user name stay the same. " +
		"--" + flagAlertLike + " copies the server, the sender, the user name and the password from an instance's ELN (its .env); the other flags change what you want different. Later changes in the ELN are not followed.",
	RunE: func(cmd *cobra.Command, _ []string) error {
		settings, password, like, err := alertMailAnswers(cmd)
		if err != nil {
			return err
		}
		if err := alerts.SetMailLike(like, settings, password); err != nil {
			return err
		}
		core.ShowDone("Alerts about failed scheduled jobs go out by e-mail.", "send alerts by e-mail")
		return offerAlertTest()
	},
}

var alertsWebhookCmd = &cobra.Command{
	Use:   "webhook",
	Args:  cobra.NoArgs,
	Short: "Post alerts about failed scheduled jobs to a chat (Slack, Mattermost, Rocket.Chat) or another program",
	Long: "Post alerts as JSON to an address: an incoming webhook of Slack, Mattermost or Rocket.Chat, or a program of your own. The field `text` holds the message; `event`, `job`, `instance`, `time`, `reference`, `reason`, `computer` and `folder` are for programs. " +
		"Whoever knows the address can post there, so it is asked for hidden or read from a file (--" + flagAlertURL + "), and kept in " + core.CredentialsFilename + ".",
	RunE: func(cmd *cobra.Command, _ []string) error {
		var address string
		var err error
		switch {
		case flagChanged(cmd, flagAlertURL):
			address, err = readSecretFile(cmd, flagAlertURL)
		case quietMode():
			return toError("give the file with the address of the webhook (--%s)", flagAlertURL)
		default:
			address, err = hiddenInput("Address of the webhook (https://…)")
		}
		if err != nil {
			return err
		}
		if err := alerts.SetWebhook(address); err != nil {
			return err
		}
		if strings.HasPrefix(strings.TrimSpace(address), "http://") {
			core.ZBoth.Warn().Msg("The address starts with http://: the alerts, and the address itself, can be read on the network. Use https:// where the server offers it.")
		}
		core.ShowDone("Alerts about failed scheduled jobs go to the webhook.", "send alerts to a webhook")
		return offerAlertTest()
	},
}

var alertsTestCmd = &cobra.Command{
	Use:         "test",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Send a test alert by every way that is set up",
	RunE:        func(_ *cobra.Command, _ []string) error { return sendAlertTest() },
}

var alertsRemoveCmd = &cobra.Command{
	Use:       "remove [mail|webhook]",
	Args:      cobra.MatchAll(cobra.MaximumNArgs(1), cobra.OnlyValidArgs),
	ValidArgs: []string{core.AlertMail, core.AlertWebhook},
	Short:     "Stop the alerts by e-mail or through the webhook, and forget the password or the address",
	RunE: func(_ *cobra.Command, args []string) error {
		s := alerts.GetStatus()
		var set []string
		if s.Mail != nil {
			set = append(set, core.AlertMail)
		}
		if s.Webhook {
			set = append(set, core.AlertWebhook)
		}
		var way string
		switch {
		case len(args) == 1:
			way = args[0]
		case len(set) == 0:
			return alerts.ErrNotSetUp
		case quietMode():
			return toError("say which: %s or %s", core.AlertMail, core.AlertWebhook)
		case len(set) == 1:
			yes, err := prompter.Confirm(toSprintf("Stop the alerts (%s)?", set[0]), false)
			if err != nil || !yes {
				return err
			}
			way = set[0]
		default:
			var err error
			if way, err = prompter.Select("Which alerts do you want to stop?", set); err != nil {
				return err
			}
		}
		if !slices.Contains(set, way) {
			return toError("there are no alerts by %s", way)
		}
		if err := alerts.Remove(way); err != nil {
			return err
		}
		core.ShowDone(toSprintf("No more alerts (%s).", way), toSprintf("stop the alerts (%s)", way))
		return nil
	},
}

func init() {
	f := alertsMailCmd.Flags()
	f.String(flagAlertTo, "", "The e-mail addresses the alerts go to, with commas between them")
	f.String(flagAlertFrom, "", "The sender's e-mail address")
	f.String(flagAlertHost, "", "The mail server, for example smtp.example.org")
	f.Int(flagAlertPort, 0, "The mail server's port (default: 587 with starttls and none, 465 with tls)")
	f.String(flagAlertSecurity, "", "The encryption: starttls (default), tls or none")
	f.String(flagAlertUser, "", "The user name at the mail server, if it needs one")
	f.String(flagAlertLike, "", "Start from the e-mail settings of this instance's ELN")
	f.String(flagAlertPassword, "", "File that holds the password of the user name")
	alertsWebhookCmd.Flags().String(flagAlertURL, "", "File that holds the address of the webhook")
	alertsCmd.AddCommand(alertsStatusCmd, alertsMailCmd, alertsWebhookCmd, alertsTestCmd, alertsRemoveCmd)
}
