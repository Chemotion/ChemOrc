package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/alerts"
	"github.com/Chemotion/chemOrc/engine/config"
)

// --settings-of takes an ELN's e-mail settings and its password; the other
// flags change what is wanted different.
func TestAlertsTakeTheMailOfAnELN(t *testing.T) {
	defer testSetup(t)()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "mailer", "name"), "mailer-123")
	path, err := config.GetConfigPath("mailer", ".env")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("SMTP_ADDRESS=smtp.example.org\nSMTP_PORT=2525\nSMTP_USERNAME=eln\nSMTP_PASSWORD=ELNfake01\nDEVISE_SENDER=eln@example.org\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "mail", "--settings-of", "mailer"); err == nil || !strings.Contains(err.Error(), "--to") {
		t.Errorf("without recipients: %v", err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "mail", "--settings-of", "nobody", "--to", "a@example.org"); err == nil || !strings.Contains(err.Error(), "nobody") {
		t.Errorf("an unknown instance: %v", err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "mail", "--settings-of", "mailer", "--to", "a@example.org", "--from", "orc@example.org"); err != nil {
		t.Fatal(err)
	}
	s := alerts.GetStatus()
	if s.Mail == nil || s.Mail.Host != "smtp.example.org" || s.Mail.Port != 2525 || s.Mail.From != "orc@example.org" || s.Mail.Username != "eln" || !s.HasPassword {
		t.Errorf("status %+v, mail %+v", s, s.Mail)
	}
}

// Asked, the ELN is a choice; "No" leaves everything to be entered.
func TestOfferELNMail(t *testing.T) {
	defer testSetup(t)()
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	sources := []alerts.MailSource{{Instance: "main", Mail: alerts.MailSettings{Host: "smtp.example.org"}}}
	for i, want := range []string{"", "main"} {
		prompter = stubPrompter{selectFn: func(options []string) string { return options[i] }}
		if got, err := offerELNMail(sources); err != nil || got.Instance != want {
			t.Errorf("option %d: %q, %v; want %q", i, got.Instance, err, want)
		}
	}
	prompter = stubPrompter{selectFn: func([]string) string { t.Error("asked without an ELN to offer"); return "" }}
	if got, err := offerELNMail(nil); err != nil || got.Instance != "" {
		t.Errorf("without sources: %+v, %v", got, err)
	}
}

// A password without settings (one of the two files was put back) is no crash.
func TestAlertsAskWithAPasswordButNoSettings(t *testing.T) {
	defer testSetup(t)()
	if err := core.UpdateCredentials("test", func(c *core.Credentials) error {
		c.Alerts.MailPassword = "OLDfake01"
		c.Alerts.WebhookURL = "https://chat.example.org/x"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := alerts.SetWebhook("https://chat.example.org/x"); err != nil {
		t.Fatal(err)
	}
	if s := alerts.GetStatus(); s.Mail != nil || !s.HasPassword {
		t.Fatalf("status %+v", s)
	}
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	answers := []string{"a@example.org", "orc@example.org", "smtp.example.org", "orc", "587"}
	prompter = stubPrompter{
		selectFn:   func(options []string) string { return options[0] },
		stringFn:   func() string { a := answers[0]; answers = answers[1:]; return a },
		confirmFn:  func() bool { return false },
		passwordFn: func() string { return "NEWfake01" },
	}
	if _, err := runCapture("--quiet=false", "system", "plugins", "alerts", "mail"); err != nil {
		t.Fatal(err)
	}
	if s := alerts.GetStatus(); s.Mail == nil || s.Mail.Username != "orc" {
		t.Errorf("status %+v, mail %+v", s, s.Mail)
	}
}
