package alerts

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

const hook = "https://chat.example.org/hooks/HOOKfake01"

func fixture(t *testing.T) *coretest.LogBuffer {
	t.Helper()
	coretest.CoreTestFixture(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	core.Conf.Set("version", "3.0")
	core.Conf.Set(core.JoinKey(core.StateWord, "debug"), false)
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	doRequest = func(*http.Request) (*http.Response, error) {
		t.Error("an unexpected request")
		return nil, errors.New("no")
	}
	origDo, origDial, origTLS := doRequest, dialMail, mailTLS
	t.Cleanup(func() { doRequest, dialMail, mailTLS = origDo, origDial, origTLS })
	log, _ := coretest.CaptureLog(t)
	return log
}

// answering makes the webhook answer status and collects what it got.
func answering(status int) *[]map[string]any {
	got := &[]map[string]any{}
	doRequest = func(req *http.Request) (*http.Response, error) {
		var m map[string]any
		_ = json.NewDecoder(req.Body).Decode(&m)
		m["url"] = req.URL.String()
		*got = append(*got, m)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader("ok"))}, nil
	}
	return got
}

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(core.WorkPath(name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func fail(t *testing.T) core.CronFailure {
	t.Helper()
	f, err := core.RecordedCronFailure("instance backup snapshot", "main", "run1/op1", errors.New("disk full"))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// The secrets are in the credentials file only, the file passes the schema,
// and removing a way takes both parts away.
func TestSettingsAndSecretsAreKeptApart(t *testing.T) {
	log := fixture(t)
	if err := SetWebhook(hook); err != nil {
		t.Fatal(err)
	}
	m := MailSettings{To: []string{"a@example.org, B <b@example.org>"}, From: "orc@example.org", Host: "smtp.example.org", Username: "orc"}
	if err := SetMail(m, "MAILfake01"); err != nil {
		t.Fatal(err)
	}
	conf, creds := read(t, core.DefaultConfigFilepath), read(t, core.CredentialsFilename)
	for _, secret := range []string{"HOOKfake01", "MAILfake01"} {
		if strings.Contains(conf, secret) || strings.Contains(log.String(), secret) {
			t.Errorf("%s is in %s or the log", secret, core.DefaultConfigFilepath)
		}
		if !strings.Contains(creds, secret) {
			t.Errorf("%s is not in %s", secret, core.CredentialsFilename)
		}
	}
	if err := core.ValidateConfig(core.WorkPath(core.DefaultConfigFilepath)); err != nil {
		t.Errorf("the next run refuses the file: %v", err)
	}
	s := GetStatus()
	if s.Mail == nil || len(s.Mail.To) != 2 || s.Mail.Port != 587 || s.Mail.Security != "starttls" || !s.HasPassword || !s.Webhook || s.WebhookHost != "chat.example.org" || s.Problem != "" {
		t.Errorf("status %+v, mail %+v", s, s.Mail)
	}
	for _, way := range []string{core.AlertMail, core.AlertWebhook} {
		if err := Remove(way); err != nil {
			t.Fatal(err)
		}
	}
	if s := GetStatus(); s.Mail != nil || s.Webhook {
		t.Errorf("after the removal: %+v", s)
	}
	if creds := read(t, core.CredentialsFilename); strings.Contains(creds, "fake01") {
		t.Errorf("a secret stayed:\n%s", creds)
	}
}

// A stored password is kept for the same server and user only.
func TestStoredPasswordNeverGoesToAnotherServer(t *testing.T) {
	fixture(t)
	m := MailSettings{To: []string{"a@example.org"}, From: "orc@example.org", Host: "smtp.example.org", Username: "orc"}
	if err := SetMail(m, ""); err == nil {
		t.Error("a user name without a password was accepted")
	}
	if err := SetMail(m, "MAILfake01"); err != nil {
		t.Fatal(err)
	}
	m.To = []string{"c@example.org"}
	if err := SetMail(m, ""); err != nil {
		t.Errorf("another recipient: %v", err)
	}
	m.Host = "smtp.other.example.org"
	if err := SetMail(m, ""); err == nil {
		t.Error("another server got the stored password")
	}
	m.Host, m.Username = "smtp.example.org", "somebody"
	if err := SetMail(m, ""); err == nil {
		t.Error("another user got the stored password")
	}
	m.Username = ""
	if err := SetMail(m, ""); err != nil {
		t.Fatal(err)
	}
	if GetStatus().HasPassword {
		t.Error("the password stayed without a user name")
	}
}

func TestCheckedRefusesWhatCannotWork(t *testing.T) {
	good := MailSettings{To: []string{"a@example.org"}, From: "orc@example.org", Host: "smtp.example.org"}
	for name, change := range map[string]func(*MailSettings){
		"no recipient":                func(m *MailSettings) { m.To = nil },
		"bad recipient":               func(m *MailSettings) { m.To = []string{"nobody"} },
		"line break in a recipient":   func(m *MailSettings) { m.To = []string{"a@example.org\r\nBcc: b@example.org"} },
		"bad sender":                  func(m *MailSettings) { m.From = "x" },
		"address instead of a server": func(m *MailSettings) { m.Host = "https://smtp.example.org" },
		"unknown encryption":          func(m *MailSettings) { m.Security = "ssl3" },
		"port":                        func(m *MailSettings) { m.Port = 70000 },
		"password in the clear":       func(m *MailSettings) { m.Security, m.Username = "none", "orc" },
	} {
		m := good
		change(&m)
		if _, err := m.Checked(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	good.Security = core.AlertMailTLS
	if m, err := good.Checked(); err != nil || m.Port != 465 {
		t.Errorf("tls: port %d, %v", m.Port, err)
	}
	for _, address := range []string{"", "chat.example.org/x", "ftp://example.org/x", "https:///x"} {
		if err := SetWebhook(address); err == nil {
			t.Errorf("webhook %q accepted", address)
		}
	}
}

// One alert when a job fails, none for the next failures of the same day,
// one more later, and one when it works again.
func TestAJobThatKeepsFailingIsToldOncePerDay(t *testing.T) {
	fixture(t)
	if err := SetWebhook(hook); err != nil {
		t.Fatal(err)
	}
	got := answering(200)
	JobFailed(fail(t))
	JobFailed(fail(t))
	if len(*got) != 1 {
		t.Fatalf("%d alerts, want 1", len(*got))
	}
	first := (*got)[0]
	if first["url"] != hook || first["event"] != "job-failed" || first["instance"] != "main" || first["reason"] != "disk full" || !strings.Contains(first["text"].(string), "disk full") {
		t.Errorf("alert %v", first)
	}
	if err := core.MarkCronFailureAlerted("instance backup snapshot", "main", time.Now().Add(-core.AlertRepeatAfter-time.Minute)); err != nil {
		t.Fatal(err)
	}
	JobFailed(fail(t))
	if len(*got) != 2 {
		t.Fatalf("%d alerts on the next day, want 2", len(*got))
	}
	failures, _ := core.CronFailures()
	JobWorks(failures, "instance backup snapshot", "other")
	JobWorks(failures, "instance backup snapshot", "main")
	if len(*got) != 3 || (*got)[2]["event"] != "job-works" {
		t.Errorf("after it worked: %v", *got)
	}
}

// A failure nobody was told about has no "works again"; an alert that was
// not delivered is tried again at the next failure.
func TestUndeliveredAlertsAreTriedAgain(t *testing.T) {
	log := fixture(t)
	if err := SetWebhook(hook); err != nil {
		t.Fatal(err)
	}
	got := answering(500)
	JobFailed(fail(t))
	failures, _ := core.CronFailures()
	JobWorks(failures, "instance backup snapshot", "main")
	if len(*got) != 1 {
		t.Errorf("%d requests, want only the failed one", len(*got))
	}
	JobFailed(fail(t))
	if len(*got) != 2 {
		t.Errorf("%d requests, want a second try", len(*got))
	}
	if !strings.Contains(log.String(), "answered 500") || strings.Contains(log.String(), "HOOKfake01") {
		t.Errorf("log:\n%s", log.String())
	}
}

func TestNoAlertAirgappedInADryRunOrWithoutSettings(t *testing.T) {
	fixture(t)
	JobFailed(fail(t)) // the fixture's request fails the test
	if _, err := Test(); !errors.Is(err, ErrNotSetUp) {
		t.Errorf("Test without settings: %v", err)
	}
	if err := SetWebhook(hook); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
	JobFailed(fail(t))
	if _, err := Test(); !errors.Is(err, ErrAirgapped) {
		t.Errorf("Test air-gapped: %v", err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), false)
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	JobFailed(core.CronFailure{Job: "instance backup snapshot"})
	if _, err := Test(); err != nil {
		t.Errorf("Test in a dry run: %v", err)
	}
	before := read(t, core.CredentialsFilename)
	if err := errors.Join(SetWebhook("https://other.example.org/x"), Remove(core.AlertWebhook)); err != nil {
		t.Error(err)
	}
	if read(t, core.CredentialsFilename) != before {
		t.Error("a dry run changed the credentials")
	}
}

// The error of a failed request holds the address, which is a secret.
func TestWebhookErrorsDoNotRepeatTheAddress(t *testing.T) {
	fixture(t)
	if err := SetWebhook(hook); err != nil {
		t.Fatal(err)
	}
	doRequest = func(req *http.Request) (*http.Response, error) {
		return nil, &neturl.Error{Op: "Post", URL: req.URL.String(), Err: errors.New("no such host")}
	}
	_, err := Test()
	if err == nil || strings.Contains(err.Error(), "HOOKfake01") || !strings.Contains(err.Error(), "no such host") || !strings.Contains(err.Error(), "chat.example.org") {
		t.Errorf("error %v", err)
	}
}

// mailServer is a mail server at the other end of a pipe.
type mailServer struct {
	auth     string // the methods it offers, "" for none
	startTLS bool
	tls      bool // encrypted from the start
	cert     *tls.Config
	user     string
	password string
	to       []string
	refuse   []string // recipients it doesn't know
	data     string
	done     chan struct{}
}

func (s *mailServer) serve(conn net.Conn) {
	defer close(s.done)
	defer conn.Close()
	secure := s.tls
	if s.tls {
		conn = tls.Server(conn, s.cert)
	}
	r := bufio.NewReader(conn)
	say := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	unb64 := func(x string) string { b, _ := base64.StdEncoding.DecodeString(strings.TrimSpace(x)); return string(b) }
	say("220 smtp.example.org")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		verb, rest, _ := strings.Cut(line, " ")
		switch strings.ToUpper(verb) {
		case "EHLO":
			say("250-smtp.example.org")
			if s.startTLS && !secure {
				say("250-STARTTLS")
			}
			if s.auth != "" && secure {
				say("250-AUTH " + s.auth)
			}
			say("250 OK")
		case "STARTTLS":
			say("220 go")
			conn = tls.Server(conn, s.cert)
			r, secure = bufio.NewReader(conn), true
		case "AUTH":
			if method, first, _ := strings.Cut(rest, " "); method == "PLAIN" {
				parts := strings.Split(unb64(first), "\x00")
				s.user, s.password = parts[1], parts[2]
			} else {
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Username:")))
				u, _ := r.ReadString('\n')
				say("334 " + base64.StdEncoding.EncodeToString([]byte("Password:")))
				p, _ := r.ReadString('\n')
				s.user, s.password = unb64(u), unb64(p)
			}
			if s.password == "WRONGfake01" {
				say("535 no: " + s.password)
			} else {
				say("235 ok")
			}
		case "RCPT":
			if slices.ContainsFunc(s.refuse, func(r string) bool { return strings.Contains(rest, r) }) {
				say("550 no such mailbox")
				continue
			}
			s.to = append(s.to, rest)
			say("250 ok")
		case "DATA":
			say("354 go")
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				s.data += l
			}
			say("250 taken")
		case "QUIT":
			say("221 bye")
			return
		default:
			say("250 ok")
		}
	}
}

// selfSigned is a certificate for smtp.example.org, and a pool that trusts it.
func selfSigned(t *testing.T) (*tls.Config, *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "smtp.example.org"}, DNSNames: []string{"smtp.example.org"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	return &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}, pool
}

func TestMailIsSentEncryptedAndSignedIn(t *testing.T) {
	cert, pool := selfSigned(t)
	for _, c := range []struct {
		name, security, user, password string
		server                         mailServer
		wantErr                        string
		untrusted                      bool
	}{
		{name: "starttls and plain", security: "starttls", user: "orc", password: "MAILfake01", server: mailServer{startTLS: true, auth: "LOGIN PLAIN"}},
		{name: "tls and login", security: "tls", user: "orc", password: "MAILfake01", server: mailServer{tls: true, auth: "LOGIN"}},
		{name: "no sign-in, no encryption", security: "none"},
		{name: "server without starttls", security: "starttls", wantErr: "offers no encryption"},
		{name: "wrong password", security: "starttls", user: "orc", password: "WRONGfake01", server: mailServer{startTLS: true, auth: "PLAIN"}, wantErr: "refused the user name or the password"},
		{name: "certificate nobody trusts", security: "starttls", server: mailServer{startTLS: true}, wantErr: "no encrypted connection", untrusted: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fixture(t)
			c.server.cert, c.server.done = cert, make(chan struct{})
			dialMail = func(address string) (net.Conn, error) {
				here, there := net.Pipe()
				go c.server.serve(there)
				return here, nil
			}
			orig := mailTLS
			mailTLS = func(host string) *tls.Config {
				conf := orig(host)
				if !c.untrusted {
					conf.RootCAs = pool
				}
				return conf
			}
			if err := SetMail(MailSettings{To: []string{"a@example.org", "b@example.org"}, From: "orc@example.org", Host: "smtp.example.org", Security: c.security, Username: c.user}, c.password); err != nil {
				t.Fatal(err)
			}
			_, err := Test()
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) || strings.Contains(err.Error(), "WRONGfake01") {
					t.Errorf("error %v, want %q and no password", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			<-c.server.done
			if c.server.user != c.user || c.server.password != c.password || len(c.server.to) != 2 {
				t.Errorf("signed in as %q/%q, recipients %v", c.server.user, c.server.password, c.server.to)
			}
			head, body, _ := strings.Cut(c.server.data, "\r\n\r\n")
			text, errText := base64.StdEncoding.DecodeString(strings.ReplaceAll(strings.TrimSpace(body), "\r\n", ""))
			if errText != nil || !strings.Contains(string(text), "This is a test") || !strings.Contains(head, "Subject: chemOrc: test alert") {
				t.Errorf("e-mail:\n%s\n%s (%v)", head, text, errText)
			}
		})
	}
}

// A recipient the server refuses doesn't keep the alert from the others; the
// alert counts as sent, and the refusal is told.
func TestARefusedRecipientDoesNotStopTheOthers(t *testing.T) {
	for name, c := range map[string]struct {
		refuse []string
		sent   int
	}{"one of two": {[]string{"gone@"}, 1}, "all": {[]string{"gone@", "a@"}, 0}} {
		t.Run(name, func(t *testing.T) {
			log := fixture(t)
			server := &mailServer{refuse: c.refuse, done: make(chan struct{})}
			dialMail = func(string) (net.Conn, error) {
				here, there := net.Pipe()
				server.done = make(chan struct{})
				go server.serve(there)
				return here, nil
			}
			if err := SetMail(MailSettings{To: []string{"gone@example.org", "a@example.org"}, From: "orc@example.org", Host: "smtp.example.org", Security: "none"}, ""); err != nil {
				t.Fatal(err)
			}
			sent, err := Test()
			if len(sent) != c.sent || err == nil || !strings.Contains(err.Error(), "refused the recipient gone@example.org") {
				t.Errorf("sent %v, error %v", sent, err)
			}
			if c.sent == 1 && (len(server.to) != 1 || !strings.Contains(server.data, "This") && !strings.Contains(server.data, "Subject")) {
				t.Errorf("the other recipient got nothing: %v", server.to)
			}
			if got := deliver(testMessage(), "snapshot", "main"); got != (c.sent == 1) {
				t.Errorf("deliver = %v", got)
			}
			if c.sent == 1 && !strings.Contains(log.String(), "did not reach every recipient") {
				t.Error("the log says nothing about the refused recipient")
			}
		})
	}
}

// When the settings can't be written only the secret that came with them is
// taken back: the other one may have been stored meanwhile.
func TestAFailedChangeTakesBackItsOwnSecretOnly(t *testing.T) {
	mail := MailSettings{To: []string{"a@example.org"}, From: "orc@example.org", Host: "smtp.example.org", Username: "orc"}
	for name, c := range map[string]struct {
		change func() error
		other  func(*core.AlertCredentials)
		want   core.AlertCredentials
	}{
		"e-mail": {func() error { return SetMail(mail, "MAILfake02") },
			func(a *core.AlertCredentials) { a.WebhookURL = hook + "2" }, core.AlertCredentials{MailPassword: "MAILfake01", WebhookURL: hook + "2"}},
		"webhook": {func() error { return SetWebhook(hook + "2") },
			func(a *core.AlertCredentials) { a.MailPassword = "MAILfake02" }, core.AlertCredentials{MailPassword: "MAILfake02", WebhookURL: hook}},
	} {
		t.Run(name, func(t *testing.T) {
			fixture(t)
			if err := errors.Join(SetMail(mail, "MAILfake01"), SetWebhook(hook)); err != nil {
				t.Fatal(err)
			}
			orig := writeSettings
			t.Cleanup(func() { writeSettings = orig })
			writeSettings = func(string, any) error {
				return errors.Join(errors.New("disk full"), core.UpdateCredentials("another change", func(cr *core.Credentials) error {
					c.other(&cr.Alerts)
					return nil
				}))
			}
			if err := c.change(); err == nil || !strings.Contains(err.Error(), "disk full") {
				t.Fatalf("error %v", err)
			}
			if now, err := core.ReadCredentials(); err != nil || now.Alerts != c.want {
				t.Errorf("stored %+v, want %+v (%v)", now.Alerts, c.want, err)
			}
		})
	}
}

func TestOnlyAPlainNameGreetsTheServer(t *testing.T) {
	for name, want := range map[string]bool{
		"eln.example.org": true, "labor-büro": true,
		"this computer": false, "a b": false, "a\tb": false, "a\r\nRCPT": false, "a\x00b": false, "a\u00a0b": false,
	} {
		if greets(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}
