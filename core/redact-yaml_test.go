package core

import (
	"encoding/base64"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

// redacted is RedactYAML's answer for in, which must still be YAML without
// any of the secrets and with everything that is kept.
func redacted(t *testing.T, in string, secrets, kept []string) {
	t.Helper()
	out := string(RedactYAML([]byte(in)))
	var parsed yaml.Node
	if err := yaml.Unmarshal([]byte(out), &parsed); err != nil {
		t.Errorf("no longer YAML: %v\n%s", err, out)
	}
	for _, secret := range secrets {
		if strings.Contains(out, secret) {
			t.Errorf("%s survived:\n%s", secret, out)
		}
	}
	for _, k := range kept {
		if !strings.Contains(out, k) {
			t.Errorf("%q was lost:\n%s", k, out)
		}
	}
}

// A secret reached through an alias is redacted where it is defined, also
// when the anchor stands under a harmless name.
func TestRedactYAMLFollowsAliases(t *testing.T) {
	redacted(t, `
x: &a ALIASfake01
password: *a
shared: &s
  user: ALIASfake02
later: &n
  inner: &deep ALIASfake03
credentials: *s
token: *n
other: &o ALIASfake04
list:
  - &item ALIASfake05
secret:
  - *o
  - *item
`, []string{"ALIASfake01", "ALIASfake02", "ALIASfake03", "ALIASfake04", "ALIASfake05"}, []string{"password: *a", "credentials: *s"})

	// merge keys keep working, and what they merge stays as it was
	redacted(t, `
x-base: &base
  image: eln:1
  SMTP_PASSWORD: MERGEfake01
services:
  eln:
    <<: *base
    restart: always
`, []string{"MERGEfake01"}, []string{"image: eln:1", "<<: *base", "restart: always"})

	// an anchor that holds an alias to itself ends
	redacted(t, "password: &loop\n  - *loop\n  - LOOPfake01\n", []string{"LOOPfake01"}, nil)
	redacted(t, "a: &k password\n*k : ALIASfake06\n", []string{"ALIASfake06"}, []string{"a: &k password"})
}

// A commented-out setting is a secret like a live one; other comments stay.
func TestRedactYAMLRedactsComments(t *testing.T) {
	redacted(t, `# The configuration of the site.
# password: COMfake01
services: # key: COMfake02
  # - POSTGRES_PASSWORD=COMfake03
  eln:
    # seed: "COMfake04"
    # 'token': COMfake05
    #key: COMfake06 and COMfake07
    image: eln:1 # passwd: COMfake08
    # credentials:
    #   user: COMfake09
    #   pass: COMfake10
    # private_key: |
    #   COMfake11
    # Restart it after a change.
    restart: always
    # secret_key_base: COMfake12
# api_key: COMfake13
`, []string{"COMfake01", "COMfake02", "COMfake03", "COMfake04", "COMfake05", "COMfake06", "COMfake07", "COMfake08", "COMfake09", "COMfake10", "COMfake11", "COMfake12", "COMfake13"},
		[]string{"# The configuration of the site.", "# Restart it after a change.", "image: eln:1", "restart: always"})

	const harmless = "# Set the port here: 4000 is the default.\n# monkey: banana\n# See https://example.org/keys for more.\nport: 4000 # the keyboard: us\n"
	if out := string(RedactYAML([]byte(harmless))); out != harmless {
		t.Errorf("harmless comments changed:\n%s", out)
	}
}

// Keys that are not plain text, and binary values.
func TestRedactYAMLComplexKeysAndBinaryValues(t *testing.T) {
	encoded := base64.StdEncoding.EncodeToString([]byte("password=BINfake01"))
	name := base64.StdEncoding.EncodeToString([]byte("password"))
	redacted(t, `
? [db, password]
: KEYfake01
? {name: secret}
: KEYfake02
? {token: KEYfake03}
: harmless
? !!binary `+name+`
: KEYfake04
blob: !!binary `+encoded+`
password: !!binary QklOZmFrZTAy
seed: !vault |
  KEYfake05
? [a, b]
: plain
`, []string{"KEYfake01", "KEYfake02", "KEYfake03", "KEYfake04", "KEYfake05", encoded, "QklOZmFrZTAy"}, []string{"? [a, b]", "plain"})

	harmless := "logo: !!binary " + base64.StdEncoding.EncodeToString([]byte("just a picture")) + "\n"
	if out := string(RedactYAML([]byte(harmless))); out != harmless {
		t.Errorf("a harmless binary value changed:\n%s", out)
	}
}
