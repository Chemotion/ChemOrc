package compose

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"go.yaml.in/yaml/v3"
)

// privUpstream is a compose.yml with the services of the payload (images
// don't matter here).
const privUpstream = "services:\n  dbupgrade:\n    image: u\n  db:\n    image: d\n  msconvert:\n    image: m\n  spectra:\n    image: s\n" +
	"  worker:\n    image: e\n  eln:\n    image: e\n  ketchersvc:\n    image: k\n  converter:\n    image: c\n  pdftext:\n    image: p\n    cap_drop:\n      - ALL\n" +
	"  indigo_service:\n    image: i\n"

// privInstance registers "priv" (folder priv-1) with compose.yml, an orc
// file (orc) and the admin's file (admin, unless "-"), with chem_orc.yml
// written, and returns the admin file's path.
func privInstance(t *testing.T, orc, admin string) string {
	t.Helper()
	coretest.CoreTestFixture(t)
	files := map[string]string{core.ComposeFilename: privUpstream, core.OrcComposeFilename: orc}
	if admin != "-" {
		files[core.AdminComposeFilename] = admin
	}
	clashInstance(t, "priv", files)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	return core.WorkPath(core.InstancesWord, "priv-1", core.AdminComposeFilename)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// orcServices decodes the services of the instance's compose.orc.yml.
func orcServices(t *testing.T, adminFile string) map[string]map[string]any {
	t.Helper()
	content := readFile(t, filepath.Join(filepath.Dir(adminFile), core.OrcComposeFilename))
	var file struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	// Compose's own tags mean nothing to a plain decoder
	plain := strings.NewReplacer(" !reset", "", " !override", "").Replace(content)
	if err := yaml.Unmarshal([]byte(plain), &file); err != nil {
		t.Fatalf("not valid YAML: %v\n%s", err, content)
	}
	return file.Services
}

func caps(v any) []string {
	var out []string
	list, _ := v.([]any)
	for _, item := range list {
		out = append(out, item.(string))
	}
	return out
}

func setPriv(t *testing.T, level string) (PrivilegesState, bool) {
	t.Helper()
	state, changed, err := SetPrivileges("priv", level)
	if err != nil {
		t.Fatalf("SetPrivileges(%s): %v", level, err)
	}
	return state, changed
}

func writeOrc(t *testing.T) {
	t.Helper()
	if err := WriteOverrideCompose("priv", map[string]string{"name": "priv-1", "accessAddress": "http://localhost"}); err != nil {
		t.Fatal(err)
	}
}

// Minimal writes each service's keys into compose.orc.yml and records the
// level; standard takes them out again. compose.override.yml is never
// written.
func TestPrivilegesGoIntoTheOrcFile(t *testing.T) {
	path := privInstance(t, "services: {}\n", core.AdminComposeContent)
	state, changed := setPriv(t, core.PrivilegesMinimal)
	if !changed || state.Level != core.PrivilegesMinimal || core.InstancePrivileges("priv") != core.PrivilegesMinimal {
		t.Fatalf("changed %v, state %+v, recorded %q", changed, state, core.InstancePrivileges("priv"))
	}
	services := orcServices(t, path)
	if got := caps(services["db"]["cap_add"]); !slices.Equal(got, []string{"DAC_OVERRIDE", "SETGID", "SETUID"}) {
		t.Errorf("db cap_add = %v", got)
	}
	if got := caps(services["dbupgrade"]["cap_add"]); len(got) != 5 {
		t.Errorf("dbupgrade cap_add = %v", got)
	}
	if got := caps(services["eln"]["cap_drop"]); !slices.Equal(got, []string{"ALL"}) || !slices.Equal(caps(services["eln"]["cap_add"]), []string{"DAC_OVERRIDE"}) {
		t.Errorf("eln cap_drop = %v, cap_add = %v", got, services["eln"]["cap_add"])
	}
	if got := caps(services["eln"]["security_opt"]); !slices.Equal(got, []string{core.PrivilegesNoNewPrivileges}) {
		t.Errorf("eln security_opt = %v", got)
	}
	if _, ok := services["pdftext"]["cap_drop"]; ok {
		t.Error("pdftext is hardened in compose.yml already, yet compose.orc.yml lists it")
	}
	if !slices.Contains(state.Services, "eln") || slices.Contains(state.Services, "pdftext") || len(state.Warnings) != 0 || len(state.AdminKeys) != 0 {
		t.Errorf("state %+v", state)
	}
	if readFile(t, path) != core.AdminComposeContent {
		t.Errorf("minimal wrote %s:\n%s", core.AdminComposeFilename, readFile(t, path))
	}
	// again: nothing changes
	if _, changed := setPriv(t, core.PrivilegesMinimal); changed {
		t.Error("a second minimal changed something")
	}
	if _, changed := setPriv(t, core.PrivilegesStandard); !changed {
		t.Fatal("standard changed nothing")
	}
	for name, svc := range orcServices(t, path) {
		for _, key := range privilegeKeys {
			if _, ok := svc[key]; ok {
				t.Errorf("standard left %s.%s", name, key)
			}
		}
	}
	if up, ok := orcServices(t, path)["dbupgrade"]; ok && len(up) != 1 {
		t.Errorf("standard left more than its labels of dbupgrade: %v", up)
	}
	if st, _ := ReadPrivileges("priv"); st.Level != core.PrivilegesStandard || core.InstancePrivileges("priv") != core.PrivilegesStandard || len(st.Services) != 0 {
		t.Errorf("state %+v", st)
	}
	if readFile(t, path) != core.AdminComposeContent {
		t.Errorf("standard wrote %s", core.AdminComposeFilename)
	}
}

// A service turned off gets no keys (Compose would bring it back without
// an image), and gets them back when it is turned on.
func TestPrivilegesFollowAServiceTurnedOff(t *testing.T) {
	path := privInstance(t, "services: {}\n", core.AdminComposeContent)
	stubComposeRm(t, nil)
	setPriv(t, core.PrivilegesMinimal)
	if err := ConfigureService("priv", "converter", false); err != nil {
		t.Fatal(err)
	}
	orc := readFile(t, filepath.Join(filepath.Dir(path), core.OrcComposeFilename))
	if !strings.Contains(orc, "converter: !reset null") {
		t.Fatalf("converter is not off:\n%s", orc)
	}
	if st, _ := ReadPrivileges("priv"); slices.Contains(st.Services, "converter") || !slices.Contains(st.Services, "eln") {
		t.Errorf("services after turning converter off: %v", st.Services)
	}
	if err := ConfigureService("priv", "converter", true); err != nil {
		t.Fatal(err)
	}
	if st, _ := ReadPrivileges("priv"); !slices.Contains(st.Services, "converter") {
		t.Errorf("services after turning converter on: %v", st.Services)
	}
	if got := caps(orcServices(t, path)["converter"]["cap_add"]); !slices.Equal(got, []string{"DAC_OVERRIDE"}) {
		t.Errorf("converter cap_add = %v", got)
	}
}

// The admin's own keys are named. Compose adds their list entries to
// chemOrc's; only !override and !reset take something away, which warns.
func TestPrivilegesAdminKeysAreMergedAndNamed(t *testing.T) {
	admin := "services:\n  indigo_service:\n    cap_add:\n      - NET_ADMIN\n  db:\n    cap_drop: !reset []\n" +
		"  eln:\n    security_opt: !override []\n  dbupgrade:\n    cap_add: !override [CHOWN]\n  worker:\n    cap_add: []\n"
	path := privInstance(t, "services: {}\n", admin)
	state, _ := setPriv(t, core.PrivilegesMinimal)
	for _, key := range []string{"indigo_service.cap_add", "db.cap_drop", "eln.security_opt", "dbupgrade.cap_add", "worker.cap_add"} {
		if !slices.Contains(state.AdminKeys, key) {
			t.Errorf("admin keys %v lack %s", state.AdminKeys, key)
		}
	}
	joined := strings.Join(state.Warnings, "\n")
	for _, want := range []string{"db keeps the image's capabilities", "eln may gain new privileges", "dbupgrade drops every capability but lacks DAC_OVERRIDE, FOWNER, SETGID, SETUID"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q:\n%s", want, joined)
		}
	}
	for _, unwanted := range []string{"indigo_service", "worker"} {
		if strings.Contains(joined, unwanted) {
			t.Errorf("a plain list adds to chemOrc's, yet %s is warned about:\n%s", unwanted, joined)
		}
	}
	if len(state.Warnings) != 3 {
		t.Errorf("warnings %q", state.Warnings)
	}
	if readFile(t, path) != admin {
		t.Error("the admin's file changed")
	}
}

// The admin's whole service !override replaces chemOrc's keys too.
func TestPrivilegesAdminServiceOverride(t *testing.T) {
	privInstance(t, "services: {}\n", "services:\n  ketchersvc: !override\n    image: k\n")
	state, _ := setPriv(t, core.PrivilegesMinimal)
	if len(state.Warnings) != 2 || !strings.Contains(state.Warnings[0], "ketchersvc keeps the image's capabilities") {
		t.Errorf("warnings %q", state.Warnings)
	}
}

// A write of the orc file leaves the admin's file alone.
func TestPrivilegesLeaveTheAdminFile(t *testing.T) {
	admin := "services:\n  db:\n    cap_add: [SYS_PTRACE]\n"
	path := privInstance(t, "services: {}\n", admin)
	writeOrc(t)
	setPriv(t, core.PrivilegesMinimal)
	writeOrc(t)
	if readFile(t, path) != admin {
		t.Errorf("changed:\n%s", readFile(t, path))
	}
}

// A dry run writes nothing.
func TestPrivilegesDryRunWritesNothing(t *testing.T) {
	path := privInstance(t, "services: {}\n", core.AdminComposeContent)
	orc := filepath.Join(filepath.Dir(path), core.OrcComposeFilename)
	recorded := core.InstancePrivileges("priv")
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	defer core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)
	if _, changed := setPriv(t, core.PrivilegesMinimal); !changed {
		t.Error("a dry run should report what would change")
	}
	if got := core.InstancePrivileges("priv"); got != recorded {
		t.Errorf("a dry run recorded %q (was %q)", got, recorded)
	}
	if readFile(t, path) != core.AdminComposeContent || readFile(t, orc) != "services: {}\n" {
		t.Error("a dry run wrote a file")
	}
}

// The privilege determination (tools/privileges) tests the keys chemOrc
// writes: PrivilegesCompose is that file, for the services named.
func TestPrivilegesCompose(t *testing.T) {
	out, err := PrivilegesCompose([]string{"db", "eln", "pdftext"})
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Services map[string]map[string]any `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(out), &file); err != nil {
		t.Fatal(err)
	}
	services := file.Services
	if len(services) != 2 || !slices.Equal(caps(services["db"]["cap_add"]), []string{"DAC_OVERRIDE", "SETGID", "SETUID"}) || !slices.Equal(caps(services["eln"]["cap_add"]), []string{"DAC_OVERRIDE"}) {
		t.Errorf("services %v\n%s", services, out)
	}
}

// A copied compose.orc.yml with the keys stands for minimal.
func TestPrivilegesFromOrc(t *testing.T) {
	if got := PrivilegesFromOrc([]byte("services:\n  db:\n    cap_drop: [ALL]\n")); got != core.PrivilegesMinimal {
		t.Errorf("got %s", got)
	}
	if got := PrivilegesFromOrc([]byte("services:\n  db:\n    image: d\n")); got != core.PrivilegesStandard {
		t.Errorf("got %s", got)
	}
}

// The privileges line of a write is info when the keys change against the
// orc file before it, else debug.
func TestPrivilegesDecisionLogLevel(t *testing.T) {
	privInstance(t, "services: {}\n", core.AdminComposeContent)
	levelOfLine := func() string {
		t.Helper()
		buf, _ := coretest.CaptureLog(t)
		writeOrc(t)
		var levels []string
		for _, line := range coretest.LogLines(t, buf) {
			if line["decision"] == "privileges" {
				levels = append(levels, line["level"].(string))
			}
		}
		if len(levels) != 1 {
			t.Fatalf("privileges lines %v", levels)
		}
		return levels[0]
	}
	writeOrc(t) // the first write of the file
	if got := levelOfLine(); got != "debug" {
		t.Errorf("standard again: %s, want debug", got)
	}
	core.SetInstancePrivileges("priv", core.PrivilegesMinimal)
	if got := levelOfLine(); got != "info" {
		t.Errorf("standard to minimal: %s, want info", got)
	}
	if got := levelOfLine(); got != "debug" {
		t.Errorf("minimal again: %s, want debug", got)
	}
	core.SetInstancePrivileges("priv", core.PrivilegesStandard)
	if got := levelOfLine(); got != "info" {
		t.Errorf("minimal to standard: %s, want info", got)
	}
}

// When the level can't be recorded, the instance is as it was: the level in
// memory and compose.orc.yml.
func TestSetPrivilegesRollsBackWhenTheConfigCannotBeWritten(t *testing.T) {
	path := privInstance(t, "services: {}\n", core.AdminComposeContent)
	orcPath := filepath.Join(filepath.Dir(path), core.OrcComposeFilename)
	before := readFile(t, orcPath)
	recorded := core.InstancePrivileges("priv")
	core.Conf.SetConfigFile(filepath.Join(core.WorkDir, "missing-folder", core.DefaultConfigFilepath))

	if _, _, err := SetPrivileges("priv", core.PrivilegesMinimal); err == nil {
		t.Fatal("expected the failed write to be an error")
	}
	if got := core.InstancePrivileges("priv"); got != recorded {
		t.Errorf("the level stayed %q in memory, was %q", got, recorded)
	}
	if after := readFile(t, orcPath); after != before {
		t.Errorf("compose.orc.yml was left changed:\n%s", after)
	}
}
