package cli

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/alerts"
	"github.com/spf13/cobra"
)

func secretFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(path, []byte(content+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// alertBodies collects what is posted to the webhook.
func alertBodies(t *testing.T) *[]string {
	t.Helper()
	bodies := &[]string{}
	t.Cleanup(alerts.SetRequestForTest(func(req *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(req.Body)
		*bodies = append(*bodies, string(b))
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(""))}, nil
	}))
	return bodies
}

// In quiet mode the flags are the input: what is missing is named, and the
// secrets come from files.
func TestAlertsAreSetUpWithFlags(t *testing.T) {
	defer testSetup(t)()
	bodies := alertBodies(t)
	if _, err := runCapture("-q", "system", "plugins", "alerts", "mail", "--to", "a@example.org"); err == nil || !strings.Contains(err.Error(), "--host") {
		t.Errorf("without a server: %v", err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "mail", "--to", "a@example.org,b@example.org", "--from", "orc@example.org", "--host", "smtp.example.org", "--username", "orc", "--password-file", secretFile(t, "MAILfake01")); err != nil {
		t.Fatal(err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "mail", "--security", "tls"); err != nil {
		t.Fatalf("a change of one setting: %v", err)
	}
	s := alerts.GetStatus()
	if s.Mail == nil || len(s.Mail.To) != 2 || s.Mail.Port != 465 || !s.HasPassword {
		t.Errorf("status %+v, mail %+v", s, s.Mail)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "webhook"); err == nil || !strings.Contains(err.Error(), "--url-file") {
		t.Errorf("webhook without its address: %v", err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "webhook", "--url-file", secretFile(t, "https://chat.example.org/HOOKfake01")); err != nil {
		t.Fatal(err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "remove"); err == nil {
		t.Error("remove without saying which was accepted")
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "remove", "mail"); err != nil {
		t.Fatal(err)
	}
	if _, err := runCapture("-q", "system", "plugins", "alerts", "test"); err != nil || len(*bodies) != 1 {
		t.Errorf("test: %v, %d sent", err, len(*bodies))
	}
	if out, err := runCapture("--quiet=false", "system", "plugins", "alerts", "status"); err != nil || !strings.Contains(out, "chat.example.org") || strings.Contains(out, "HOOKfake01") || strings.Contains(out, "By e-mail") {
		t.Errorf("status: %v\n%s", err, out)
	}
}

// A scheduled job that fails sends an alert, and one when it works again;
// the same command run by a person sends none.
func TestAFailedScheduledJobSendsAnAlert(t *testing.T) {
	defer testSetup(t)()
	bodies := alertBodies(t)
	if err := alerts.SetWebhook("https://chat.example.org/HOOKfake01"); err != nil {
		t.Fatal(err)
	}
	fails := true
	planted := &cobra.Command{Use: "plantedjob", Hidden: true, RunE: func(*cobra.Command, []string) error {
		if fails {
			return toError("the disk is full")
		}
		return nil
	}}
	rootCmd.AddCommand(planted)
	defer rootCmd.RemoveCommand(planted)
	run := func(iface string) {
		t.Setenv(core.InvokedByEnv, iface)
		captureOutput(func() { rootCmd.SetArgs([]string{"-q", "plantedjob"}); _ = Execute() })
	}
	run("")
	if len(*bodies) != 0 {
		t.Fatalf("a person's run sent %v", *bodies)
	}
	run(core.IfaceCron)
	run(core.IfaceCron)
	if len(*bodies) != 1 || !strings.Contains((*bodies)[0], "the disk is full") {
		t.Fatalf("after two failures: %v", *bodies)
	}
	fails = false
	run(core.IfaceCron)
	run(core.IfaceCron)
	if len(*bodies) != 2 || !strings.Contains((*bodies)[1], "job-works") {
		t.Errorf("after it worked: %v", *bodies)
	}
}
