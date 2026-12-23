package core

import (
	"slices"
	"strings"
	"testing"
)

// The reserved names are compared without regard to case,
// with the retired- prefix; every companion's name is reserved, a third
// one's too.
func TestReservedNames(t *testing.T) {
	coreTestFixture(t)
	withCompanion(t, &Companion{Name: "testcompanion", Folder: "testcompanion", ComposeFile: ComposeFilename, Component: "testcompanion"})
	want := []string{
		"instances", "from-backup", "proxy", "dozzle", "backup", "archive", "logs", "payload", "orc", "chemorc", "system", "all", "default", "latest", "none", "selected", "retired-",
		"traefik", "nginx", "apache", "certbot", "goaccess", "pgadmin", "webdav", "sftp", "callhome", "telemetry",
		"shuttle", "shuttlebuilder", "drop", "inbox",
		"services", "workbench", "browse", "spectra", "agent", "lab", "python", "pynb", "ipynb", "notebook", "mcp", "api", "auth", "desktop", "mobile", "local-ai", "openstats", "tlcrf",
		"ketcher", "nmrium", "chemspectra", "chemconverter", "converter", "chemscanner", "smartadd", "chemobile", "chemassistent", "assistant", "chemcrate",
	}
	var listed []string
	for _, group := range ReservedInstanceNames {
		listed = append(listed, group.Names...)
	}
	slices.Sort(listed)
	sortedWant := slices.Clone(want)
	slices.Sort(sortedWant)
	if !slices.Equal(listed, sortedWant) {
		t.Errorf("ReservedInstanceNames %v, want %v", listed, sortedWant)
	}
	for _, name := range []string{"dozzle", "Dozzle", "PROXY", "retired-main-20261207", "Retired-x", "local-ai", "testcompanion", "TestCompanion"} {
		if ReservedNameReason(name) == "" {
			t.Errorf("%q is not reserved", name)
		}
		if err := ReservedNameError(name); err == nil || !strings.Contains(err.Error(), "reserved") {
			t.Errorf("ReservedNameError(%q) = %v", name, err)
		}
	}
	for _, name := range []string{"main", "dozzle2", "myproxy", "retired", "eln-test", "all-of-us"} {
		if reason := ReservedNameReason(name); reason != "" {
			t.Errorf("%q is reserved: %s", name, reason)
		}
	}
	for _, c := range []*Companion{ProxyCompanion, DozzleCompanion} {
		if ReservedNameReason(c.Name) == "" {
			t.Errorf("companion %s is not reserved", c.Name)
		}
	}
}

// A new instance's name: the old rules (characters, case, taken) and the
// reserved names; the refusal is logged as a decision.
func TestNewInstanceNameValidate(t *testing.T) {
	coreTestFixture(t)
	Conf.Set(JoinKey(InstancesWord, "main", "name"), "main-12345678")
	for name, want := range map[string]string{
		"new":      "",
		"":         "empty",
		"a.b":      "`.`",
		"Main2":    "uppercase",
		"main":     "taken",
		"dozzle":   "reserved",
		"retired-": "reserved",
		"nmrium":   "reserved",
	} {
		err := NewInstanceNameValidate(name)
		switch {
		case want == "" && err != nil:
			t.Errorf("%q refused: %v", name, err)
		case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
			t.Errorf("%q: %v, want an error with %q", name, err, want)
		}
	}
	buf, _ := captureLog(t)
	if err := RefuseReservedName("Dozzle", "test"); err == nil {
		t.Fatal("Dozzle accepted")
	}
	if line := buf.String(); !strings.Contains(line, `"decision":"reserved name"`) || !strings.Contains(line, `"choice":"refused"`) || !strings.Contains(line, `"name":"Dozzle"`) {
		t.Errorf("no decision line: %s", line)
	}
	if err := RefuseReservedName("main2", "test"); err != nil {
		t.Errorf("main2 refused: %v", err)
	}
}

// Existing instances with a reserved name are listed for the warning, but
// not the retired ones chemOrc named itself.
func TestReservedInstancesInUse(t *testing.T) {
	coreTestFixture(t)
	Conf.Set(JoinKey(InstancesWord, "main", "name"), "main-1")
	Conf.Set(JoinKey(InstancesWord, "dozzle", "name"), "dozzle-1")
	Conf.Set(JoinKey(InstancesWord, "python", "name"), "python-1")
	Conf.Set(JoinKey(InstancesWord, "retired-main-20261207", "name"), "main-0")
	Conf.Set(JoinKey(InstancesWord, "retired-main-20261207", RetiredKey), map[string]any{"since": "2026-12-07", "replaced_by": "main"})
	names, reasons := ReservedInstancesInUse()
	if !slices.Equal(names, []string{"dozzle", "python"}) || len(reasons) != 2 {
		t.Errorf("ReservedInstancesInUse = %v, %v", names, reasons)
	}
}

// A name taken in this work folder may still be the name of a duplicate on
// another host: the form check leaves that to the chemOrc there.
func TestInstanceNameFormIgnoresLocalInstances(t *testing.T) {
	coreTestFixture(t)
	Conf.Set(JoinKey(InstancesWord, "alpha", "name"), "alpha-a1b2c3")
	if NewInstanceNameValidate("alpha") == nil {
		t.Error("a name taken here passed the check for a new instance here")
	}
	if err := InstanceNameFormValidate("alpha"); err != nil {
		t.Errorf("a well-formed name taken only here: %v", err)
	}
	if InstanceNameFormValidate("Alpha") == nil || InstanceNameFormValidate("a/b") == nil {
		t.Error("the form check accepted a malformed name")
	}
}
