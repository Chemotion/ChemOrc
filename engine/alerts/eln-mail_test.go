package alerts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// elnWith makes an instance whose own .env is env ("" for none).
func elnWith(t *testing.T, name, env string) {
	t.Helper()
	core.Conf.Set(core.JoinKey(core.InstancesWord, name, "name"), name+"-123")
	if env == "" {
		return
	}
	path, err := config.GetConfigPath(name, ".env")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(env), 0o600); err != nil {
		t.Fatal(err)
	}
}

const elnMail = "SMTP_ADDRESS='smtp.example.org'\nSMTP_PORT=2525\nSMTP_USERNAME='eln'\nSMTP_PASSWORD='ELNfake01'\nDEVISE_SENDER='ELN <eln@example.org>'\n"

// Only the ELNs that send e-mails are offered, each with what the alerts can
// use, and the password is only said to be there.
func TestMailSources(t *testing.T) {
	fixture(t)
	elnWith(t, "works", elnMail)
	elnWith(t, "off", elnMail+"DISABLE_MAIL_DELIVERY=true\n")
	elnWith(t, "noserver", "SMTP_PORT=25\n")
	elnWith(t, "nofile", "")
	elnWith(t, "relay", "SMTP_ADDRESS=relay.example.org\nSMTP_TLS=false\n")
	elnWith(t, "signsin", "SMTP_ADDRESS=smtp.example.org\nSMTP_TLS=false\nSMTP_USERNAME=me@example.org\n")
	got := MailSources()
	if len(got) != 3 || got[0].Instance != "relay" || got[1].Instance != "signsin" || got[2].Instance != "works" {
		t.Fatalf("sources: %+v", got)
	}
	if m := got[0].Mail; m.Port != 25 || m.Security != core.AlertMailPlain || m.From != "" || got[0].HasPassword {
		t.Errorf("a server without encryption or sign-in: %+v", got[0])
	}
	if m := got[1].Mail; m.Security != core.AlertMailStartTLS || m.From != "me@example.org" || got[1].HasPassword {
		t.Errorf("a sign-in needs encryption, and the user name is the sender: %+v", got[1])
	}
	if m := got[2].Mail; m.Host != "smtp.example.org" || m.Port != 2525 || m.Username != "eln" || m.From != "eln@example.org" || m.Security != core.AlertMailStartTLS || !got[2].HasPassword {
		t.Errorf("the usual settings: %+v", got[2])
	}
	for _, name := range []string{"off", "nofile", "nobody"} {
		if _, err := MailSourceOf(name); err == nil {
			t.Errorf("%s has settings", name)
		}
	}
}

// The ELN's password is taken only for its server and user name, never logged,
// and a password that is given wins.
func TestSetMailLikeAnELN(t *testing.T) {
	log := fixture(t)
	elnWith(t, "main", elnMail)
	source, err := MailSourceOf("main")
	if err != nil {
		t.Fatal(err)
	}
	m := source.Mail
	m.To = []string{"a@example.org"}
	for _, change := range []func(*MailSettings){func(m *MailSettings) { m.Host = "other.example.org" }, func(m *MailSettings) { m.Username = "other" }} {
		changed := m
		change(&changed)
		if err := SetMailLike("main", changed, ""); err == nil || !strings.Contains(err.Error(), "give the password") {
			t.Errorf("another server or user name: %v", err)
		}
	}
	if err := SetMailLike("nobody", m, ""); err == nil {
		t.Error("an unknown instance was taken")
	}
	m.Port, m.From = 587, "orc@example.org" // changes that keep the password
	if err := SetMailLike("main", m, ""); err != nil {
		t.Fatal(err)
	}
	if creds := read(t, core.CredentialsFilename); !strings.Contains(creds, "ELNfake01") {
		t.Error("the ELN's password was not taken")
	}
	if strings.Contains(read(t, core.DefaultConfigFilepath)+log.String(), "ELNfake01") {
		t.Error("the password is in the configuration or the log")
	}
	if err := SetMailLike("main", m, "OWNfake01"); err != nil {
		t.Fatal(err)
	}
	if creds := read(t, core.CredentialsFilename); !strings.Contains(creds, "OWNfake01") || strings.Contains(creds, "ELNfake01") {
		t.Error("the password that was given did not win")
	}
}
