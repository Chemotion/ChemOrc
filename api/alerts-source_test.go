package api

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/config"
)

// The alerts form can start from an ELN's e-mail settings: its password is
// used, but never sent to the page.
func TestAlertsAPITakesTheMailOfAnELN(t *testing.T) {
	defer apiTestSetup(t)()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "mailer", "name"), "mailer-123")
	path, err := config.GetConfigPath("mailer", ".env")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("SMTP_ADDRESS=smtp.example.org\nSMTP_USERNAME=eln\nSMTP_PASSWORD=ELNfake01\nDEVISE_SENDER=eln@example.org\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := NewServer()
	code, body := alertRequest(server, "GET", "", "")
	if code != http.StatusOK || !strings.Contains(body, `"instance":"mailer"`) || !strings.Contains(body, `"host":"smtp.example.org"`) {
		t.Fatalf("GET: %d %s", code, body)
	}
	const mail = `{"to":"a@example.org","from":"eln@example.org","host":"HOST","port":587,"security":"starttls","username":"eln","passwordFrom":"mailer"}`
	if code, answer := alertRequest(server, "POST", "/mail", strings.Replace(mail, "HOST", "other.example.org", 1)); code != http.StatusBadRequest {
		t.Errorf("the password went to another server: %d %s", code, answer)
	}
	code, answer := alertRequest(server, "POST", "/mail", strings.Replace(mail, "HOST", "smtp.example.org", 1))
	if code != http.StatusOK || !strings.Contains(answer, `"hasPassword":true`) {
		t.Errorf("mail: %d %s", code, answer)
	}
	if strings.Contains(body+answer, "ELNfake01") {
		t.Error("the password is in an answer")
	}
}
