package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/rs/zerolog"
)

// mailFixture is an instance whose .env is env; answer is what the ELN's
// container says. It returns what the container was given.
func mailFixture(t *testing.T, up bool, env, answer string) *struct {
	argv  []string
	input map[string]any
} {
	t.Helper()
	coretest.StubDockerOK(t)
	got := &struct {
		argv  []string
		input map[string]any
	}{}
	origRead := config.ImageFileReader
	t.Cleanup(func() { config.ImageFileReader = origRead })
	config.ImageFileReader = func(_, _ string) (string, bool, error) { return env, true, nil }
	core.ExecCommandDir = func(_ string, stdin io.Reader, _ string, args ...string) ([]byte, error) {
		if !slices.Contains(args, "exec") { // the instance's state
			if up {
				return []byte("Up 3 minutes\n"), nil
			}
			return []byte("Exited (0) 3 minutes ago\n"), nil
		}
		got.argv = args
		raw, _ := io.ReadAll(stdin)
		if err := json.Unmarshal(raw, &got.input); err != nil {
			t.Errorf("stdin is no JSON: %v", err)
		}
		return []byte("a line of noise\n" + answer + "\n"), nil
	}
	return got
}

const mailEnv = "SMTP_ADDRESS=smtp.example.org\nSMTP_PORT=587\nSMTP_PASSWORD='s3cr3t pw'\nSMTP_USERNAME=eln\nDATA_CITE_API_PASSWORD=other\n"

func TestSendTestMail(t *testing.T) {
	coretest.ConfigBaselineFixture(t)
	var log bytes.Buffer
	origLog := core.ZLog
	t.Cleanup(func() { core.ZLog = origLog })
	core.ZLog = zerolog.New(&log)

	t.Run("typed values lie over the saved ones", func(t *testing.T) {
		got := mailFixture(t, true, mailEnv, `{"ok":true}`)
		if err := SendTestMail("alpha", "me@example.org", map[string]string{"SMTP_PORT": "25"}); err != nil {
			t.Fatal(err)
		}
		env := got.input["env"].(map[string]any)
		if env["SMTP_PORT"] != "25" || env["SMTP_ADDRESS"] != "smtp.example.org" || env["SMTP_PASSWORD"] != "s3cr3t pw" {
			t.Errorf("env = %v", env)
		}
		if _, there := env["DATA_CITE_API_PASSWORD"]; there {
			t.Error("a secret that has nothing to do with e-mail was handed over")
		}
		if got.input["to"] != "me@example.org" {
			t.Errorf("to = %v", got.input["to"])
		}
		if slices.ContainsFunc(got.argv, func(a string) bool { return strings.Contains(a, "s3cr3t") }) {
			t.Error("the password is in the command line")
		}
	})

	t.Run("a refusal in plain words, without the password", func(t *testing.T) {
		mailFixture(t, true, mailEnv, `{"ok":false,"kind":["Net::SMTPAuthenticationError","Net::ProtoAuthError"],"text":"535 no: s3cr3t pw"}`)
		err := SendTestMail("alpha", "me@example.org", nil)
		if !errors.Is(err, ErrTestMail) || !strings.Contains(err.Error(), "refused the user name or the password") || !strings.Contains(err.Error(), "535") {
			t.Errorf("err = %v", err)
		}
		if strings.Contains(err.Error(), "s3cr3t") {
			t.Errorf("the password is in the error: %v", err)
		}
	})

	for name, c := range map[string]struct {
		up      bool
		env, to string
		values  map[string]string
		want    string
	}{
		"off":         {false, mailEnv, "me@example.org", nil, "turn it on first"},
		"no server":   {true, "", "me@example.org", nil, "no mail server"},
		"no address":  {true, mailEnv, "me", nil, "not a complete e-mail address"},
		"two lines":   {true, mailEnv, "me@example.org\r\nBcc: x@example.org", nil, "not a complete e-mail address"},
		"wrong value": {true, mailEnv, "me@example.org", map[string]string{"SMTP_PORT": "465"}, "465"},
	} {
		t.Run(name, func(t *testing.T) {
			got := mailFixture(t, c.up, c.env, `{"ok":true}`)
			if err := SendTestMail("alpha", c.to, c.values); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v", err)
			}
			if got.argv != nil {
				t.Error("the container was asked")
			}
		})
	}
	if strings.Contains(log.String(), "s3cr3t") {
		t.Error("the password is in the log")
	}
}
