package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
)

// freshCompose is a compose file with every service of the ELN release.
func freshCompose(t *testing.T) string {
	t.Helper()
	text := "services:\n  eln:\n    image: eln:4\n    ports:\n      - \"4000:4000\"\n  worker:\n    image: eln:4\n  db:\n    image: db:4\n"
	for _, l := range core.ServiceElnLinks {
		text += "  " + l.Service + ":\n    image: " + l.Service + ":1\n"
	}
	path := filepath.Join(t.TempDir(), "compose.yml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// freshArgs are the flags of a `instance new fresh` that needs no question.
func freshArgs(t *testing.T, extra ...string) []string {
	return append([]string{"instance", "new", "fresh", "--name", "extra", "--address", "http://localhost", "--use", freshCompose(t)}, extra...)
}

// stubFreshStart counts what the new instance is started for.
func stubFreshStart(t *testing.T) *[]string {
	t.Helper()
	var started []string
	orig := startNewInstance
	t.Cleanup(func() { startNewInstance = orig })
	startNewInstance = func(name string) error { started = append(started, name); return nil }
	return &started
}

func TestFreshPicksAFreePortAndStartsByDefault(t *testing.T) {
	defer testSetup(t)()
	started := stubFreshStart(t)
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t)...)...); err != nil {
		t.Fatal(err)
	}
	if got := core.Conf.GetInt(core.JoinKey(core.InstancesWord, "extra", "port")); got == 0 || got == 4000 {
		t.Errorf("port = %d, want a free one that is not the other instance's", got)
	}
	if !slices.Equal(*started, []string{"extra"}) {
		t.Errorf("started %v, want the new instance", *started)
	}
}

func TestFreshNoStartLeavesTheInstanceOff(t *testing.T) {
	defer testSetup(t)()
	started := stubFreshStart(t)
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, "--no-start")...)...); err != nil {
		t.Fatal(err)
	}
	if len(*started) != 0 {
		t.Errorf("started %v despite --no-start", *started)
	}
	if !slices.Contains(core.AllInstances(), "extra") {
		t.Error("the instance was not created")
	}
}

// --no-start counts by its value, and either value answers the question.
func TestFreshNoStartFollowsItsValue(t *testing.T) {
	for flag, want := range map[string]bool{"--no-start": false, "--no-start=true": false, "--no-start=false": true} {
		t.Run(flag, func(t *testing.T) {
			defer testSetup(t)()
			stubAdminSetUp(t, nil)
			started := stubFreshStart(t)
			orig := prompter
			t.Cleanup(func() { prompter = orig })
			p := &routingPrompter{}
			prompter = p
			if _, err := runEncCLI(t, freshArgs(t, flag)...); err != nil {
				t.Fatal(err)
			}
			if got := len(*started) == 1; got != want {
				t.Errorf("started %v, want %v", got, want)
			}
			if slices.ContainsFunc(p.asked, func(m string) bool { return strings.Contains(m, "Start the instance") }) {
				t.Errorf("asked although the flag answers: %v", p.asked)
			}
		})
	}
}

func TestFreshPortFlagSetsThePortAndRefusesTakenOnes(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, "--port", "4000", "--no-start")...)...); err == nil || !strings.Contains(err.Error(), "4000") {
		t.Fatalf("a port of another instance was accepted: %v", err)
	}
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, "--port", "70000", "--no-start")...)...); err == nil {
		t.Fatal("an out-of-range port was accepted")
	}
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, "--port", "4123", "--no-start")...)...); err != nil {
		t.Fatal(err)
	}
	if got := core.Conf.GetInt(core.JoinKey(core.InstancesWord, "extra", "port")); got != 4123 {
		t.Errorf("port = %d, want 4123", got)
	}
	if got := core.Conf.GetString(core.JoinKey(core.InstancesWord, "extra", "accessAddress")); got != "http://localhost:4123" {
		t.Errorf("address = %q", got)
	}
}

func TestFreshSkipServiceLeavesThemOff(t *testing.T) {
	defer testSetup(t)()
	stubFreshStart(t)
	if _, err := runEncCLI(t, append([]string{"--quiet"}, freshArgs(t, "--skip-service", "spectra,pdftext", "--no-start")...)...); err != nil {
		t.Fatal(err)
	}
	models, err := core.ServiceModels("extra")
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []string{"spectra", "pdftext"} {
		if models[off].Enabled {
			t.Errorf("%s is on", off)
		}
	}
	if !models["converter"].Enabled || !models[core.PrimaryService].Enabled {
		t.Errorf("a service that was not skipped is off: %v", models)
	}
	if _, err := runEncCLI(t, append([]string{"--quiet"}, "instance", "new", "fresh", "--name", "bad", "--address", "http://localhost", "--use", freshCompose(t), "--skip-service", "eln")...); err == nil {
		t.Error("a core service was accepted as one to skip")
	}
}

// the questions of an interactive creation: the extra options are asked as a
// group, the services listed with their purpose and ticked, and the start
// is offered
type freshPrompter struct {
	stubPrompter
	confirms []string
	multi    []string
	extras   bool
	start    bool
	port     string
	keep     []int
}

func (p *freshPrompter) Confirm(msg string, def bool) (bool, error) {
	p.confirms = append(p.confirms, msg)
	switch {
	case strings.Contains(msg, "port and the optional services"):
		return p.extras, nil
	case strings.Contains(msg, "images are downloaded"):
		return p.start, nil
	}
	return def, nil
}

func (p *freshPrompter) String(msg string, _ func(string) error, _ ...string) (string, error) {
	return p.port, nil
}

func (p *freshPrompter) MultiSelect(_ string, options []string, selected []bool) ([]int, error) {
	p.multi = options
	for _, on := range selected {
		if !on {
			panic("an optional service is not ticked at the start")
		}
	}
	return p.keep, nil
}

func TestFreshAsksForTheExtraOptions(t *testing.T) {
	defer testSetup(t)()
	started := stubFreshStart(t)
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	p := &freshPrompter{extras: true, start: false, port: "4222", keep: []int{0}}
	prompter = p
	if _, err := runEncCLI(t, freshArgs(t)...); err != nil {
		t.Fatal(err)
	}
	if len(p.multi) != len(core.ServiceElnLinks) || !strings.Contains(p.multi[0], core.ServiceElnLinks[0].Purpose) {
		t.Errorf("services offered: %v", p.multi)
	}
	if got := core.Conf.GetInt(core.JoinKey(core.InstancesWord, "extra", "port")); got != 4222 {
		t.Errorf("port = %d, want 4222", got)
	}
	models, _ := core.ServiceModels("extra")
	if !models[core.ServiceElnLinks[0].Service].Enabled || models[core.ServiceElnLinks[1].Service].Enabled {
		t.Errorf("only the first optional service was kept: %v", models)
	}
	if len(*started) != 0 {
		t.Errorf("started %v, though the answer was no", *started)
	}
}

func TestFreshWithoutExtrasPicksThePortItself(t *testing.T) {
	defer testSetup(t)()
	started := stubFreshStart(t)
	orig := prompter
	t.Cleanup(func() { prompter = orig })
	p := &freshPrompter{extras: false, start: true}
	prompter = p
	if _, err := runEncCLI(t, freshArgs(t)...); err != nil {
		t.Fatal(err)
	}
	if p.multi != nil {
		t.Error("the services were asked without wanting the extras")
	}
	if !slices.Equal(*started, []string{"extra"}) {
		t.Errorf("started %v, want the instance", *started)
	}
}
