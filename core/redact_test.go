package core

import (
	"strings"
	"testing"
)

func TestRedactYAMLRemovesEverySecret(t *testing.T) {
	in := `version: "3.0"
installation:
  id: inst-1234
  key: SEEDfake0001
gui_state:
  port: 4000
  token: TOKENfake0002
instances:
  main:
    resticpassword: RESTICfake0003
    env:
      SMTP_PASSWORD: SMTPfake0004
      DATABASE_URL: postgres://chemotion:DBURLfake0005@db:5432/chemotion
    config:
      storage:
        credentials:
          user: someone
          pass: CREDfake0006
services:
  db:
    environment:
      - POSTGRES_PASSWORD=PGfake0007
      - POSTGRES_USER=postgres
  eln:
    environment:
      SECRET_KEY_BASE: SKBfake0008
      OTP_SECRET_KEY: OTPfake0009
`
	out := string(RedactYAML([]byte(in)))
	for _, secret := range []string{"SEEDfake0001", "TOKENfake0002", "RESTICfake0003", "SMTPfake0004", "DBURLfake0005", "CREDfake0006", "PGfake0007", "SKBfake0008", "OTPfake0009"} {
		if strings.Contains(out, secret) {
			t.Errorf("%s survived:\n%s", secret, out)
		}
	}
	for _, kept := range []string{"inst-1234", "port: 4000", "POSTGRES_USER=postgres", "postgres://chemotion:<redacted>@db:5432/chemotion"} {
		if !strings.Contains(out, kept) {
			t.Errorf("%q was lost:\n%s", kept, out)
		}
	}
}

func TestRedactTextCoversLogLinesAndURLs(t *testing.T) {
	in := `{"level":"info","resticpassword":"JSONfake01","message":"x"} PASSWORD=ENVfake02 see https://admin:URLfake03@example.org/`
	out := RedactText(in)
	for _, secret := range []string{"JSONfake01", "ENVfake02", "URLfake03"} {
		if strings.Contains(out, secret) {
			t.Errorf("%s survived: %s", secret, out)
		}
	}
	if !strings.Contains(out, `"message":"x"`) {
		t.Errorf("other fields changed: %s", out)
	}
}

func TestRedactTextRemovesAgeSecretKeys(t *testing.T) {
	in := "# public key: age1pq1abc\nAGE-SECRET-KEY-PQ-1AGEfake01\nAGE-SECRET-KEY-1AGEfake02 and more"
	out := RedactText(in)
	for _, secret := range []string{"AGEfake01", "AGEfake02"} {
		if strings.Contains(out, secret) {
			t.Errorf("%s survived: %s", secret, out)
		}
	}
	if !strings.Contains(out, "age1pq1abc") || !strings.Contains(out, "AGE-SECRET-KEY-<redacted> and more") {
		t.Errorf("other text changed: %s", out)
	}
}

func TestIsSecretFile(t *testing.T) {
	for _, path := range []string{
		"instances/a/archive-location.json", "instances/a/archive/restic-password.txt",
		"instances/a/backup/x.restic-password.txt", "instances/a/backup/x.secrets.env",
		"backup-keys/a.key", "instances/a/backup-keys/k.txt", "instances/a/shared/backup/k.age-key",
	} {
		if !IsSecretFile(path) {
			t.Errorf("%s is a secret file", path)
		}
	}
	// the ELN's own configuration stays the admin's to read and edit
	for _, path := range []string{"instances/a/compose.yml", "chem_orc.yml", "instances/a/backup/x.sql.gz", "instances/a/shared/pullin/.env", "instances/a/shared/pullin/config/database.yml"} {
		if IsSecretFile(path) {
			t.Errorf("%s is not a secret file", path)
		}
	}
}

func TestRedactSecretsPrivateKeyAndCredential(t *testing.T) {
	out := RedactSecrets("run --private_key=abc CREDENTIAL: hunter2")
	if strings.Contains(out, "abc") || strings.Contains(out, "hunter2") {
		t.Errorf("leaked: %s", out)
	}
}
