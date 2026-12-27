package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

const secretsTestOverride = "services:\n" +
	"  eln:\n    environment:\n      - PUBLIC_URL=http://localhost:4000\n      - SECRET_KEY_BASE=base123\n      - OTP_SECRET_KEY=OTPKEY234\n" +
	"  converter:\n    environment:\n      - SECRET_KEY=conv345\n"

// A snapshot with a dump stores the instance's keys next to it, private.
func TestTakeSnapshot_StoresSecrets(t *testing.T) {
	internal := coretest.DuplicateTestSetup(t, "snapkeys")
	_ = core.WriteFileDefault(core.WorkPath(core.InstancesWord, internal, core.ComposeFilename), []byte(coretest.SecretsTestCompose))
	override := core.WorkPath(core.InstancesWord, internal, core.OrcComposeFilename)
	if err := core.WriteFileDefault(override, []byte(secretsTestOverride)); err != nil {
		t.Fatal(err)
	}
	set, err := TakeSnapshot("snapkeys", core.PortionDB)
	if err != nil {
		t.Fatalf("TakeSnapshot failed: %v", err)
	}
	if set.Secrets != SecretsPathForDump(set.DB) {
		t.Fatalf("secrets file %q, want it next to the dump %q", set.Secrets, set.DB)
	}
	info, err := os.Stat(set.Secrets)
	if err != nil || info.Mode().Perm() != core.SnapshotFileMode {
		t.Fatalf("secrets file: %v, mode %v; want mode %o", err, info, core.SnapshotFileMode)
	}
	got, err := LoadBackupSecrets(set.Secrets)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{SecretKeyBase: "base123", SecretOTPKey: "OTPKEY234", SecretConverterKey: "conv345"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
}

func TestLoadBackupSecrets_RejectsGarbage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "bad.secrets.env")
	if err := os.WriteFile(p, []byte("# comment\nhalfOfAKey\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err := LoadBackupSecrets(p)
	if err == nil || !strings.Contains(err.Error(), "line 2 is not a KEY=value line") {
		t.Fatalf("expected a KEY=value error, got %v", err)
	}
	if strings.Contains(err.Error(), "halfOfAKey") {
		t.Errorf("the error shows a line of the keys file: %v", err)
	}
}
