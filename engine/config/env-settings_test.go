package config

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core/coretest"
)

func envValue(t *testing.T, s EnvSettings, name string) EnvSettingValue {
	t.Helper()
	for _, g := range s.Groups {
		for _, v := range g.Settings {
			if v.Name == name {
				return v
			}
		}
	}
	t.Fatalf("no setting %s", name)
	return EnvSettingValue{}
}

func warned(s EnvSettings, name string) bool {
	_, ok := noteOf(s.Warnings, name)
	return ok
}

// Every setting can be asked for, and what chemOrc writes itself is a value
// the setting takes.
func TestEnvCatalogueIsComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, g := range EnvCatalogue {
		if g.Name == "" || g.Title == "" || g.Help == "" {
			t.Errorf("group %q has no title or help", g.Name)
		}
		for _, s := range g.Settings {
			if seen[s.Name] {
				t.Errorf("%s is there twice", s.Name)
			}
			seen[s.Name] = true
			if !envNamePattern.MatchString(s.Name) || s.Title == "" || s.Help == "" {
				t.Errorf("%s: name, title or help is missing", s.Name)
			}
			switch s.Kind {
			case EnvSwitch:
				if s.isOn == nil || !s.isOn(s.On, true) || s.isOn(s.Off, true) {
					t.Errorf("%s: the ELN doesn't read On and Off as on and off", s.Name)
				}
			case EnvChoice:
				if len(s.Choices) < 2 || s.Choices[0].Value != "" {
					t.Errorf("%s: the first choice has to be the one for an unset variable", s.Name)
				}
			case EnvNumber:
				if s.Default == "" || s.Problem(s.Default) != "" {
					t.Errorf("%s: its default %q can't be used", s.Name, s.Default)
				}
			case EnvText, EnvSecret:
			default:
				t.Errorf("%s: unknown kind %q", s.Name, s.Kind)
			}
			if s.Example != "" && s.Problem(s.Example) != "" {
				t.Errorf("%s: its example can't be used: %s", s.Name, s.Problem(s.Example))
			}
			for _, c := range s.Choices {
				if s.Problem(c.Value) != "" {
					t.Errorf("%s: choice %q can't be used", s.Name, c.Value)
				}
			}
		}
	}
	for _, n := range append(append([]EnvNote{}, envManaged...), envNoEffect...) {
		if seen[n.Name] {
			t.Errorf("%s is both a setting and one that can't be set", n.Name)
		}
	}
}

// Switches stand where the ELN's own code puts them, not where their text
// seems to say.
func TestEnvSwitchesReadAsTheELNDoes(t *testing.T) {
	cases := []struct {
		name, raw string
		on        bool
	}{
		{EnvMailOff, "", true},
		{EnvMailOff, "DISABLE_MAIL_DELIVERY='false'\n", false}, // any value switches mail off
		{EnvMailOff, "DISABLE_MAIL_DELIVERY='nomail'\n", false},
		{envNoSignUp, "DEVISE_DISABLED_SIGN_UP=1\n", true}, // only "true" counts
		{envNoSignUp, "DEVISE_DISABLED_SIGN_UP='true'\n", false},
		{"DEVISE_NEW_ACCOUNT_INACTIVE", "DEVISE_NEW_ACCOUNT_INACTIVE=True\n", false},
		{"MESSAGE_ENABLE", "", true},
		{"MESSAGE_ENABLE", "MESSAGE_ENABLE=\n", false},
		{"SMTP_TLS", "", true},
		{"SMTP_TLS", "SMTP_TLS=false\n", false},
	}
	for _, c := range cases {
		values := map[string]string{}
		for k, v := range envValues(c.raw) {
			values[k] = v.(string)
		}
		if got := envValue(t, envSettingsOf(values), c.name).Enabled; got != c.on {
			t.Errorf("%s with %q: on=%v, want %v", c.name, c.raw, got, c.on)
		}
	}
}

func TestSetEnvSettings(t *testing.T) {
	const own = "# my comment\nMY_OWN='stays' # here\nSMTP_AUTH=xoauth2\nSMTP_PASSWORD='old secret'\n"
	setup := func(t *testing.T) {
		coretest.SpectraConfigTestFixture(t, "alpha", "alpha-123", "")
		stubImage(t, map[string]string{})
		writePulled(t, "alpha-123", ".env", own)
	}

	t.Run("writes only what differs", func(t *testing.T) {
		setup(t)
		changed, err := SetEnvSettings("alpha", map[string]string{
			EnvMailAddress: " smtp.example.org ", EnvMailPort: "587",
			"SMTP_AUTH":               "xoauth2", // not known to the ELN, but not changed either
			"APPLICATION_TITLE":       "",        // not set, stays empty
			"SMTP_OPEN_TIMEOUT":       "",        // not set, stays the default
			"MESSAGE_ENABLE":          "true",    // the same for the ELN as not set
			"DEVISE_DISABLED_SIGN_UP": "true",
		})
		if err != nil || !changed {
			t.Fatalf("changed=%v err=%v", changed, err)
		}
		got := pulledIn(t, "alpha-123", ".env")
		want := own + "DEVISE_DISABLED_SIGN_UP='true'\nSMTP_ADDRESS='smtp.example.org'\nSMTP_PORT='587'\n"
		if got != want {
			t.Errorf("the file is\n%s\nwant\n%s", got, want)
		}
		if changed, err = SetEnvSettings("alpha", map[string]string{EnvMailPort: "587"}); err != nil || changed {
			t.Errorf("the same again: changed=%v err=%v", changed, err)
		}
	})

	t.Run("an empty number becomes the default", func(t *testing.T) {
		setup(t)
		writePulled(t, "alpha-123", ".env", "OPENBABEL_SVG_TIMEOUT_SECONDS=60\n")
		if _, err := SetEnvSettings("alpha", map[string]string{"OPENBABEL_SVG_TIMEOUT_SECONDS": ""}); err != nil {
			t.Fatal(err)
		}
		if got := pulledIn(t, "alpha-123", ".env"); got != "OPENBABEL_SVG_TIMEOUT_SECONDS=5\n" {
			t.Errorf("the ELN doesn't start with an empty one; got %q", got)
		}
	})

	t.Run("saves nothing when one can't be used", func(t *testing.T) {
		setup(t)
		_, err := SetEnvSettings("alpha", map[string]string{
			"APPLICATION_TITLE": "New", EnvMailPort: "465", EnvMailAddress: "https://smtp.example.org", "MY_OWN": "x"})
		if !errors.Is(err, ErrEnvSetting) {
			t.Fatalf("err = %v", err)
		}
		for _, want := range []string{"SMTP_PORT", "SMTP_ADDRESS", "MY_OWN is not one"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("the error doesn't name %s: %v", want, err)
			}
		}
		if got := pulledIn(t, "alpha-123", ".env"); got != own {
			t.Errorf("the file changed:\n%s", got)
		}
	})

	t.Run("shows no secret, and what the ELN doesn't understand", func(t *testing.T) {
		setup(t)
		s, err := GetEnvSettings("alpha")
		if err != nil {
			t.Fatal(err)
		}
		if p := envValue(t, s, EnvMailPassword); p.Value != "" || !p.HasValue {
			t.Errorf("password: value %q, hasValue %v", p.Value, p.HasValue)
		}
		if a := envValue(t, s, "SMTP_AUTH"); a.Value != "xoauth2" || a.Problem == "" {
			t.Errorf("SMTP_AUTH: %q, problem %q", a.Value, a.Problem)
		}
	})
}

func TestEnvWarnings(t *testing.T) {
	mailSet := map[string]string{EnvMailAddress: "smtp.example.org", EnvMailSender: "eln@example.org"}
	with := func(more map[string]string) EnvSettings {
		all := map[string]string{}
		for _, m := range []map[string]string{mailSet, more} {
			for k, v := range m {
				all[k] = v
			}
		}
		return envSettingsOf(all)
	}
	if s := envSettingsOf(nil); len(s.Warnings) != 0 {
		t.Errorf("an empty file: %v", s.Warnings)
	}
	if s := with(map[string]string{envConfirm: "0"}); len(s.Warnings) != 0 {
		t.Errorf("working mail: %v", s.Warnings)
	}
	if !warned(envSettingsOf(map[string]string{envConfirm: "0"}), envConfirm) {
		t.Error("addresses have to be confirmed without a mail server: no warning")
	}
	if !warned(with(map[string]string{envConfirm: "3", EnvMailOff: "false"}), envConfirm) {
		t.Error("addresses have to be confirmed with mail switched off: no warning")
	}
	if !warned(envSettingsOf(map[string]string{EnvMailAddress: "smtp.example.org"}), EnvMailSender) {
		t.Error("no sender: no warning")
	}
	if !warned(with(map[string]string{envMailUser: "eln"}), envMailUser) {
		t.Error("a user name without a password: no warning")
	}
	s := with(map[string]string{"PUBLIC_URL": "http://x.example.org", "SMTP_HOST": "x"})
	if !warned(s, "PUBLIC_URL") || !warned(s, "SMTP_HOST") {
		t.Errorf("variables without effect: %v", s.Warnings)
	}
}

// The texts are for people who don't know the ELN's code.
func TestEnvCatalogueTexts(t *testing.T) {
	variable := regexp.MustCompile(`\b[A-Z]+_[A-Z_]+\b`)
	for _, g := range EnvCatalogue {
		for _, s := range g.Settings {
			if m := variable.FindString(s.Title + " " + s.Help); m != "" {
				t.Errorf("%s: the text names the variable %s", s.Name, m)
			}
			if !strings.HasSuffix(s.Help, ".") {
				t.Errorf("%s: the help is not a sentence: %q", s.Name, s.Help)
			}
		}
	}
}
