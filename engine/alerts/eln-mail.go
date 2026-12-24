package alerts

import (
	"net/mail"
	"slices"
	"strconv"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// MailSource are the e-mail settings of an instance's ELN (its .env), offered
// for the alerts: a start to copy and change, not a link. The recipients are
// not among them, and the password is only said to be there.
type MailSource struct {
	Instance    string       `json:"instance"`
	Mail        MailSettings `json:"mail"`
	HasPassword bool         `json:"hasPassword"`
}

// MailSources are the instances whose ELN sends e-mails, by name.
func MailSources() []MailSource {
	sources := []MailSource{}
	names := core.AllInstances()
	slices.Sort(names)
	for _, name := range names {
		if source, _, ok := mailSourceOf(name); ok {
			sources = append(sources, source)
		}
	}
	return sources
}

// MailSourceOf are the e-mail settings of one instance's ELN.
func MailSourceOf(instance string) (MailSource, error) {
	if !slices.Contains(core.AllInstances(), instance) {
		return MailSource{}, core.ToError("there is no instance named %q", instance)
	}
	source, _, ok := mailSourceOf(instance)
	if !ok {
		return MailSource{}, core.ToError("the ELN of %s has no e-mail settings of its own, or sends no e-mails", instance)
	}
	return source, nil
}

// mailSourceOf reads the settings and the password. The ELN encrypts when the
// server offers it; the alerts insist on it, so a user name always comes with
// an encryption, whatever SMTP_TLS says.
func mailSourceOf(instance string) (source MailSource, password string, ok bool) {
	values, own := config.OwnEnvValues(instance)
	if !own || !config.EnvMailWorks(values) {
		return MailSource{}, "", false
	}
	get := func(name string) string { return strings.TrimSpace(values[name]) }
	m := MailSettings{To: []string{}, From: get(config.EnvMailSender), Host: get(config.EnvMailAddress), Username: get(config.EnvMailUser), Security: core.AlertMailStartTLS}
	if from, err := mail.ParseAddress(m.From); err == nil {
		m.From = from.Address
	} else if from, err := mail.ParseAddress(m.Username); err == nil {
		m.From = from.Address
	} else {
		m.From = ""
	}
	if tls := get(config.EnvMailTLS); tls != "" && !strings.Contains(tls, "true") && m.Username == "" {
		m.Security = core.AlertMailPlain
	}
	var err error
	if m.Port, err = strconv.Atoi(get(config.EnvMailPort)); err != nil {
		m.Port = core.ELNMailPort
	}
	if m.Username != "" {
		password = values[config.EnvMailPassword]
	}
	return MailSource{Instance: instance, Mail: m, HasPassword: password != ""}, password, true
}

// SetMailLike is SetMail; without a password it takes the one of the
// instance's ELN, but only for the server and the user name the ELN has it for.
func SetMailLike(instance string, m MailSettings, password string) error {
	if password == "" && instance != "" && strings.TrimSpace(m.Username) != "" {
		if _, err := MailSourceOf(instance); err != nil {
			return err
		}
		if source, stored, _ := mailSourceOf(instance); sameLogin(source.Mail, m) {
			password = stored
			core.LogDecision(instance, "password of the alerts").Str("choice", "copied").Str("reason", "the same mail server and user name").
				Msgf("The alerts use the mail password of %s's ELN.", instance)
		}
	}
	return SetMail(m, password)
}

// sameLogin says whether a password for a is one for b.
func sameLogin(a, b MailSettings) bool {
	return strings.EqualFold(a.Host, strings.TrimSpace(b.Host)) && a.Username == strings.TrimSpace(b.Username)
}
