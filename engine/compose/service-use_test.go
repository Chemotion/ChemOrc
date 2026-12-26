package compose

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
)

func statusOf(t *testing.T, instName, service string) ServiceStatus {
	t.Helper()
	services, err := ListInstanceServices(instName)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range services {
		if s.Name == service {
			return s
		}
	}
	t.Fatalf("no %s", service)
	return ServiceStatus{}
}

// A service from another server has no container here, off takes the address
// from the ELN, and on brings the same address back.
func TestServiceFromAnotherServer(t *testing.T) {
	const address = "https://spectra.example.org/api/"
	for _, c := range []struct{ service, file, address, written string }{
		{"spectra", "config/spectra.yml", address, address},
		{"pdftext", sdsFile, "http://nas:8080", "http://nas:8080/"},
		{"ketchersvc", "config/ketcher_service.yml", "https://k.example.org", "https://k.example.org/render/"},
	} {
		t.Run(c.service, func(t *testing.T) {
			instName, internal := elnLinkInstance(t)
			res, err := SetServiceUse(instName, c.service, ServiceUse{core.ServiceElsewhere, c.address})
			if err != nil || !res.ElnFileChanged || len(res.Warnings) != 0 || res.Address != c.written {
				t.Fatalf("%+v, %v", res, err)
			}
			if got := statusOf(t, instName, c.service); got.Enabled || got.Source != core.ServiceElsewhere || got.Address != c.written || got.Unused {
				t.Errorf("elsewhere: %+v", got)
			}
			if !strings.Contains(pullin(internal, c.file), c.written) {
				t.Errorf("the ELN is not told:\n%s", pullin(internal, c.file))
			}
			for range 2 { // twice: the second changes nothing
				if _, err = ToggleService(instName, c.service, false); err != nil {
					t.Fatal(err)
				}
			}
			if got := statusOf(t, instName, c.service); got.Source != core.ServiceOff || got.Address != c.written {
				t.Errorf("off: %+v", got)
			}
			if strings.Contains(pullin(internal, c.file), c.written) {
				t.Error("the ELN still has the address")
			}
			if _, err = ToggleService(instName, c.service, true); err != nil {
				t.Fatal(err)
			}
			if got := statusOf(t, instName, c.service); got.Enabled || got.Source != core.ServiceElsewhere || got.Address != c.written {
				t.Errorf("on again: %+v", got)
			}
			// back to the container, and that is remembered
			if _, err = SetServiceUse(instName, c.service, ServiceUse{Source: core.ServiceHere}); err != nil {
				t.Fatal(err)
			}
			for _, on := range []bool{false, true} {
				if _, err = ToggleService(instName, c.service, on); err != nil {
					t.Fatal(err)
				}
			}
			if got := statusOf(t, instName, c.service); !got.Enabled || got.Source != core.ServiceHere || got.Address != "" {
				t.Errorf("here: %+v", got)
			}
		})
	}
}

// An address written into the ELN's file by hand is seen, with the container
// that runs for nothing; turning the service off keeps the address.
func TestAddressWrittenByHand(t *testing.T) {
	for name, content := range map[string]string{
		"new keys":    "shared:\n  :chemspectra:\n    :url: http://spectra.example.org:4000\n",
		"former keys": "production:\n  :url: spectra.example.org\n  :port: 4000\n",
	} {
		t.Run(name, func(t *testing.T) {
			instName, internal := elnLinkInstance(t)
			path := core.WorkPath(core.InstancesWord, internal, core.PullinFolder, "config/spectra.yml")
			if err := os.MkdirAll(core.WorkPath(core.InstancesWord, internal, core.PullinFolder, "config"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := core.WriteFileDefault(path, []byte(content)); err != nil {
				t.Fatal(err)
			}
			got := statusOf(t, instName, "spectra")
			if !got.Enabled || !got.Unused || got.Source != core.ServiceElsewhere || got.Address != "http://spectra.example.org:4000" {
				t.Errorf("by hand: %+v", got)
			}
			if _, err := ToggleService(instName, "spectra", false); err != nil {
				t.Fatal(err)
			}
			if got = statusOf(t, instName, "spectra"); got.Source != core.ServiceOff || got.Address != "http://spectra.example.org:4000" {
				t.Errorf("off: %+v\n%s", got, pullin(internal, "config/spectra.yml"))
			}
		})
	}
}

// A change of the ELN's file that fails halfway is out of the configuration
// file as well, where the keys changed before it are recorded.
func TestAHalfDoneChangeIsNotRecorded(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	const byHand = "production:\n  :url: spectra.example.org\n  :port: 4000\n"
	path := core.WorkPath(core.InstancesWord, internal, core.PullinFolder, "config/spectra.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(path, []byte(byHand)); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	// a key set with chemOrc is recorded, so that a delete changes the record
	kind, _ := config.ConfigKindForFilename("config/spectra.yml")
	if _, err := config.SetStructuredConfigValue(instName, kind, "port", "4001", ""); err != nil {
		t.Fatal(err)
	}
	content := pullin(internal, "config/spectra.yml")
	before, err := os.ReadFile(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	reads, during := 0, ""
	image := config.ImageFileReader // elnLinkInstance puts the real one back
	config.ImageFileReader = func(inst, name string) (string, bool, error) {
		if reads++; reads == 3 { // the two former keys are done
			b, _ := os.ReadFile(core.Conf.ConfigFileUsed())
			during = string(b)
			return "", false, coretest.ErrStubFailed
		}
		return image(inst, name)
	}

	if _, err := SetServiceUse(instName, "spectra", ServiceUse{Source: core.ServiceHere}); err == nil {
		t.Fatal("expected the failed edit to be an error")
	}
	if during == string(before) || during == "" {
		t.Fatal("the first edits recorded nothing: the test shows nothing")
	}
	after, err := os.ReadFile(core.Conf.ConfigFileUsed())
	if err != nil || string(after) != string(before) {
		t.Errorf("the configuration file keeps the half-done change (%v):\n%s\nwas:\n%s", err, after, before)
	}
	if got := pullin(internal, "config/spectra.yml"); got != content {
		t.Errorf("the ELN's file: %q", got)
	}
}

// msconvert has no address: it follows spectra.
func TestTheCompanionFollows(t *testing.T) {
	instName, _ := elnLinkInstance(t)
	if _, err := SetServiceUse(instName, "spectra", ServiceUse{core.ServiceElsewhere, "https://s.example.org"}); err != nil {
		t.Fatal(err)
	}
	details, err := ListServiceDetails(instName)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range details {
		if d.Name == "msconvert" && (d.Enabled || d.Source != core.ServiceElsewhere) {
			t.Errorf("msconvert: %+v", d.ServiceStatus)
		}
	}
}

// Every address ends in "/", Ketcher's in "/render/".
func TestServiceAddressForm(t *testing.T) {
	for _, c := range []struct{ service, address, want string }{
		{"converter", "https://c.example.org", "https://c.example.org/"},
		{"converter", " https://c.example.org/ ", "https://c.example.org/"},
		{"indigo_service", "http://i.example.org:8080/a%2Fb", "http://i.example.org:8080/a%2Fb/"},
		{"spectra", "https://s.example.org/api", "https://s.example.org/api/"},
		{"pdftext", "https://p.example.org", "https://p.example.org/"},
		{"ketchersvc", "https://k.example.org", "https://k.example.org/render/"},
		{"ketchersvc", "https://k.example.org/", "https://k.example.org/render/"},
		{"ketchersvc", "https://k.example.org/render", "https://k.example.org/render/"},
		{"ketchersvc", "https://k.example.org/render/", "https://k.example.org/render/"},
		{"ketchersvc", "https://k.example.org/tools", "https://k.example.org/tools/render/"},
		{"ketchersvc", "https://k.example.org/prerender", "https://k.example.org/prerender/render/"},
		{"converter", "c.example.org", ""},
		{"converter", "c.example.org:4000/", ""},
		{"ketchersvc", "k.example.org/render", ""},
	} {
		got, err := ServiceAddressForm(c.service, c.address)
		if got != c.want || (err == nil) != (c.want != "") {
			t.Errorf("%s %q: %q, %v; want %q", c.service, c.address, got, err, c.want)
		}
	}
}

func TestAddressesThatCantBe(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	for _, address := range []string{"", "spectra.example.org", "ftp://x.org", "https://u:secret@x.org", "https://x.org/?a=1", "https://x.org/?", "https://x.org:70000", "http://localhost:4000", "http://127.0.0.1:4000", "http://spectra.:4000/", "http://spectra:4000/", "http://" + internal + "-spectra-1:4000"} {
		_, err := SetServiceUse(instName, "spectra", ServiceUse{core.ServiceElsewhere, address})
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("%q: %v", address, err)
		}
	}
	if _, err := SetServiceUse(instName, "msconvert", ServiceUse{core.ServiceElsewhere, "https://x.org"}); err == nil {
		t.Error("msconvert took an address")
	}
	if _, err := SetServiceUse(instName, "eln", ServiceUse{Source: core.ServiceOff}); err == nil {
		t.Error("eln went off")
	}
}

// The ELN of an instance made without some services is told so.
func TestSyncElnFilesOfANewInstance(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	core.SetServiceModel(instName, "pdftext", core.ServiceModel{})
	SyncElnFiles(instName)
	if !strings.Contains(pullinSds(internal), ":url: ''") {
		t.Errorf("pdftext was left out:\n%s", pullinSds(internal))
	}
	if got := pullin(internal, "config/spectra.yml"); got != "" {
		t.Errorf("spectra is on, but its file was written:\n%s", got)
	}
}

// "No value" survives an upgrade, which makes the file again from its record.
func TestNoValueSurvivesARebuild(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	if _, err := ToggleService(instName, "spectra", false); err != nil {
		t.Fatal(err)
	}
	if _, err := config.RebuildPulledInConfigs(instName, nil); err != nil {
		t.Fatal(err)
	}
	if got := pullin(internal, "config/spectra.yml"); !strings.Contains(got, ":url: ~") {
		t.Errorf("rebuilt:\n%s", got)
	}
}

func TestProbeService(t *testing.T) {
	instName, _ := elnLinkInstance(t)
	origStates := serviceStates
	t.Cleanup(func() { serviceStates = origStates })
	state := "running"
	serviceStates = func(string) (map[string]ServiceRuntime, error) {
		return map[string]ServiceRuntime{core.PrimaryService: {State: state}}, nil
	}
	orig := core.ExecCommandDir
	t.Cleanup(func() { core.ExecCommandDir = orig })
	exit := func(code int) error { return &core.OpError{ExitCode: code} }
	for name, c := range map[string]struct {
		service, address, asks, out string
		err                         error
		state, text                 string
	}{
		"ping":              {"spectra", "https://s.example.org/", "https://s.example.org/ping", "pong\n200", nil, CheckWorks, ""},
		"a picture":         {"ketchersvc", "https://k.example.org/render", "https://k.example.org/render", `{"svg":"<svg/>"}` + "\n200", nil, CheckWorks, ""},
		"no picture":        {"ketchersvc", "https://k.example.org/render", "", "<html>\n200", nil, CheckAnswers, "HTTP 200"},
		"version":           {"indigo_service", "http://i:80/", "http://i:80/v2/indigo/info", `{"Indigo":{}}` + "\n200", nil, CheckWorks, ""},
		"another page":      {"pdftext", "http://p:8080", "http://p:8080/health", "\n404", nil, CheckAnswers, "HTTP 404"},
		"its own error":     {"spectra", "http://s", "", "\n502", nil, CheckFails, "HTTP 502"},
		"unknown name":      {"spectra", "http://s", "", "\n000", exit(6), CheckFails, "name"},
		"certificate":       {"spectra", "https://s", "", "\n000", exit(60), CheckFails, "certificate"},
		"no eln to ask it":  {"spectra", "http://s", "", "", exit(1), CheckUnknown, ""},
		"no line end":       {"spectra", "http://s", "", "200", nil, CheckUnknown, ""},
		"a file by hand":    {"spectra", "file:///etc/passwd", "", "pong\n200", nil, CheckFails, "has to start with"},
		"an option by hand": {"spectra", "-o/shared/x", "", "pong\n200", nil, CheckFails, "has to start with"},
		// as the ELN has it, not as it would be right
		"no start":           {"converter", "c.example.org/", "", `{"status":1}` + "\n200", nil, CheckFails, "has to start with"},
		"no end, converter":  {"converter", "https://c.example.org", "", `{"status":1}` + "\n200", nil, CheckFails, "has to end in"},
		"no end, indigo":     {"indigo_service", "http://i", "", `{"Indigo":{}}` + "\n200", nil, CheckFails, "has to end in"},
		"this computer":      {"converter", "http://127.0.0.1:3000", "", `{"status":1}` + "\n200", nil, CheckUnknown, "can't be checked"},
		"no page of ketcher": {"ketchersvc", "https://k.example.org/", "https://k.example.org/", "\n404", nil, CheckAnswers, "HTTP 404"},
		"no address at all":  {"msconvert", "http://m", "", "", nil, CheckUnknown, ""},
	} {
		t.Run(name, func(t *testing.T) {
			asked := ""
			core.ExecCommandDir = func(_ string, _ io.Reader, _ string, args ...string) ([]byte, error) {
				asked = args[len(args)-1]
				if args[len(args)-2] != "--" || !slices.Contains(args, "--globoff") {
					t.Errorf("curl may read the address as something else: %q", args)
				}
				return []byte(c.out), c.err
			}
			got := ProbeService(instName, c.service, c.address)
			if got.State != c.state || !strings.Contains(got.Text, c.text) || (c.asks != "" && asked != c.asks) {
				t.Errorf("%+v, asked %q", got, asked)
			}
		})
	}
	state = "exited"
	if got := ProbeService(instName, "spectra", "http://s"); got.State != CheckUnknown {
		t.Errorf("asked by an ELN that is off: %+v", got)
	}
}

// The log does not repeat a password or secret the ELN's error names.
func TestRailsErrorsInTheLogHaveNoSecrets(t *testing.T) {
	err := withoutSecrets(errors.New("bad value s3cret for boss"), []byte(`{"user":"boss","settings":[{"client_secret":"s3cret"}]}`))
	if got := err.Error(); got != "bad value <hidden> for boss" {
		t.Error(got)
	}
}

// A login in an address written by hand stays out of chem_orc.yml when the
// service goes off.
func TestOffForgetsTheLoginOfAnAddress(t *testing.T) {
	instName, internal := elnLinkInstance(t)
	path := core.WorkPath(core.InstancesWord, internal, core.PullinFolder, "config/spectra.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := core.WriteFileDefault(path, []byte("shared:\n  :chemspectra:\n    :url: http://someone:hidden-pw@spectra.example.org:4000\n")); err != nil {
		t.Fatal(err)
	}
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	res, err := ToggleService(instName, "spectra", false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(res.Warnings, " "), "user name or password") {
		t.Errorf("not said: %v", res.Warnings)
	}
	if got := statusOf(t, instName, "spectra"); got.Address != "http://spectra.example.org:4000" {
		t.Errorf("remembered: %q", got.Address)
	}
	saved, err := os.ReadFile(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "hidden-pw") || strings.Contains(strings.Join(res.Warnings, " "), "hidden-pw") {
		t.Error("the password is in the configuration file or in the warning")
	}
}

func TestWithoutLogin(t *testing.T) {
	for _, tc := range []struct {
		address, bare string
		held          bool
	}{
		{"", "", false},
		{"http://spectra.example.org:4000/x@y", "http://spectra.example.org:4000/x@y", false},
		{"10.0.0.1:4000", "10.0.0.1:4000", false},
		{"http://u:p@spectra.example.org/a", "http://spectra.example.org/a", true},
		{"http://u:p@w@spectra.example.org", "http://spectra.example.org", true},
		{"http://u:%zz@spectra.example.org", "http://spectra.example.org", true},
		{"http://u:p/w@spectra.example.org", "", true},
		{"u:p@spectra.example.org:4000", "spectra.example.org:4000", true},
	} {
		if bare, held := withoutLogin(tc.address); bare != tc.bare || held != tc.held {
			t.Errorf("%q: %q, %v", tc.address, bare, held)
		}
	}
}
