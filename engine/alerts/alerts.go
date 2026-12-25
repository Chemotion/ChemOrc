// Package alerts tells an administrator elsewhere that a scheduled job
// failed: by e-mail, through a webhook, or both. Off until it is set up.
//
// What isn't secret is in chem_orc.yml (the section core.AlertsWord); the mail
// password and the webhook's address are in the credentials file
// (core.AlertCredentials). A failed job is told about when it fails and, while
// it keeps failing, once per core.AlertRepeatAfter; when it works again,
// that is told too. An alert that can't be delivered goes to the log and
// never changes the result of the job. An air-gapped installation and a
// dry run send nothing.
package alerts

import (
	"errors"
	"net/mail"
	neturl "net/url"
	"os"
	"strings"
	"time"

	"github.com/Chemotion/chemOrc/core"
)

// MailSettings say where the alerts go by e-mail, and through which server.
type MailSettings struct {
	To       []string `json:"to"`
	From     string   `json:"from"`
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security string   `json:"security"` // AlertMailStartTLS, AlertMailTLS, AlertMailPlain
	Username string   `json:"username"`
}

// Status is what is set up, without a secret.
type Status struct {
	Mail        *MailSettings `json:"mail"`        // nil: no e-mail
	HasPassword bool          `json:"hasPassword"` // a mail password is stored
	Webhook     bool          `json:"webhook"`
	WebhookHost string        `json:"webhookHost"` // the host only: the rest of the address is a secret
	Airgapped   bool          `json:"airgapped"`
	Problem     string        `json:"problem,omitempty"` // the credentials can't be read
}

// ErrAirgapped is the refusal of an air-gapped installation to send.
var ErrAirgapped = errors.New("this installation is air-gapped: it sends no alerts")

// ErrNotSetUp says that there is no way to send an alert.
var ErrNotSetUp = errors.New("no alerts are set up")

func mailKey() string    { return core.JoinKey(core.AlertsWord, core.AlertMail) }
func webhookKey() string { return core.JoinKey(core.AlertsWord, core.AlertWebhook) }

// mailSettings are the stored settings, nil without any.
func mailSettings() *MailSettings {
	if !core.Conf.IsSet(core.JoinKey(mailKey(), "host")) {
		return nil
	}
	get := func(name string) string { return core.Conf.GetString(core.JoinKey(mailKey(), name)) }
	return &MailSettings{
		To: core.Conf.GetStringSlice(core.JoinKey(mailKey(), "to")), From: get("from"), Host: get("host"),
		Port: core.Conf.GetInt(core.JoinKey(mailKey(), "port")), Security: get("security"), Username: get("username"),
	}
}

func webhookOn() bool { return core.Conf.GetBool(core.JoinKey(webhookKey(), "enabled")) }

// GetStatus is what is set up.
func GetStatus() Status {
	s := Status{Mail: mailSettings(), Webhook: webhookOn(), Airgapped: core.Airgapped()}
	if s.Mail == nil && !s.Webhook {
		return s
	}
	c, err := core.ReadCredentials()
	if err != nil {
		s.Problem = err.Error()
		return s
	}
	s.HasPassword = c.Alerts.MailPassword != ""
	if u, err := neturl.Parse(c.Alerts.WebhookURL); err == nil {
		s.WebhookHost = u.Host
	}
	if s.Webhook && c.Alerts.WebhookURL == "" {
		s.Problem = "the address of the webhook is missing in " + core.CredentialsFilename + ": set it again"
	}
	return s
}

// Checked is m tidied up, or an error that says what is wrong with it.
func (m MailSettings) Checked() (MailSettings, error) {
	var to []string
	for _, given := range m.To {
		if strings.TrimSpace(given) == "" {
			continue
		}
		list, err := mail.ParseAddressList(given)
		if err != nil {
			return m, core.ToError("%q is not an e-mail address", given)
		}
		for _, a := range list {
			to = append(to, a.Address)
		}
	}
	if len(to) == 0 {
		return m, core.ToError("give the e-mail address the alerts go to")
	}
	m.To = to
	from, err := mail.ParseAddress(strings.TrimSpace(m.From))
	if err != nil {
		return m, core.ToError("the sender %q is not an e-mail address", m.From)
	}
	m.From = from.Address
	m.Host = strings.TrimSpace(m.Host)
	if m.Host == "" || strings.ContainsAny(m.Host, " /:@\r\n\t") {
		return m, core.ToError("%q is not the name of a mail server (for example smtp.example.org)", m.Host)
	}
	if m.Security == "" {
		m.Security = core.AlertMailStartTLS
	}
	switch m.Security {
	case core.AlertMailStartTLS, core.AlertMailTLS, core.AlertMailPlain:
	default:
		return m, core.ToError("the encryption is %s, %s or %s, not %q", core.AlertMailStartTLS, core.AlertMailTLS, core.AlertMailPlain, m.Security)
	}
	if m.Port == 0 {
		m.Port = core.AlertMailPort
		if m.Security == core.AlertMailTLS {
			m.Port = core.AlertMailPortTLS
		}
	}
	if m.Port < 1 || m.Port > 65535 {
		return m, core.ToError("%d is not a port", m.Port)
	}
	m.Username = strings.TrimSpace(m.Username)
	if strings.ContainsAny(m.Username, "\r\n") {
		return m, core.ToError("the user name can't contain a line break")
	}
	if m.Username != "" && m.Security == core.AlertMailPlain {
		return m, core.ToError("without encryption the password would be readable on the network: choose %s or %s, or leave the user name empty", core.AlertMailStartTLS, core.AlertMailTLS)
	}
	return m, nil
}

// SetMail stores where alerts go by e-mail. An empty password keeps the
// stored one, but only for the same server and user name: it is never
// sent to another server.
func SetMail(m MailSettings, password string) error {
	m, err := m.Checked()
	if err != nil {
		return err
	}
	if m.Username == "" && password != "" {
		return core.ToError("a password needs a user name")
	}
	old, c := mailSettings(), core.Credentials{}
	if c, err = core.ReadCredentials(); err != nil {
		return err
	}
	if m.Username != "" && password == "" {
		if old == nil || !strings.EqualFold(old.Host, m.Host) || old.Username != m.Username || c.Alerts.MailPassword == "" {
			return core.ToError("give the password of %s at %s", m.Username, m.Host)
		}
		password = c.Alerts.MailPassword
	}
	value := map[string]any{"to": m.To, "from": m.From, "host": m.Host, "port": m.Port, "security": m.Security}
	if m.Username != "" {
		value["username"] = m.Username
	}
	if err := store("the e-mail of the alerts", mailKey(), value,
		func(a *core.AlertCredentials) { a.MailPassword = password },
		func(a *core.AlertCredentials) { a.MailPassword = c.Alerts.MailPassword }); err != nil {
		return err
	}
	core.ZLog.Info().Str("decision", "alerts by e-mail").Str("host", m.Host).Int("port", m.Port).Str("security", m.Security).Bool("signed_in", m.Username != "").Int("recipients", len(m.To)).Msg("Alerts about failed scheduled jobs go out by e-mail")
	return nil
}

// checkWebhook is address as a URL, or an error that doesn't repeat it.
func checkWebhook(address string) (*neturl.URL, error) {
	u, err := neturl.Parse(strings.TrimSpace(address))
	if err != nil || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, core.ToError("the address of a webhook starts with https:// and names a server")
	}
	return u, nil
}

// SetWebhook stores the address alerts are posted to.
func SetWebhook(address string) error {
	u, err := checkWebhook(address)
	if err != nil {
		return err
	}
	c, err := core.ReadCredentials()
	if err != nil {
		return err
	}
	if err := store("the webhook of the alerts", webhookKey(), map[string]any{"enabled": true},
		func(a *core.AlertCredentials) { a.WebhookURL = u.String() },
		func(a *core.AlertCredentials) { a.WebhookURL = c.Alerts.WebhookURL }); err != nil {
		return err
	}
	core.ZLog.Info().Str("decision", "alerts through a webhook").Str("host", u.Host).Bool("encrypted", u.Scheme == "https").Msg("Alerts about failed scheduled jobs go to a webhook")
	return nil
}

// Remove ends the alerts of one way (core.AlertMail, core.AlertWebhook)
// and forgets its secret.
func Remove(way string) error {
	var key string
	var forget func(*core.AlertCredentials)
	switch way {
	case core.AlertMail:
		key, forget = mailKey(), func(a *core.AlertCredentials) { a.MailPassword = "" }
	case core.AlertWebhook:
		key, forget = webhookKey(), func(a *core.AlertCredentials) { a.WebhookURL = "" }
	default:
		return core.ToError("there are alerts by %s and by %s, not by %q", core.AlertMail, core.AlertWebhook, way)
	}
	// the settings first: a secret nobody uses does no harm, alerts without theirs fail
	if core.Conf.IsSet(key) {
		if core.DryRun() {
			core.LogInfo("[DRY-RUN] would remove %s from %s", key, core.DefaultConfigFilepath)
		} else if err := core.ReplaceAndWrite(key, nil); err != nil {
			return err
		}
	}
	return core.UpdateCredentials("removed the "+way+" of the alerts", func(c *core.Credentials) error {
		forget(&c.Alerts)
		return nil
	})
}

// store writes the secret (change), then the settings that make chemOrc use
// it, and puts the secret back (undo) when the settings can't be written.
// undo touches that secret only: another one may have been stored meanwhile.
func store(what, key string, value map[string]any, change, undo func(*core.AlertCredentials)) error {
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would store %s in %s and %s", what, core.DefaultConfigFilepath, core.CredentialsFilename)
		return nil
	}
	if err := core.UpdateCredentials("set "+what, func(c *core.Credentials) error {
		change(&c.Alerts)
		return nil
	}); err != nil {
		return err
	}
	err := writeSettings(key, value)
	if err != nil {
		if errBack := core.UpdateCredentials("put back "+what, func(c *core.Credentials) error {
			undo(&c.Alerts)
			return nil
		}); errBack != nil {
			core.LogWarn(errBack, "Could not put back %s", what)
		}
	}
	return err
}

// writeSettings is replaced in tests.
var writeSettings = core.ReplaceAndWrite

// computer is how an alert names this computer.
func computer() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "this computer"
	}
	return name
}

// JobFailed tells about a scheduled job that has just failed, unless it was
// told within core.AlertRepeatAfter. It returns nothing: what goes wrong
// is logged.
func JobFailed(f core.CronFailure) {
	if !mayAlert(f.Job, f.Instance) {
		return
	}
	now := time.Now()
	if last, err := time.Parse(time.RFC3339, f.Alerted); err == nil && now.Sub(last) < core.AlertRepeatAfter && !last.After(now) {
		core.LogDecision(f.Instance, "alert held back").Str("job", f.Job).Str("last_alert", f.Alerted).Msg("The job still fails; an alert about it went out not long ago")
		return
	}
	if deliver(failedMessage(f), f.Job, f.Instance) {
		if err := core.MarkCronFailureAlerted(f.Job, f.Instance, now); err != nil {
			core.LogWarn(err, "Could not remember that an alert was sent; the next failure sends one again")
		}
	}
}

// JobWorks tells that a job works again, if its failure (still remembered in
// failures) was told.
func JobWorks(failures []core.CronFailure, job, instance string) {
	for _, f := range failures {
		if f.Job == job && f.Instance == instance && f.Alerted != "" && mayAlert(job, instance) {
			deliver(worksMessage(f), job, instance)
		}
	}
}

// mayAlert reports whether an alert may go out at all, and logs why not.
func mayAlert(job, instance string) bool {
	if mailSettings() == nil && !webhookOn() {
		return false
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would send an alert about %s", job)
		return false
	}
	if core.Airgapped() {
		core.LogDecision(instance, "no alert").Str("job", job).Str("reason", "air-gapped").Msg("This installation is air-gapped: no alert is sent")
		return false
	}
	return true
}

// deliver sends m by every way that is set up, and reports whether one
// delivered it.
func deliver(m message, job, instance string) bool {
	delivered := false
	for way, err := range send(m) {
		if !arrived(err) {
			core.ZLog.Warn().Err(err).Str("job", job).Str("instance", instance).Str("way", way).Msg("Could not send an alert")
			continue
		}
		if err != nil {
			core.ZLog.Warn().Err(err).Str("job", job).Str("instance", instance).Str("way", way).Msg("An alert did not reach every recipient")
		}
		delivered = true
		core.ZLog.Info().Str("job", job).Str("instance", instance).Str("way", way).Str("event", m.Event).Msg("Sent an alert")
	}
	return delivered
}

// send gives m to every way that is set up: the result by way.
func send(m message) map[string]error {
	result := map[string]error{}
	settings, webhook := mailSettings(), webhookOn()
	c, err := core.ReadCredentials()
	if settings != nil {
		if result[core.AlertMail] = err; err == nil {
			done := core.TimeStep("", "alert by e-mail")
			result[core.AlertMail] = sendMail(*settings, c.Alerts.MailPassword, m)
			done(result[core.AlertMail])
		}
	}
	if webhook {
		if result[core.AlertWebhook] = err; err == nil {
			done := core.TimeStep("", "alert by webhook")
			result[core.AlertWebhook] = postWebhook(c.Alerts.WebhookURL, m)
			done(result[core.AlertWebhook])
		}
	}
	return result
}

// Test sends a test alert by every way that is set up. The error names the
// ways that failed, and why; an e-mail that some recipients got is in both.
func Test() (sent []string, err error) {
	done := core.ActionStart("test alerts", "")
	defer func() { done(err, recover()) }()
	if mailSettings() == nil && !webhookOn() {
		return nil, ErrNotSetUp
	}
	if core.Airgapped() {
		return nil, ErrAirgapped
	}
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] would send a test alert")
		return nil, nil
	}
	result := send(testMessage())
	var failed []error
	for _, way := range []string{core.AlertMail, core.AlertWebhook} {
		e, tried := result[way]
		if tried && arrived(e) {
			sent = append(sent, way)
		}
		if e != nil {
			failed = append(failed, core.ToError("%s: %w", way, e))
		}
	}
	return sent, errors.Join(failed...)
}
