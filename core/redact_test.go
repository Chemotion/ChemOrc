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

		"instances/a/backup/x.secrets.env",
		"instances/a/shared/backup/k.age-key",
		CredentialsFilename,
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

func TestRedactSecretsKeyNamesAndAuthorization(t *testing.T) {
	for _, in := range []string{
		"B2_ACCOUNT_KEY=KEYfake01",
		"export AWS_SECRET_ACCESS_KEY=KEYfake01",
		"AWS_ACCESS_KEY: KEYfake01",
		"--ssh-key=KEYfake01",
		`{"B2_ACCOUNT_KEY":"KEYfake01"}`,
		`{"api_key": "KEYfake01"}`,
		"Authorization: Bearer KEYfake01",
		"authorization=Basic KEYfake01",
		`{"Authorization":"Bearer KEYfake01"}`,
		"curl -H 'Authorization: Bearer KEYfake01' https://example.org",
		"request failed for Bearer KEYfake01 at example.org",
	} {
		if out := RedactSecrets(in); strings.Contains(out, "KEYfake01") {
			t.Errorf("%q leaked: %s", in, out)
		}
	}
	if out := RedactSecrets("monkey=banana and keyboard=us"); out != "monkey=banana and keyboard=us" {
		t.Errorf("a name that only contains key changed: %s", out)
	}
}

// A shared access signature (Azure) is a credential: by its variable name,
// as a JSON field and as the sig parameter of a URL; a name that only
// contains the letters is left alone.
func TestRedactSecretsSharedAccessSignatures(t *testing.T) {
	for _, in := range []string{
		"AZURE_ACCOUNT_SAS=sv=2024&sig=SASfake01",
		"AZURE_STORAGE_SAS_TOKEN=SASfake01",
		"SAS=SASfake01",
		`{"azure_account_sas":"SASfake01"}`,
		"GET https://acct.blob.example.org/c?sv=2024&sig=SASfake01 failed",
	} {
		if out := RedactSecrets(in); strings.Contains(out, "SASfake01") {
			t.Errorf("%q leaked: %s", in, out)
		}
	}
	if out := RedactSecrets("Kansas=wheat and signal=ok"); out != "Kansas=wheat and signal=ok" {
		t.Errorf("a name that only contains the letters changed: %s", out)
	}
	for name, want := range map[string]bool{"AZURE_ACCOUNT_SAS": true, "sas": true, "Kansas": false, "signal": false} {
		if got := IsSecretName(name); got != want {
			t.Errorf("IsSecretName(%q) = %v, want %v", name, got, want)
		}
	}
}

// A recorded setting is one "NAME=value": all of a secret's value goes, also
// after a space.
func TestRedactYAMLRecordedSettings(t *testing.T) {
	out := string(RedactYAML([]byte("env:\n  - SMTP_PASSWORD=correct horse battery\n  - shared:api_key=two words\n  - APPLICATION_TITLE=Our Lab\n")))
	for _, leak := range []string{"horse", "battery", "words"} {
		if strings.Contains(out, leak) {
			t.Errorf("%q is left:\n%s", leak, out)
		}
	}
	if !strings.Contains(out, "SMTP_PASSWORD="+Redacted) || !strings.Contains(out, "Our Lab") {
		t.Errorf("too much or too little:\n%s", out)
	}
}
