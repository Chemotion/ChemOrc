package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
)

// onboardingCalls is what the onboarding asked engine to do.
type onboardingCalls struct {
	records []string // step=answer
	history int
	tools   []string
	proxy   []string
	shared  []string // telemetry,email
	// the instance: created (name), set up (name, and whether it starts)
	created []string
	setups  []string
	// events are the calls in the order they were made
	events []string
}

// onboardingTestSetup stubs the terminal (there), the onboarding's state
// (o) and its calls into engine (recorded; failing with fail[step]).
func onboardingTestSetup(t *testing.T, o engine.Onboarding, fail map[string]error) *onboardingCalls {
	t.Helper()
	coretest.CoreTestFixture(t)
	// the configuration (and its lock, which ConfigWritable takes) in the
	// test's own folder
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	calls := &onboardingCalls{}
	origTerm, origPrompter := stdioIsTerminal, prompter
	origStatus, origRecord, origHistory, origTool, origProxy := onboardingStatus, onboardingRecord, onboardingEnableHistory, onboardingStartTool, onboardingConfigureProxy
	origShare, origNothing := onboardingShare, onboardingShareNothing
	origCreate, origSetUp := onboardingCreateInstance, onboardingSetUpInstance
	t.Cleanup(func() {
		onboardingCreateInstance, onboardingSetUpInstance = origCreate, origSetUp
		stdioIsTerminal, prompter = origTerm, origPrompter
		onboardingStatus, onboardingRecord, onboardingEnableHistory, onboardingStartTool, onboardingConfigureProxy = origStatus, origRecord, origHistory, origTool, origProxy
		onboardingShare, onboardingShareNothing = origShare, origNothing
	})
	stdioIsTerminal = func() bool { return true }
	onboardingStatus = func() engine.Onboarding { return o }
	onboardingRecord = func(step, answer, _ string) error {
		calls.records = append(calls.records, step+"="+answer)
		return nil
	}
	// no instance is made unless a test says so
	onboardingCreateInstance = func() (firstInstance, error) { return firstInstance{}, nil }
	onboardingSetUpInstance = func(f firstInstance) error {
		calls.setups = append(calls.setups, fmt.Sprintf("%s,%t", f.name, f.start))
		calls.events = append(calls.events, "setup")
		return fail["instance"]
	}
	onboardingEnableHistory = func(string) error {
		calls.history++
		calls.events = append(calls.events, "history")
		return fail[core.OnboardingHistory]
	}
	onboardingStartTool = func(step string) (int, error) {
		calls.tools = append(calls.tools, step)
		calls.events = append(calls.events, "tool "+step)
		return engine.OnboardingTool(step).DefaultPort, fail[step]
	}
	onboardingShare = func(telemetry bool, email string) error {
		calls.shared = append(calls.shared, fmt.Sprintf("%t,%s", telemetry, email))
		return fail[core.OnboardingTelemetry]
	}
	onboardingShareNothing = func() error {
		calls.records = append(calls.records, "telemetry=skipped")
		return nil
	}
	onboardingConfigureProxy = func(proxyType string) error {
		calls.proxy = append(calls.proxy, proxyType)
		calls.events = append(calls.events, "proxy")
		return fail[core.OnboardingProxy]
	}
	return calls
}

// pendingOnboarding is a fresh folder's onboarding: every step pending.
func pendingOnboarding() engine.Onboarding {
	tool := func(name string) engine.OnboardingStep {
		return engine.OnboardingStep{Name: name, State: core.OnboardingPending, Title: name + " title", Text: "t", Cost: "c", UndoCLI: "u", Action: "Start " + name, Recommended: true, Plugin: true}
	}
	return engine.Onboarding{Show: true, Offer: true, Welcome: "Welcome.", Steps: []engine.OnboardingStep{
		{Name: core.OnboardingHistory, State: core.OnboardingPending, Title: "History", Text: "t", Cost: "c", UndoCLI: "u", Recommended: true},
		tool(core.OnboardingGlances),
		{Name: core.OnboardingProxy, State: core.OnboardingPending, Title: "Proxy", Text: "t", Cost: "c", UndoCLI: "u", Choices: []engine.OnboardingChoice{
			{Value: "nginx", Label: "nginx", Text: "simple"},
			{Value: "traefik", Label: "Traefik", Text: "several"},
		}},
		tool(core.OnboardingDozzle),
		tool(core.OnboardingGoAccess),
		{Name: core.OnboardingTelemetry, State: core.OnboardingPending, Title: "Help", Text: "t", Cost: "c", UndoCLI: "u", Sharing: &engine.OnboardingSharing{}},
	}}
}

// Yes to every step: the history is turned on, the tools started, and the
// chosen proxy set up through `system plugins proxy configure`; the proxy
// list starts with "later", its default.
func TestOnboardingYesToEveryStep(t *testing.T) {
	calls := onboardingTestSetup(t, pendingOnboarding(), nil)
	var options []string
	prompter = stubPrompter{
		confirmFn: func() bool { return true },
		selectFn: func(o []string) string {
			options = o
			return o[2]
		},
		stringFn: func() string { return "a@example.org" },
	}
	if err := offerOnboarding(nil); err != nil {
		t.Fatal(err)
	}
	if calls.history != 1 || !slices.Equal(calls.tools, []string{"glances", "dozzle", "goaccess"}) || !slices.Equal(calls.proxy, []string{"traefik"}) || !slices.Equal(calls.shared, []string{"true,a@example.org"}) {
		t.Errorf("calls: %+v", calls)
	}
	if len(options) != 3 || options[0] != onboardingLater || !strings.HasPrefix(options[1], "nginx - ") {
		t.Errorf("proxy options: %q", options)
	}
	if !slices.Equal(calls.records, []string{"proxy=done"}) {
		t.Errorf("records: %v (the others are noted by engine)", calls.records)
	}
}

// Starting a tool is announced in a line of its own, which stays: Docker
// prints its progress below it, so nothing may be drawn over it.
func TestOnboardingToolStartIsALine(t *testing.T) {
	onboardingTestSetup(t, pendingOnboarding(), nil)
	prompter = stubPrompter{confirmFn: func() bool { return true }}
	start := onboardingStartTool
	onboardingStartTool = func(step string) (int, error) {
		fmt.Println("docker output of " + step)
		return start(step)
	}
	out := captureOutput(func() {
		if err := startOnboardingTools([]string{core.OnboardingGlances}); err != nil {
			t.Error(err)
		}
	})
	if !strings.Contains(out, "Starting "+engine.OnboardingTool(core.OnboardingGlances).Title) || !strings.Contains(out, "...\ndocker output of glances\n") {
		t.Errorf("output: %q", out)
	}
}

// The first instance is made first, with its download left for later; the
// optional steps follow, and the download, the start and the plugins' images
// come last, the instance before the plugins.
func TestOnboardingCreatesTheInstanceFirstAndSetsItUpLast(t *testing.T) {
	calls := onboardingTestSetup(t, pendingOnboarding(), nil)
	onboardingCreateInstance = func() (firstInstance, error) {
		calls.events = append(calls.events, "create")
		calls.created = append(calls.created, "first")
		return firstInstance{name: "first", address: "http://localhost:4000", start: true}, nil
	}
	prompter = stubPrompter{confirmFn: func() bool { return true }, selectFn: func(o []string) string { return o[0] }, stringFn: func() string { return "" }}
	var err error
	out := captureOutput(func() { err = offerOnboarding(nil) })
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"create", "history", "setup", "tool glances", "tool dozzle", "tool goaccess"}
	if !slices.Equal(calls.events, want) {
		t.Errorf("order of calls: %v, want %v", calls.events, want)
	}
	if !slices.Equal(calls.setups, []string{"first,true"}) {
		t.Errorf("setups: %v", calls.setups)
	}
	if strings.Contains(out, "Next: create your first instance") {
		t.Errorf("the instance exists: %q", out)
	}
}

// Declined or failed, the instance changes what follows: no setup, and the
// plugins are started all the same; a failed creation ends the run.
func TestOnboardingWithoutAnInstanceStillStartsThePlugins(t *testing.T) {
	calls := onboardingTestSetup(t, pendingOnboarding(), nil)
	prompter = stubPrompter{confirmFn: func() bool { return true }, selectFn: func(o []string) string { return o[0] }, stringFn: func() string { return "" }}
	var err error
	out := captureOutput(func() { err = offerOnboarding(nil) })
	if err != nil || len(calls.setups) != 0 || !slices.Equal(calls.tools, []string{"glances", "dozzle", "goaccess"}) {
		t.Errorf("declined: %v, %+v", err, calls)
	}
	if !strings.Contains(out, "Next: create your first instance") {
		t.Errorf("the way to the instance is not said: %q", out)
	}

	calls = onboardingTestSetup(t, pendingOnboarding(), nil)
	onboardingCreateInstance = func() (firstInstance, error) { return firstInstance{}, errors.New("no room") }
	asked := false
	prompter = stubPrompter{confirmFn: func() bool { asked = true; return true }}
	if err := offerOnboarding(nil); err == nil || !strings.Contains(err.Error(), "no room") {
		t.Errorf("a failed creation: %v", err)
	}
	if asked || len(calls.events) != 0 {
		t.Errorf("the steps were asked after a failed creation: %+v", calls)
	}
}

// A setup that fails does not end the run: the plugins are still started.
func TestOnboardingInstanceSetupFailureIsSaid(t *testing.T) {
	calls := onboardingTestSetup(t, pendingOnboarding(), map[string]error{"instance": errors.New("registry down")})
	onboardingCreateInstance = func() (firstInstance, error) { return firstInstance{name: "first", start: true}, nil }
	prompter = stubPrompter{confirmFn: func() bool { return true }, selectFn: func(o []string) string { return o[0] }, stringFn: func() string { return "" }}
	if err := offerOnboarding(nil); err != nil {
		t.Fatal(err)
	}
	if len(calls.setups) != 1 || len(calls.tools) != 3 {
		t.Errorf("the plugins are started all the same: %v", calls.tools)
	}
}

// No to every step: each is stored as skipped, nothing is done.
func TestOnboardingSkipEveryStep(t *testing.T) {
	calls := onboardingTestSetup(t, pendingOnboarding(), nil)
	prompter = stubPrompter{confirmFn: func() bool { return false }} // Select: the first, "later"
	if err := offerOnboarding(nil); err != nil {
		t.Fatal(err)
	}
	if calls.history+len(calls.tools)+len(calls.proxy)+len(calls.shared) != 0 {
		t.Errorf("nothing may be done: %+v", calls)
	}
	if want := []string{"history=skipped", "glances=skipped", "proxy=skipped", "dozzle=skipped", "goaccess=skipped", "telemetry=skipped"}; !slices.Equal(calls.records, want) {
		t.Errorf("records %v, want %v", calls.records, want)
	}
}

// A failed action is said and not stored (offered again next time); the
// next steps still come.
func TestOnboardingFailedStepIsAskedAgain(t *testing.T) {
	calls := onboardingTestSetup(t, pendingOnboarding(), map[string]error{
		core.OnboardingDozzle:    errors.New("pull failed"),
		core.OnboardingProxy:     errors.New("port taken"),
		core.OnboardingTelemetry: errors.New("not delivered"),
	})
	prompter = stubPrompter{confirmFn: func() bool { return true }, selectFn: func(o []string) string { return o[1] }}
	if err := offerOnboarding(nil); err != nil {
		t.Fatal(err)
	}
	if calls.history != 1 || len(calls.tools) != 3 || len(calls.proxy) != 1 || len(calls.shared) != 1 || len(calls.records) != 0 {
		t.Errorf("calls: %+v", calls)
	}

	// a cancelled proxy configure ends the run
	onboardingTestSetup(t, pendingOnboarding(), map[string]error{core.OnboardingProxy: errUserCancelled})
	prompter = stubPrompter{confirmFn: func() bool { return false }, selectFn: func(o []string) string { return o[1] }}
	if err := offerOnboarding(nil); !errors.Is(err, errUserCancelled) {
		t.Errorf("a cancelled configure: %v", err)
	}
}

// Not offered: when engine says so (an instance exists, every step
// answered), in quiet mode, without a terminal, in a dry run. Steps that
// are answered or unavailable are not asked.
func TestOnboardingNotOffered(t *testing.T) {
	asked := func() *bool {
		var was bool
		prompter = stubPrompter{
			confirmFn: func() bool { was = true; return true },
			selectFn:  func(o []string) string { was = true; return o[0] },
		}
		return &was
	}
	for name, setup := range map[string]func(){
		"engine says no": func() {
			onboardingStatus = func() engine.Onboarding { return engine.Onboarding{Reason: "an instance exists"} }
		},
		"quiet":       func() { core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true) },
		"no terminal": func() { stdioIsTerminal = func() bool { return false } },
		"dry run":     func() { core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true) },
	} {
		t.Run(name, func(t *testing.T) {
			calls := onboardingTestSetup(t, pendingOnboarding(), nil)
			was := asked()
			setup()
			if err := offerOnboarding(nil); err != nil {
				t.Fatal(err)
			}
			if *was || calls.history+len(calls.tools)+len(calls.proxy)+len(calls.shared)+len(calls.records) != 0 {
				t.Errorf("offered: %+v", calls)
			}
		})
	}

	o := pendingOnboarding()
	for i := range o.Steps {
		o.Steps[i].State = core.OnboardingDone
	}
	o.Step(core.OnboardingProxy).State = core.OnboardingPending
	o.Step(core.OnboardingDozzle).State, o.Step(core.OnboardingDozzle).Reason = core.OnboardingUnavailable, "Dozzle needs its images"
	calls := onboardingTestSetup(t, o, nil)
	var confirms int
	prompter = stubPrompter{confirmFn: func() bool { confirms++; return true }}
	if err := offerOnboarding(nil); err != nil {
		t.Fatal(err)
	}
	if confirms != 0 || calls.history+len(calls.tools) != 0 || !slices.Equal(calls.records, []string{"proxy=skipped"}) {
		t.Errorf("only the proxy is asked: confirms %d, %+v", confirms, calls)
	}
}

// The real state: a fresh folder is offered, an air-gapped one without
// images is offered the history only, and once answered it is not again.
func TestOnboardingWithCoreState(t *testing.T) {
	calls := onboardingTestSetup(t, engine.Onboarding{}, nil)
	onboardingStatus, onboardingRecord = engine.OnboardingStatus, engine.RecordOnboarding
	coretest.WithTestHome(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	origGit := engine.OnboardingGitCheck
	t.Cleanup(func() { engine.OnboardingGitCheck = origGit })
	engine.OnboardingGitCheck = func() error { return nil }
	if err := core.PersistAirgap(true); err != nil {
		t.Fatal(err)
	}
	origExec := core.ExecCommand
	t.Cleanup(func() { core.ExecCommand = origExec })
	core.ExecCommand = func(_ io.Reader, _ string, _ ...string) ([]byte, error) {
		return nil, coretest.ErrStubFailed // no image is here
	}
	var confirms int
	prompter = stubPrompter{confirmFn: func() bool { confirms++; return false }}
	if err := offerOnboarding(nil); err != nil {
		t.Fatal(err)
	}
	if confirms != 1 || len(calls.tools) != 0 {
		t.Errorf("air-gapped without images: the history only (confirms %d)", confirms)
	}
	if engine.OnboardingStatus().Offer {
		t.Error("the history answered, the rest unavailable: not offered again")
	}
}

// Without a usable git the history is not asked about, nor reported as
// unavailable: the other steps are offered as usual.
func TestOnboardingWithoutGitLeavesOutHistory(t *testing.T) {
	calls := onboardingTestSetup(t, engine.Onboarding{}, nil)
	onboardingStatus, onboardingRecord = engine.OnboardingStatus, engine.RecordOnboarding
	coretest.WithTestHome(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	origGit, origExec := engine.OnboardingGitCheck, core.ExecCommand
	t.Cleanup(func() { engine.OnboardingGitCheck, core.ExecCommand = origGit, origExec })
	engine.OnboardingGitCheck = func() error { return errors.New(core.HistoryGitMissingMsg) }
	core.ExecCommand = func(_ io.Reader, _ string, _ ...string) ([]byte, error) { return nil, nil }
	var confirms int
	prompter = stubPrompter{confirmFn: func() bool { confirms++; return false }}
	var offerErr error
	out := captureOutput(func() { offerErr = offerOnboarding(nil) })
	if offerErr != nil {
		t.Fatal(offerErr)
	}
	if confirms != 2 {
		t.Errorf("only the System Dashboard and Dozzle are asked: %d confirms", confirms)
	}
	if strings.Contains(out, core.GoAccessTitle) {
		t.Errorf("the Network Dashboard is not offered without a proxy: %q", out)
	}
	if strings.Contains(strings.ToLower(out), "history") || calls.history != 0 {
		t.Errorf("the history is mentioned: %q", out)
	}
}

// A proxy set up in its step makes the Network Dashboard, which is not
// offered without one, a question; the plugins are marked as such, in words
// in accessible mode.
func TestOnboardingProxyUnblocksTheNetworkDashboard(t *testing.T) {
	calls := onboardingTestSetup(t, engine.Onboarding{}, nil)
	o := pendingOnboarding()
	all := slices.Clone(o.Steps)
	o.Steps = slices.DeleteFunc(o.Steps, func(s engine.OnboardingStep) bool { return s.Name == core.OnboardingGoAccess })
	onboardingStatus = func() engine.Onboarding {
		if len(calls.proxy) > 0 {
			o.Steps = all
		}
		return o
	}
	prompter = stubPrompter{confirmFn: func() bool { return true }, selectFn: func(o []string) string { return o[1] }}
	var err error
	out := captureOutput(func() { err = offerOnboarding(nil) })
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(calls.tools, core.OnboardingGoAccess) {
		t.Errorf("the Network Dashboard was not asked about: %v", calls.tools)
	}
	if strings.Count(out, "Plugin") < 3 || strings.Contains(out, "Plugin · History") {
		t.Errorf("the marks: %q", out)
	}
}

// The consent questions come with the onboarding while there is no
// instance, so the start of a command doesn't ask them too.
func TestTelemetryIsNotAskedBeforeTheFirstInstance(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked := telemetryAsking(t, true)
	core.Conf.Set(core.InstancesWord, map[string]any{})
	core.CurrentInstance = ""
	if err := telemetryAtStart(rootCmd); err != nil {
		t.Fatal(err)
	}
	if *asked != 0 {
		t.Errorf("asked %d times without an instance", *asked)
	}
}

// The setup of the instance the onboarding made downloads its images, and
// turns it on only when that was asked.
func TestSetUpFirstInstanceStartsOnlyWhenAsked(t *testing.T) {
	defer testSetup(t)()
	started := stubFreshStart(t)
	if err := setUpFirstInstance(firstInstance{name: "testinst", address: "http://localhost:4000", start: true}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*started, []string{"testinst"}) {
		t.Errorf("started %v", *started)
	}
	*started = nil
	if err := setUpFirstInstance(firstInstance{name: "testinst"}); err != nil || len(*started) != 0 {
		t.Errorf("start off: %v, started %v", err, *started)
	}
}
