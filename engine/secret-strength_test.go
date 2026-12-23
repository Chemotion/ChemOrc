package engine

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	composepkg "github.com/Chemotion/chemOrc/engine/compose"
	"go.yaml.in/yaml/v3"
)

// newSecretShape is what GetNewPassword returns: 32 random bytes in URL-safe
// base64 (A-Z a-z 0-9 - _, one = of padding), 256 bits. None of these
// characters needs quoting in a YAML plain scalar or a KEY=value .env line.
var newSecretShape = regexp.MustCompile(`^[A-Za-z0-9_-]{43}=$`)

func assertNewSecret(t *testing.T, what, v string) {
	t.Helper()
	if !newSecretShape.MatchString(v) {
		t.Errorf("%s = %q, want a new 256-bit secret (GetNewPassword)", what, v)
	}
}

// A generated secret survives a YAML round trip and a .env line unchanged.
func TestNewSecretIsSafeInYAMLAndEnv(t *testing.T) {
	for range 200 {
		v := core.GetNewPassword()
		assertNewSecret(t, "GetNewPassword()", v)
		out, err := yaml.Marshal([]string{"SECRET_KEY_BASE=" + v})
		if err != nil {
			t.Fatal(err)
		}
		if strings.ContainsAny(string(out), `'"`) {
			t.Errorf("YAML quotes %q: %s", v, out)
		}
		var back []string
		if err := yaml.Unmarshal(out, &back); err != nil || len(back) != 1 || back[0] != "SECRET_KEY_BASE="+v {
			t.Errorf("YAML round trip of %q gave %v (%v)", v, back, err)
		}
		if _, got, _ := strings.Cut("SECRET_KEY_BASE="+v, "="); got != v {
			t.Errorf(".env line of %q reads back as %q", v, got)
		}
	}
}

// WriteOverrideCompose generates strong keys for a new override, and keeps
// the keys of an existing one exactly as they are, however weak.
func TestWriteOverrideComposeSecrets(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "sec", "name"), "sec-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "sec", "accessAddress"), "http://localhost:4000")
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "sec-123")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  converter:\n    image: complat/chemotion-converter-app:latest\n"
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	details := map[string]string{"name": "sec-123", "accessAddress": "http://localhost:4000"}

	if err := composepkg.WriteOverrideCompose("sec", details); err != nil {
		t.Fatal(err)
	}
	fresh, err := backup.InstanceSecrets("sec")
	if err != nil {
		t.Fatal(err)
	}
	assertNewSecret(t, "new SECRET_KEY_BASE", fresh[backup.SecretKeyBase])
	assertNewSecret(t, "new OTP_SECRET_KEY", fresh[backup.SecretOTPKey])
	assertNewSecret(t, "new converter SECRET_KEY", fresh[backup.SecretConverterKey])

	old := "services:\n  eln:\n    environment:\n      - SECRET_KEY_BASE=1a2b3c4d5e6f7a8b9c0d1e2f\n      - OTP_SECRET_KEY=oldotp\n" +
		"  converter:\n    environment:\n      - SECRET_KEY=oldconv\n"
	if err := core.WriteFileDefault(core.JoinPath(dir, core.OrcComposeFilename), []byte(old)); err != nil {
		t.Fatal(err)
	}
	if err := composepkg.WriteOverrideCompose("sec", details); err != nil {
		t.Fatal(err)
	}
	kept, _ := backup.InstanceSecrets("sec")
	want := map[string]string{backup.SecretKeyBase: "1a2b3c4d5e6f7a8b9c0d1e2f", backup.SecretOTPKey: "oldotp", backup.SecretConverterKey: "oldconv"}
	for k, v := range want {
		if kept[k] != v {
			t.Errorf("%s = %q after a rewrite, want the existing %q kept", k, kept[k], v)
		}
	}
}
