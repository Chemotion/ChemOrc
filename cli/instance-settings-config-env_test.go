package cli

import (
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// envScript is a prompter for the questions of `config set .env`: it answers
// by the question's text (the answers of one question are used in turn; a
// question without an answer keeps what it has) and records the explanations
// it was given.
type envScript struct {
	answers   map[string][]string
	described map[string]string // question -> its explanation
	asked     []string
}

func (s *envScript) next(msg string) (string, bool) {
	s.asked = append(s.asked, msg)
	queue := s.answers[msg]
	if len(queue) == 0 {
		return "", false
	}
	s.answers[msg] = queue[1:]
	return queue[0], true
}

func (s *envScript) String(msg string, _ func(string) error, suggestions ...string) (string, error) {
	if a, ok := s.next(msg); ok {
		return a, nil
	}
	return "", nil
}

func (s *envScript) Select(msg string, options []string) (string, error) {
	if a, ok := s.next(msg); ok {
		return a, nil
	}
	return options[0], nil
}

func (s *envScript) Confirm(msg string, def bool) (bool, error) {
	if a, ok := s.next(msg); ok {
		return a == "yes", nil
	}
	return def, nil
}

func (s *envScript) Password(msg string) (string, error) { return s.Secret(msg) }

func (s *envScript) Secret(msg string) (string, error) {
	a, _ := s.next(msg)
	return a, nil
}

func (s *envScript) MultiSelect(string, []string, []bool) ([]int, error) { return nil, nil }

func (s *envScript) ConfirmDescribed(msg, description string, def bool) (bool, error) {
	s.described[msg] = description
	return s.Confirm(msg, def)
}

func (s *envScript) SelectDescribed(msg, description string, options []string) (string, error) {
	s.described[msg] = description
	return s.Select(msg, options)
}

func (s *envScript) StringDescribed(msg, description, def string, _ func(string) error) (string, error) {
	s.described[msg] = description
	if a, ok := s.next(msg); ok {
		return a, nil
	}
	return def, nil
}

func scripted(answers map[string][]string) *envScript {
	return &envScript{answers: answers, described: map[string]string{}}
}

const (
	envMenu = "Which settings do you want to change?"
	mailTo  = "Send the test e-mail to:"
)

// envFile are the variables of the instance's .env.
func envFile(t *testing.T) map[string]any {
	t.Helper()
	cfg, err := config.GetStructuredConfig("testinst", "env")
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func runEnvQuestions(t *testing.T, p *envScript) (string, error) {
	t.Helper()
	orig := prompter
	prompter = p
	t.Cleanup(func() { prompter = orig })
	return runConfig(t, "set", ".env")
}

func TestConfigSetEnvAsksGroupByGroupAndSavesTogether(t *testing.T) {
	defer testSetup(t)()
	p := scripted(map[string][]string{
		envMenu:        {"E-mail", "Save and finish"},
		"Mail server:": {"smtp.example.org"},
		"Port:":        {"587"},
	})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	cfg := envFile(t)
	if cfg["SMTP_ADDRESS"] != "smtp.example.org" || cfg["SMTP_PORT"] != "587" {
		t.Errorf("the answers were not saved: %v", cfg)
	}
	if _, set := cfg["SMTP_AUTH"]; set {
		t.Errorf("a setting that was not changed was written: %v", cfg)
	}
	// the catalogue's words are the question's explanation
	if d := p.described["Port:"]; !strings.Contains(d, "Usually 587") || !strings.Contains(d, "SMTP_PORT") {
		t.Errorf("explanation of the port = %q", d)
	}
}

func TestConfigSetEnvAsksNothingSavedUntilTheEnd(t *testing.T) {
	defer testSetup(t)()
	p := scripted(map[string][]string{
		envMenu:                                {"E-mail", "Cancel"},
		"Port:":                                {"587"},
		"Throw away the settings you changed?": {"yes"},
	})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	if _, set := envFile(t)["SMTP_PORT"]; set {
		t.Error("a cancelled answer was saved")
	}
}

func TestConfigSetEnvSecretStaysWhenEmptyAndGoesOnRequest(t *testing.T) {
	defer testSetup(t)()
	if _, err := runConfig(t, "set", ".env", "--key", "SMTP_PASSWORD", "--value", "s3cret"); err != nil {
		t.Fatal(err)
	}
	// left as it is
	p := scripted(map[string][]string{envMenu: {"E-mail", "Save and finish"}})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	if envFile(t)["SMTP_PASSWORD"] != "s3cret" {
		t.Errorf("the password changed: %v", envFile(t))
	}
	// changed: the hidden answer
	p = scripted(map[string][]string{
		envMenu:             {"E-mail", "Save and finish"},
		"Password (saved):": {"Change it"},
		"Password (leave empty to keep it as it is):": {"new pw"},
	})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	if envFile(t)["SMTP_PASSWORD"] != "new pw" {
		t.Errorf("the password was not changed: %v", envFile(t))
	}
	// changed to nothing: kept
	p = scripted(map[string][]string{
		envMenu:             {"E-mail", "Save and finish"},
		"Password (saved):": {"Change it"},
	})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	if envFile(t)["SMTP_PASSWORD"] != "new pw" {
		t.Errorf("an empty answer changed the password: %v", envFile(t))
	}
	// removed
	p = scripted(map[string][]string{
		envMenu:             {"E-mail", "Save and finish"},
		"Password (saved):": {"Remove it"},
	})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	if v, set := envFile(t)["SMTP_PASSWORD"]; set && v != "" {
		t.Errorf("the password was not removed: %v", envFile(t))
	}
}

func TestConfigSetEnvOtherVariableAsksTheTwoQuestions(t *testing.T) {
	defer testSetup(t)()
	p := scripted(map[string][]string{
		envMenu: {"Other variable", "Save and finish"},
		"Enter the config key to set (dotted, e.g. chemspectra.url):": {"MY_OWN"},
		"Enter the value:": {"x"},
	})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	if envFile(t)["MY_OWN"] != "x" {
		t.Errorf("the variable was not saved: %v", envFile(t))
	}
}

// mailSeam answers the ELN's container and records what it was given.
type mailSeam struct {
	argv  []string
	input map[string]any
}

func stubMailContainer(t *testing.T, answer string) *mailSeam {
	t.Helper()
	got := &mailSeam{}
	testRunningState = true
	base := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = base })
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		if slices.Contains(args, "exec") && slices.Contains(args, "ruby") {
			got.argv = args
			raw, _ := io.ReadAll(stdin)
			_ = json.Unmarshal(raw, &got.input)
			return []byte(answer + "\n"), nil
		}
		return base(dir, stdin, name, args...)
	}
	return got
}

func TestConfigSetEnvTestMailUsesTheAnswersNotSavedYet(t *testing.T) {
	defer testSetup(t)()
	got := stubMailContainer(t, `{"ok":true}`)
	p := scripted(map[string][]string{
		envMenu:                                {"E-mail", "Send a test e-mail", "Cancel"},
		"Mail server:":                         {"smtp.example.org"},
		"Port:":                                {"587"},
		mailTo:                                 {"me@example.org"},
		"Throw away the settings you changed?": {"yes"},
	})
	if _, err := runEnvQuestions(t, p); err != nil {
		t.Fatal(err)
	}
	env, _ := got.input["env"].(map[string]any)
	if env["SMTP_ADDRESS"] != "smtp.example.org" || env["SMTP_PORT"] != "587" || got.input["to"] != "me@example.org" {
		t.Errorf("the test e-mail did not use the unsaved answers: %v", got.input)
	}
	if _, set := envFile(t)["SMTP_ADDRESS"]; set {
		t.Error("the test e-mail saved the answers")
	}
}

func TestConfigTestMailCommand(t *testing.T) {
	defer testSetup(t)()
	got := stubMailContainer(t, `{"ok":true}`)
	if _, err := runConfig(t, "set", ".env", "--key", "SMTP_ADDRESS", "--value", "smtp.example.org"); err != nil {
		t.Fatal(err)
	}
	if _, err := runConfig(t, "set", ".env", "--key", "SMTP_PASSWORD", "--value", "s3cret"); err != nil {
		t.Fatal(err)
	}
	out, err := runConfig(t, "test-mail", "--to", "me@example.org")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "accepted the test e-mail to me@example.org") {
		t.Errorf("output = %q", out)
	}
	if strings.Contains(strings.Join(got.argv, " "), "s3cret") {
		t.Error("the password is in the command line")
	}
	if env, _ := got.input["env"].(map[string]any); env["SMTP_PASSWORD"] != "s3cret" {
		t.Errorf("the password did not come on stdin: %v", got.input)
	}
}

func TestConfigTestMailCommandNeedsAnAddressInQuietMode(t *testing.T) {
	defer testSetup(t)()
	stubMailContainer(t, `{"ok":true}`)
	if _, err := runConfig(t, "-q", "test-mail"); err == nil || !strings.Contains(err.Error(), "--to") {
		t.Errorf("err = %v, want the missing --to", err)
	}
}

func TestConfigTestMailCommandSaysWhyItFailed(t *testing.T) {
	defer testSetup(t)()
	stubMailContainer(t, `{"ok":false,"kind":["Net::SMTPAuthenticationError"],"text":"535 no"}`)
	if _, err := runConfig(t, "set", ".env", "--key", "SMTP_ADDRESS", "--value", "smtp.example.org"); err != nil {
		t.Fatal(err)
	}
	_, err := runConfig(t, "test-mail", "--to", "me@example.org")
	if err == nil || !strings.Contains(err.Error(), "refused the user name or the password") {
		t.Errorf("err = %v", err)
	}
}

func TestConfigSetEnvKeyWarnsOfAValueTheELNDoesNotUnderstand(t *testing.T) {
	defer testSetup(t)()
	out, err := runConfig(t, "set", ".env", "--key", "SMTP_PORT", "--value", "465")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "can't be 465") {
		t.Errorf("no warning in %q", out)
	}
	if envFile(t)["SMTP_PORT"] != "465" {
		t.Errorf("the value is not saved as given: %v", envFile(t))
	}
	out, err = runConfig(t, "set", ".env", "--key", "MY_OWN", "--value", "x")
	if err != nil || strings.Contains(out, "WRN") {
		t.Errorf("a variable that is not a setting got a warning: %q %v", out, err)
	}
}
