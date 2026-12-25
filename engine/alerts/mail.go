package alerts

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"mime"
	"net"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Chemotion/chemOrc/core"
)

// dialMail connects to a mail server; a seam, so that tests contact nothing.
var dialMail = func(address string) (net.Conn, error) {
	return (&net.Dialer{Timeout: core.NetTimeouts.Connect}).Dial("tcp", address)
}

// mailTLS is how the server's certificate is checked; tests add their own CA.
var mailTLS = func(host string) *tls.Config {
	return &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
}

// sendMail sends m through the mail server of s. The connection is encrypted
// unless s says otherwise; a server that offers no STARTTLS is refused
// then, never used in the clear.
func sendMail(s MailSettings, password string, m message) (err error) {
	s, err = s.Checked()
	if err != nil {
		return err
	}
	conn, err := dialMail(net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		return core.ToError("the mail server %s could not be reached: %w", s.Host, err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(core.AlertTimeout))
	if s.Security == core.AlertMailTLS {
		secure := tls.Client(conn, mailTLS(s.Host))
		if err := secure.Handshake(); err != nil {
			return core.ToError("no encrypted connection to %s (is the port right for %s?): %w", s.Host, s.Security, err)
		}
		conn = secure
	}
	client, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return core.ToError("%s does not answer as a mail server (are the port and the encryption right?): %w", s.Host, err)
	}
	defer client.Close()
	if name := computer(); greets(name) {
		if err := client.Hello(name); err != nil {
			return core.ToError("%s refused the greeting: %w", s.Host, err)
		}
	}
	if s.Security == core.AlertMailStartTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return core.ToError("%s offers no encryption (STARTTLS) on port %d", s.Host, s.Port)
		}
		if err := client.StartTLS(mailTLS(s.Host)); err != nil {
			return core.ToError("no encrypted connection to %s: %w", s.Host, err)
		}
	}
	if s.Username != "" {
		offered, methods := client.Extension("AUTH")
		if !offered {
			return core.ToError("%s takes no sign-in on port %d", s.Host, s.Port)
		}
		if err := client.Auth(mailAuth(s, password, methods)); err != nil {
			return core.ToError("%s refused the user name or the password: %w", s.Host, withoutSecret(err, password, "\x00"+s.Username+"\x00"+password))
		}
	}
	if err := client.Mail(s.From); err != nil {
		return core.ToError("%s refused the sender %s: %w", s.Host, s.From, err)
	}
	accepted, refused := s, refusedRecipients{}
	accepted.To = nil
	for _, to := range s.To {
		err := client.Rcpt(to)
		var answer *textproto.Error
		switch {
		case err == nil:
			accepted.To = append(accepted.To, to)
		case errors.As(err, &answer): // the others still get theirs
			refused = append(refused, core.ToError("%s refused the recipient %s: %w", s.Host, to, err))
		default:
			return core.ToError("the connection to %s broke: %w", s.Host, err)
		}
	}
	if len(accepted.To) == 0 {
		return errors.Join(refused...)
	}
	w, err := client.Data()
	if err != nil {
		return core.ToError("%s refused the e-mail: %w", s.Host, err)
	}
	if _, err := w.Write(mailText(accepted, m)); err != nil {
		return core.ToError("the e-mail was not sent: %w", err)
	}
	if err := w.Close(); err != nil {
		return core.ToError("%s refused the e-mail: %w", s.Host, err)
	}
	_ = client.Quit() // the e-mail is accepted
	if len(refused) > 0 {
		return refused
	}
	return nil
}

// refusedRecipients is the error of an e-mail that was delivered, but not to
// these recipients.
type refusedRecipients []error

func (r refusedRecipients) Error() string { return errors.Join(r...).Error() }

// arrived says whether an alert with the result err reached anybody.
func arrived(err error) bool {
	var refused refusedRecipients
	return err == nil || errors.As(err, &refused)
}

// withoutSecret is err, unless it repeats one of the secrets, plain or in
// base64: the password as it is sent alone, and with the user name (PLAIN).
func withoutSecret(err error, secrets ...string) error {
	for _, secret := range secrets {
		if secret != "" && (strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), base64.StdEncoding.EncodeToString([]byte(secret)))) {
			return errors.New("the server's answer is left out, because it repeats the password")
		}
	}
	return err
}

// mailText is the e-mail itself. The text is base64, so that no server
// changes it, whatever a job's reason holds.
func mailText(s MailSettings, m message) []byte {
	var b bytes.Buffer
	header := func(name, value string) { b.WriteString(name + ": " + value + "\r\n") }
	header("From", "<"+s.From+">")
	header("To", "<"+strings.Join(s.To, ">, <")+">")
	header("Subject", mime.QEncoding.Encode("utf-8", strings.Join(strings.Fields(m.Title), " ")))
	header("Date", time.Now().Format(time.RFC1123Z))
	header("Message-ID", "<"+core.ToSprintf("%d.%s", time.Now().UnixNano(), core.GetNewUniqueID())+"@"+s.From[strings.LastIndex(s.From, "@")+1:]+">")
	header("Auto-Submitted", "auto-generated") // no out-of-office answers
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "base64")
	b.WriteString("\r\n")
	text := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(m.Text, "\n", "\r\n")))
	for len(text) > 76 {
		b.WriteString(text[:76] + "\r\n")
		text = text[76:]
	}
	b.WriteString(text + "\r\n")
	return b.Bytes()
}

// mailAuth is PLAIN, or LOGIN for a server that offers only that (Exchange).
// Checked refuses a user name without encryption, so neither sends the
// password in the clear.
func mailAuth(s MailSettings, password, methods string) smtp.Auth {
	for _, method := range strings.Fields(strings.ToUpper(methods)) {
		if method == "PLAIN" {
			return smtp.PlainAuth("", s.Username, password, s.Host)
		}
	}
	return &loginAuth{user: s.Username, password: password}
}

type loginAuth struct{ user, password string }

func (a *loginAuth) Start(server *smtp.ServerInfo) (string, []byte, error) {
	if !server.TLS {
		return "", nil, errors.New("the connection is not encrypted")
	}
	return "LOGIN", nil, nil
}

func (a *loginAuth) Next(question []byte, more bool) ([]byte, error) {
	if !more {
		return nil, nil
	}
	switch strings.ToLower(strings.TrimRight(strings.TrimSpace(string(question)), ":")) {
	case "username", "user name":
		return []byte(a.user), nil
	case "password":
		return []byte(a.password), nil
	}
	return nil, errors.New("the server asked something unexpected at the sign-in")
}

// greets reports whether name can stand in the greeting of a mail server; the
// standard library's own ("localhost") does otherwise.
func greets(name string) bool {
	return name != "this computer" && !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}
