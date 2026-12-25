package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/mail"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// ErrTestMail is the error of a test e-mail that was not sent; it says in
// plain words why, and what the mail server answered.
var ErrTestMail = errors.New("the test e-mail was not sent")

// testMailScript sends one e-mail from the ELN's container with the mail
// library the ELN uses and the settings the ELN makes of its variables
// (config/initializers/mail.rb), without starting the ELN. It answers with one
// JSON line. The settings come on stdin: they hold the password.
const testMailScript = `require 'json'
require 'mail'
d = JSON.parse(STDIN.read)
e = d['env']
blank = ->(v) { v.to_s.strip.empty? ? nil : v }
verify = e['SMTP_SSL_MODE'].to_s.downcase
host = d['host'].to_s
domain = blank.(e['SMTP_DOMAIN'])
domain ||= host if host.include?('.') && !host.match?(/\A[\d.]+\z/)
settings = {
  address: blank.(e['SMTP_ADDRESS']),
  port: blank.(e['SMTP_PORT'])&.to_i,
  user_name: blank.(e['SMTP_USERNAME']),
  password: blank.(e['SMTP_PASSWORD']),
  domain: domain,
  authentication: blank.(e['SMTP_AUTH'])&.to_sym,
  enable_starttls_auto: blank.(e['SMTP_TLS']) && e['SMTP_TLS'].include?('true'),
  openssl_verify_mode: %w[none peer].include?(verify) ? verify : nil,
  open_timeout: (blank.(e['SMTP_OPEN_TIMEOUT']) || 10).to_i,
  read_timeout: (blank.(e['SMTP_READ_TIMEOUT']) || 30).to_i
}.compact
begin
  m = Mail.new
  m.charset = 'UTF-8'
  m.from = blank.(e['DEVISE_SENDER']) || 'eln'
  m.to = d['to']
  m.subject = d['subject']
  m.body = d['body']
  m.delivery_method :smtp, settings
  m.deliver!
  puts JSON.generate(ok: true)
rescue StandardError, Timeout::Error => x
  puts JSON.generate(ok: false, kind: x.class.ancestors.map(&:to_s).take_while { |c| c != 'StandardError' }, text: x.message.to_s.scrub)
end`

// testMailReasons say what an error of the mail library means for the
// settings, by the class it is or comes from; the first one that fits.
var testMailReasons = []struct{ class, text string }{
	{"Net::SMTPAuthenticationError", "the mail server refused the user name or the password"},
	{"OpenSSL::SSL::SSLError", "the encrypted connection failed. The ELN doesn't accept the server's certificate, or the port is for another kind of encryption"},
	{"Net::OpenTimeout", "the mail server did not answer. The port may be wrong, or a firewall blocks it"},
	{"Net::ReadTimeout", "the mail server took too long to answer. Raise \"Wait for an answer\", or try another port"},
	{"Errno::ECONNREFUSED", "nothing accepts e-mails at that server and port"},
	{"Errno::EHOSTUNREACH", "the mail server can't be reached from this machine"},
	{"Errno::ENETUNREACH", "the mail server can't be reached from this machine"},
	{"SocketError", "there is no server of that name, or this machine can't look it up"},
	{"Net::SMTPFatalError", "the mail server refused the e-mail. It may not accept the sender's address, or want a user name and a password"},
	{"Net::SMTPServerBusy", "the mail server refused the e-mail for now"},
	{"Net::SMTPSyntaxError", "the mail server did not understand the ELN. Try another way to sign in"},
	{"Net::SMTPUnsupportedCommand", "the mail server doesn't offer that way to sign in"},
	{"EOFError", "the mail server closed the connection. The port may be for another kind of encryption"},
	{"Errno::ECONNRESET", "the mail server closed the connection. The port may be for another kind of encryption"},
}

// SendTestMail sends a test e-mail to an address, from the running ELN's
// container, with the mail settings the instance's .env has and values laid
// over them: typed ones that are not saved yet. Nothing is changed. The error
// is ErrTestMail with the reason; neither it nor the log holds a password.
func SendTestMail(givenName, to string, values map[string]string) (err error) {
	done := core.ActionStart("test e-mail", givenName)
	defer func() { done(WithoutEmails(err), recover()) }()
	address, errTo := mail.ParseAddress(strings.TrimSpace(to))
	if errTo != nil {
		return fmt.Errorf("%w: %q is not a complete e-mail address", ErrTestMail, to)
	}
	checked, err := config.CheckEnvSettings(values)
	if err != nil {
		return err
	}
	env, err := config.GetEnvValues(givenName)
	if err != nil {
		return err
	}
	maps.Copy(env, checked)
	if strings.TrimSpace(env[config.EnvMailAddress]) == "" {
		return fmt.Errorf("%w: no mail server is set", ErrTestMail)
	}
	if core.DryRun() {
		core.InfoWithSecret(core.ToSprintf("[DRY-RUN] Would send a test e-mail to %s through %s.", address.Address, env[config.EnvMailAddress]), address.Address)
		return nil
	}
	if core.InstanceStatus(givenName) != core.StatusUp {
		return fmt.Errorf("%w: %s is off. The ELN itself sends the e-mail, so turn it on first", ErrTestMail, givenName)
	}

	// only what the script reads: the file can hold other secrets
	wanted := map[string]string{}
	for _, g := range config.EnvCatalogue {
		if g.TestMail {
			for _, s := range g.Settings {
				wanted[s.Name] = env[s.Name]
			}
		}
	}
	inst, err := core.GetInstance(givenName)
	if err != nil {
		return err
	}
	url := inst.PublicURL() // the PUBLIC_URL of its containers
	_, host, _ := core.SplitAddress(url)
	input, err := json.Marshal(map[string]any{
		"env": wanted, "to": address.Address, "host": host,
		"subject": "Test e-mail from the Chemotion ELN",
		"body":    "This is a test. The Chemotion ELN at " + url + " can send e-mails with these settings.\n",
	})
	if err != nil {
		return err
	}
	dir := core.WorkPath(core.InstancesWord, core.GetInternalName(givenName))
	out, err := core.ExecCommandDir(dir, bytes.NewReader(input), core.Virtualizer,
		"compose", "exec", "-T", "--workdir", "/chemotion/app", core.PrimaryService, "bundle", "exec", "ruby", "-e", testMailScript)
	if err != nil {
		return core.ToError("could not ask the ELN of %s to send the test e-mail: %w", givenName, err)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var answer struct {
		OK   bool     `json:"ok"`
		Kind []string `json:"kind"`
		Text string   `json:"text"`
	}
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &answer); err != nil {
		return core.ToError("the ELN of %s gave no answer about the test e-mail: %w", givenName, err)
	}
	decided := core.LogDecision(givenName, "test e-mail").Str("server", env[config.EnvMailAddress]).Str("port", env[config.EnvMailPort])
	if answer.OK {
		decided.Str("choice", "accepted").Msg("The mail server accepted the test e-mail.")
		return nil
	}
	said := strings.TrimSpace(answer.Text)
	if password := env[config.EnvMailPassword]; password != "" {
		said = strings.ReplaceAll(said, password, "***") // a server may repeat what it got
	}
	decided.Str("choice", "refused").Strs("kind", answer.Kind).Str("answer", core.WithoutEmails(said)).Msg("The test e-mail was not sent.")
	return fmt.Errorf("%w: %s", ErrTestMail, testMailReason(answer.Kind, said))
}

// testMailReason is the reason in plain words, with what the library or the
// server said.
func testMailReason(kind []string, said string) string {
	for _, r := range testMailReasons {
		if slices.Contains(kind, r.class) {
			return fmt.Sprintf("%s (%s)", r.text, said)
		}
	}
	return said
}
