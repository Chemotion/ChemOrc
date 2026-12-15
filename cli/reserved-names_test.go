package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// Every command that takes a new instance's name refuses a reserved one
// (core.ReservedInstanceNames) with the reason, and makes no instance.
// (A restore by replacement checks --new-name with the same validator; its
// engine refusal is tested in engine.)
func TestReservedNamesRefusedByTheCLI(t *testing.T) {
	defer testSetup(t)()
	dir := t.TempDir()
	db, data := filepath.Join(dir, "x.sql.gz"), filepath.Join(dir, "x.tar.gz")
	for _, f := range []string{db, data} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, args := range map[string][]string{
		"dozzle": {"instance", "new", "fresh", "--name", "dozzle"},
		"proxy":  {"instance", "new", "from-backup", "--name", "proxy", "--db", db, "--data", data},
		"nmrium": {"instance", "new", "duplicate", "local", "--name", "nmrium"},
	} {
		err := runCLI(t, append([]string{"-q"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "reserved name") {
			t.Errorf("%s: err = %v, want the refusal of a reserved name", strings.Join(args, " "), err)
		}
		if slices.Contains(core.AllInstances(), name) {
			t.Errorf("%s made the instance %s", strings.Join(args, " "), name)
		}
	}
	if err := newInstanceValidate("Shuttle"); err == nil || !strings.Contains(err.Error(), "uppercase") {
		t.Errorf("Shuttle: %v", err)
	}
	if err := newInstanceValidate("shuttle"); err == nil || !strings.Contains(err.Error(), "data transfer") {
		t.Errorf("shuttle: %v, want the reason", err)
	}
	if err := newInstanceValidate("retired-x"); err == nil || !strings.Contains(err.Error(), "retired") {
		t.Errorf("retired-x: %v, want the reason", err)
	}
}

// A job on every instance runs an existing instance with a reserved name
// like any other and warns about it once, with one decision line.
func TestAllInstancesWarnOnceAboutReservedNames(t *testing.T) {
	defer testSetup(t)()
	core.Conf.Set(core.JoinKey(core.InstancesWord, "dozzle", "name"), "dozzle-12345678")
	logged, _ := coretest.CaptureLog(t)
	var ran []string
	if err := forEachInstance("snapshot", func(givenName string) error { ran = append(ran, givenName); return nil }); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(ran, "dozzle") {
		t.Errorf("ran %v", ran)
	}
	if n := strings.Count(logged.String(), `"decision":"reserved name"`); n != 1 {
		t.Errorf("%d decision lines, want 1:\n%s", n, logged)
	}
}
