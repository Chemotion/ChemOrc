package engine

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
	composepkg "github.com/Chemotion/chemOrc/engine/compose"
	"go.yaml.in/yaml/v3"
)

// The one-off commands run in the eln service, so the override has
// no executor service: a fresh one gets none, and one that an older chemOrc or
// chemCLI 0.2 wrote loses it on regeneration. eln keeps what the executor
// had: CONFIG_ROLE, RUBYOPT, the secrets and PUBLIC_URL.
func TestWriteOverrideCompose_NoExecutorService(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "fresh", "name"), "fresh-123")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "fresh", "accessAddress"), "http://localhost:4000")
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "fresh-123")
	if err := os.MkdirAll(instDir, 0755); err != nil {
		t.Fatal(err)
	}
	compose := `services:
  db:
    image: complat/chemotion:db-4.0.1
  eln:
    image: complat/chemotion:eln-4.0.2
    environment:
      - CONFIG_ROLE=eln
      - RUBYOPT=-W0
    volumes:
      - ./shared/backup:/backup
      - chemotion:/chemotion/app
  worker:
    image: complat/chemotion:eln-4.0.2
`
	if err := os.WriteFile(core.JoinPath(instDir, core.ComposeFilename), []byte(compose), 0644); err != nil {
		t.Fatal(err)
	}
	overridePath := core.JoinPath(instDir, core.OrcComposeFilename)
	details := map[string]string{"name": "fresh-123", "accessAddress": "http://localhost:4000"}

	type override struct {
		Services map[string]struct {
			Labels      []string `yaml:"labels"`
			Environment []string `yaml:"environment"`
		} `yaml:"services"`
	}
	check := func(pass string) {
		t.Helper()
		raw, err := os.ReadFile(overridePath)
		if err != nil {
			t.Fatalf("read override: %v", err)
		}
		var o override
		if err := yaml.Unmarshal(raw, &o); err != nil {
			t.Fatalf("parse override: %v", err)
		}
		if _, ok := o.Services["executor"]; ok || strings.Contains(string(raw), "executor") {
			t.Errorf("%s: the override still has an executor service:\n%s", pass, raw)
		}
		env := strings.Join(o.Services["eln"].Environment, "\n")
		for _, want := range []string{"PUBLIC_URL=", "SECRET_KEY_BASE=", "OTP_SECRET_KEY="} {
			if !strings.Contains(env, want) {
				t.Errorf("%s: eln lacks %s: %v", pass, want, o.Services["eln"].Environment)
			}
		}
		if len(o.Services["eln"].Labels) == 0 {
			t.Errorf("%s: eln lost its labels", pass)
		}
	}

	// A fresh override, written twice
	for _, pass := range []string{"first write (instance new)", "second write (first start)"} {
		if err := composepkg.WriteOverrideCompose("fresh", details); err != nil {
			t.Fatalf("%s: %v", pass, err)
		}
		check(pass)
	}

	// An old override (an executor with the secrets, as chemOrc 0.3 or
	// chemCLI 0.2 wrote it) loses the executor and keeps eln's secret.
	old := `name: fresh-123
services:
  executor:
    image: complat/chemotion:eln-4.0.2
    volumes:
      - ./shared/backup:/backup
    environment:
      - CONFIG_ROLE=eln
      - RUBYOPT=-W0
      - SECRET_KEY_BASE=keepme
    depends_on:
      - db
    profiles:
      - execution
  eln:
    environment:
      - SECRET_KEY_BASE=keepme
`
	if err := os.WriteFile(overridePath, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	if err := composepkg.WriteOverrideCompose("fresh", details); err != nil {
		t.Fatal(err)
	}
	check("old override")
	raw, _ := os.ReadFile(overridePath)
	if !strings.Contains(string(raw), "SECRET_KEY_BASE=keepme") {
		t.Errorf("regeneration lost eln's existing secret:\n%s", raw)
	}
}

// The one-off argv: golden for the helper, and a restore pauses only eln and
// worker (the one-off is a separate `run` container, not paused).
func TestElnOneOffArgv(t *testing.T) {
	for _, tc := range []struct {
		flags []string
		cmd   []string
		want  string
	}{
		{nil, []string{"chemotion", "backup"}, "compose run --rm --no-deps --cap-add DAC_OVERRIDE eln chemotion backup"},
		{[]string{"-e", "BACKUP_WHAT=db"}, []string{"chemotion", "backup"}, "compose run --rm --no-deps --cap-add DAC_OVERRIDE -e BACKUP_WHAT=db eln chemotion backup"},
		{[]string{"-T"}, []string{"chemotion", "patch", "list"}, "compose run --rm --no-deps --cap-add DAC_OVERRIDE -T eln chemotion patch list"},
		{[]string{"--entrypoint", "/bin/bash"}, []string{"-c", "true"}, "compose run --rm --no-deps --cap-add DAC_OVERRIDE --entrypoint /bin/bash eln -c true"},
	} {
		got := strings.Join(composepkg.ElnOneOffArgv(tc.flags, tc.cmd...), " ")
		if got != tc.want {
			t.Errorf("got %q, want %q", got, tc.want)
		}
		if strings.Contains(got, "--service-ports") {
			t.Errorf("a one-off must not publish ports: %q", got)
		}
	}
	if got := strings.Join(backup.RestorePausedServices, " "); got != "eln worker" {
		t.Errorf("a restore pauses %q, want eln worker only", got)
	}
}

// TestWriteOverrideCompose_DryRunWritesNothing: no override file
// and no shared/log folder under --dry-run.
func TestWriteOverrideCompose_DryRunWritesNothing(t *testing.T) {
	coretest.CoreTestFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "dry", "name"), "dry-123")
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "dry-123")
	if err := os.MkdirAll(instDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.JoinPath(instDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: x\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := composepkg.WriteOverrideCompose("dry", map[string]string{"name": "dry-123"}); err != nil {
		t.Fatalf("dry-run WriteOverrideCompose: %v", err)
	}
	for _, p := range []string{core.OrcComposeFilename, "shared"} {
		if exists, _ := core.PathExists(core.JoinPath(instDir, p)); exists {
			t.Errorf("dry-run wrote %s", p)
		}
	}
}
