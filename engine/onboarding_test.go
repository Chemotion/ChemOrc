package engine

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/webtool"
)

// onboardingFixture is a fresh work folder with chem_orc.yml and no
// instance; git is there (stubbed), and no image is (`docker image
// inspect` fails) unless a test says otherwise in present.
func onboardingFixture(t *testing.T) map[string]bool {
	t.Helper()
	coretest.CoreTestFixture(t)
	coretest.WithTestHome(t)
	core.Conf.SetConfigFile(core.WorkPath(core.DefaultConfigFilepath))
	if err := core.WriteConfig(true); err != nil {
		t.Fatal(err)
	}
	origGit, origExec := OnboardingGitCheck, core.ExecCommand
	t.Cleanup(func() { OnboardingGitCheck, core.ExecCommand = origGit, origExec })
	OnboardingGitCheck = func() error { return nil }
	t.Setenv(core.TelemetryURLEnv, "https://telemetry.example.org") // there is somewhere to send to
	t.Cleanup(SetTelemetryReceiverAnswersForTest(true))
	cron := ""
	t.Cleanup(core.SetCrontabMocksForTest(
		func() (string, error) { return cron, nil },
		func(c string) error { cron = c; return nil },
	))
	present := map[string]bool{}
	core.ExecCommand = func(_ io.Reader, name string, args ...string) ([]byte, error) {
		if len(args) > 1 && args[0] == "image" && args[1] == "inspect" {
			if present[args[len(args)-1]] {
				return []byte("sha256:1\n"), nil
			}
			return nil, coretest.ErrStubFailed
		}
		return nil, nil
	}
	return present
}

func stepStates(o Onboarding) map[string]string {
	states := map[string]string{}
	for _, s := range o.Steps {
		states[s.Name] = s.State
	}
	return states
}

// A fresh folder is offered every step, in order, each with its
// explanation; the history and Dozzle are recommended, the proxy is not.
func TestOnboardingFreshFolderOffersEveryStep(t *testing.T) {
	onboardingFixture(t)
	o := OnboardingStatus()
	if !o.Offer {
		t.Fatalf("a fresh folder must be offered the onboarding: %+v", o)
	}
	var names []string
	for _, s := range o.Steps {
		names = append(names, s.Name)
		if s.State != core.OnboardingPending {
			t.Errorf("%s: state %q, want pending", s.Name, s.State)
		}
		if plugin := s.Name != core.OnboardingHistory && s.Name != core.OnboardingTelemetry; s.Plugin != plugin {
			t.Errorf("%s: plugin %t", s.Name, s.Plugin)
		}
		if s.Title == "" || s.Text == "" || s.Cost == "" || s.UndoCLI == "" || s.UndoDashboard == "" || !strings.Contains(s.UndoDashboard, s.Place) || s.Place == "" {
			t.Errorf("%s lacks an explanation: %+v", s.Name, s)
		}
	}
	// the Network Dashboard reads the proxy's log: no step until there is a proxy
	if !slices.Equal(names, []string{"history", "glances", "proxy", "dozzle", "telemetry"}) {
		t.Errorf("steps %v", names)
	}
	if !slices.Equal(OnboardingSteps, []string{"history", "glances", "proxy", "dozzle", "goaccess", "telemetry"}) {
		t.Errorf("the steps in order: %v", OnboardingSteps)
	}
	if !o.Show || o.Welcome == "" || o.FirstInstance == "" {
		t.Errorf("the page: %+v", o)
	}
	for _, s := range o.Steps {
		if want := s.Name != core.OnboardingProxy && s.Name != core.OnboardingTelemetry; s.Recommended != want {
			t.Errorf("%s: recommended %t", s.Name, s.Recommended)
		}
	}
	if got := len(o.Step(core.OnboardingProxy).Choices); got != 3 {
		t.Errorf("networked: 3 proxy choices, got %d", got)
	}
}

// Answers are stored in chem_orc.yml; once every step is answered, the
// onboarding isn't offered again.
func TestOnboardingAnswersPersistAndEndIt(t *testing.T) {
	onboardingFixture(t)
	if err := RecordOnboarding(core.OnboardingHistory, core.OnboardingSkipped, "test"); err != nil {
		t.Fatal(err)
	}
	onDisk, err := core.ReadYAML(core.Conf.ConfigFileUsed())
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk.GetString("cli_state.onboarding.history"); got != core.OnboardingSkipped {
		t.Errorf("on disk: %q, want skipped", got)
	}
	if !OnboardingStatus().Offer {
		t.Fatal("other steps are still pending")
	}
	for _, step := range []string{core.OnboardingGlances, core.OnboardingProxy, core.OnboardingDozzle, core.OnboardingTelemetry} {
		if err := RecordOnboarding(step, core.OnboardingSkipped, "test"); err != nil {
			t.Fatal(err)
		}
	}
	// the Network Dashboard, not offered without a proxy, doesn't keep it
	// open; the page stays until there is an instance
	o := OnboardingStatus()
	if o.Offer || !o.Show || o.Reason != "every step is answered" {
		t.Errorf("answered: offer %t, show %t (%s)", o.Offer, o.Show, o.Reason)
	}
}

// Wrong steps and answers are refused; a dry run stores nothing.
func TestRecordOnboardingRefusesAndDryRun(t *testing.T) {
	onboardingFixture(t)
	if err := RecordOnboarding("weather", core.OnboardingDone, ""); err == nil {
		t.Error("an unknown step must be refused")
	}
	if err := RecordOnboarding(core.OnboardingProxy, "nginx", ""); err == nil {
		t.Error("an unknown answer must be refused")
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), true)
	if err := RecordOnboarding(core.OnboardingProxy, core.OnboardingDone, ""); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "dry-run"), false)
	if got := onboardingAnswer(core.OnboardingProxy); got != "" {
		t.Errorf("a dry run stored %q", got)
	}
}

// Once an instance exists (a first instance, a chemCLI takeover), the
// onboarding isn't offered, whatever is answered.
func TestOnboardingNotOfferedWithAnInstance(t *testing.T) {
	onboardingFixture(t)
	core.Conf.Set(core.JoinKey(core.InstancesWord, "prod", "name"), "prod-1234")
	o := OnboardingStatus()
	if o.Offer || o.Show || o.Reason != "an instance exists" {
		t.Errorf("with an instance: offer %t (%s)", o.Offer, o.Reason)
	}
}

// What is on already counts as done, also after a "no"; without git the
// history step is left out.
func TestOnboardingDerivedStates(t *testing.T) {
	onboardingFixture(t)
	core.Conf.Set(core.JoinKey(core.HistoryWord, "enabled"), true)
	if err := RecordOnboarding(core.OnboardingDozzle, core.OnboardingSkipped, "test"); err != nil {
		t.Fatal(err)
	}
	if err := core.MkdirAllDefault(core.DozzleCompanion.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.DozzleCompanion.ComposePath(), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	states := stepStates(OnboardingStatus())
	if states[core.OnboardingHistory] != core.OnboardingDone || states[core.OnboardingDozzle] != core.OnboardingDone {
		t.Errorf("history on and Dozzle configured count as done: %v", states)
	}

	core.Conf.Set(core.JoinKey(core.HistoryWord, "enabled"), false)
	OnboardingGitCheck = func() error { return errors.New("git is not installed") }
	o := OnboardingStatus()
	if o.Step(core.OnboardingHistory) != nil || len(o.Steps) != len(OnboardingSteps)-2 {
		t.Errorf("no git: the history step is left out, not offered or counted: %+v", o.Steps)
	}
	OnboardingGitCheck = func() error { return nil }
	if h := OnboardingStatus().Step(core.OnboardingHistory); h == nil || h.State != core.OnboardingPending || len(OnboardingStatus().Steps) != len(OnboardingSteps)-1 {
		t.Errorf("git ok: the history step is offered: %+v", h)
	}
	OnboardingGitCheck = func() error { return errors.New("git is not installed") }
	// without git, the history alone does not keep the onboarding open
	for _, step := range []string{core.OnboardingGlances, core.OnboardingProxy, core.OnboardingTelemetry} {
		if err := RecordOnboarding(step, core.OnboardingSkipped, "test"); err != nil {
			t.Fatal(err)
		}
	}
	if OnboardingStatus().Offer {
		t.Error("only the left-out history step remains: not offered")
	}
}

// Air-gapped: Dozzle without its images is unavailable (and says how to
// get them); the proxy offers only the types whose image is here, never
// Apache with Shibboleth.
func TestOnboardingAirgapped(t *testing.T) {
	present := onboardingFixture(t)
	if err := core.PersistAirgap(true); err != nil {
		t.Fatal(err)
	}
	o := OnboardingStatus()
	d, p := o.Step(core.OnboardingDozzle), o.Step(core.OnboardingProxy)
	if d.State != core.OnboardingUnavailable || !strings.Contains(d.Reason, core.ImageDozzle) || !strings.Contains(d.Reason, core.AirgapGuideURL) {
		t.Errorf("air-gapped, no Dozzle image: %+v", d)
	}
	if p.State != core.OnboardingUnavailable || len(p.Choices) != 0 {
		t.Errorf("air-gapped, no proxy image: %+v", p)
	}
	if o.Step(core.OnboardingTelemetry) != nil {
		t.Error("air-gapped, nothing can be sent: the telemetry step is left out")
	}
	if _, err := OnboardingStartTool(core.OnboardingDozzle); err == nil {
		t.Error("air-gapped without the image, Dozzle must not start")
	}

	present[core.ImageDozzle], present[core.ImageBusybox], present[core.ImageTraefik] = true, true, true
	o = OnboardingStatus()
	if got := o.Step(core.OnboardingDozzle).State; got != core.OnboardingPending {
		t.Errorf("air-gapped with the images: Dozzle %q, want pending", got)
	}
	p = o.Step(core.OnboardingProxy)
	if p.State != core.OnboardingUnavailable || len(p.Choices) != 0 {
		t.Errorf("air-gapped with Traefik's image but not nginx's, which serves its state pages: %+v", p)
	}
	present[core.ImageNginx] = true
	p = OnboardingStatus().Step(core.OnboardingProxy)
	if p.State != core.OnboardingPending || len(p.Choices) != 2 || p.Choices[0].Value != "nginx" || p.Choices[1].Value != "traefik" {
		t.Errorf("air-gapped with nginx's and Traefik's images: %+v", p)
	}
}

// onboardingToolCalls stubs docker compose for a tool's start, failing when
// fail is set, and returns the calls.
func onboardingToolCalls(t *testing.T, fail *bool) *[]string {
	t.Helper()
	origFS, origDir, origExec, origSettle := config.DefaultConfigsFS, core.CallVirtualizerDir, core.ExecCommand, webtool.Settle
	t.Cleanup(func() {
		config.DefaultConfigsFS, core.CallVirtualizerDir, core.ExecCommand, webtool.Settle = origFS, origDir, origExec, origSettle
	})
	config.DefaultConfigsFS = os.DirFS("..")
	webtool.Settle = func(time.Duration) {}
	core.ExecCommand = func(in io.Reader, name string, args ...string) ([]byte, error) {
		if joined := strings.Join(args, " "); strings.Contains(joined, "compose") && strings.Contains(joined, " ps") {
			return []byte(core.StatusUp), nil // it runs
		}
		return origExec(in, name, args...)
	}
	calls := &[]string{}
	core.CallVirtualizerDir = func(_ string, args []string) error {
		*calls = append(*calls, strings.Join(args, " "))
		if *fail {
			return coretest.ErrStubFailed
		}
		return nil
	}
	return calls
}

// A web tool's "yes" configures it on a free port, starts it and notes the
// step as done. One that doesn't start is not kept: its step is offered
// again.
func TestOnboardingStartTool(t *testing.T) {
	for _, name := range []string{core.OnboardingGlances, core.OnboardingDozzle} {
		t.Run(name, func(t *testing.T) {
			onboardingFixture(t)
			tool := OnboardingTool(name)
			fail := true
			calls := onboardingToolCalls(t, &fail)
			if _, err := OnboardingStartTool(name); err == nil {
				t.Fatal("a failed start must fail")
			}
			if got := OnboardingStatus().Step(name).State; got != core.OnboardingPending || tool.Configured() {
				t.Errorf("after a failed start: %q, configured %t", got, tool.Configured())
			}

			fail = false
			port, err := OnboardingStartTool(name)
			if err != nil {
				t.Fatal(err)
			}
			if port < tool.DefaultPort || port >= tool.DefaultPort+core.ToolPortTries || tool.Port() != port {
				t.Errorf("port %d, in the compose file %d", port, tool.Port())
			}
			if !slices.Contains(*calls, "compose up -d") {
				t.Errorf("not started: %v", *calls)
			}
			if got := onboardingAnswer(name); got != core.OnboardingDone {
				t.Errorf("answer %q, want done", got)
			}
		})
	}
	if _, err := OnboardingStartTool(core.OnboardingHistory); err == nil {
		t.Error("the history starts no tool")
	}
}

// The Network Dashboard is not offered without a reverse proxy, and can be
// had once there is one.
func TestOnboardingNetworkDashboardNeedsAProxy(t *testing.T) {
	onboardingFixture(t)
	fail := false
	onboardingToolCalls(t, &fail)
	if got := OnboardingStatus().Step(core.OnboardingGoAccess); got != nil {
		t.Errorf("without a proxy there is no step: %+v", got)
	}
	if _, err := OnboardingStartTool(core.OnboardingGoAccess); err == nil || !strings.Contains(err.Error(), "reverse proxy") {
		t.Errorf("without a proxy: %v", err)
	}
	if err := core.MkdirAllDefault(core.ProxyCompanion.Dir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(core.ProxyCompanion.ComposePath(), []byte("services: {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := OnboardingStatus().Step(core.OnboardingGoAccess).State; got != core.OnboardingPending {
		t.Fatalf("with a proxy: %q, want pending", got)
	}
	if _, err := OnboardingStartTool(core.OnboardingGoAccess); err != nil {
		t.Fatal(err)
	}
	if got := OnboardingStatus().Step(core.OnboardingGoAccess).State; got != core.OnboardingDone {
		t.Errorf("started: %q, want done", got)
	}
}

// The telemetry step: nothing is on unless agreed to, a bad address stops
// before anything is done, an undelivered one leaves the step open, and both
// questions count as asked once it is answered.
func TestOnboardingShare(t *testing.T) {
	onboardingFixture(t)
	rec := newRegisterReceiver(t)
	state := func() string { return OnboardingStatus().Step(core.OnboardingTelemetry).State }

	for _, bad := range []struct {
		telemetry bool
		email     string
	}{{false, ""}, {true, "not an address"}} {
		if err := OnboardingShare(bad.telemetry, bad.email); err == nil {
			t.Errorf("%+v was accepted", bad)
		}
	}
	if TelemetryEnabled() || len(rec.requests) != 0 || state() != core.OnboardingPending {
		t.Fatalf("a refused answer did something: enabled %t, sent %d, %s", TelemetryEnabled(), len(rec.requests), state())
	}

	rec.status = 500
	if err := OnboardingShare(true, registerTestEmail); err == nil || strings.Contains(err.Error(), registerTestEmail) {
		t.Errorf("an undelivered address: %v", err)
	}
	if !TelemetryEnabled() || state() != core.OnboardingPending || !OnboardingStatus().Step(core.OnboardingTelemetry).Sharing.TelemetryOn {
		t.Errorf("the report is on and the step still open: %t, %s", TelemetryEnabled(), state())
	}

	rec.status = 0
	if err := OnboardingShare(true, registerTestEmail); err != nil {
		t.Fatal(err)
	}
	if state() != core.OnboardingDone || !Registered() || TelemetryConsentDue() || RegisterOfferDue() {
		t.Errorf("agreed: %s, registered %t, due again %t %t", state(), Registered(), TelemetryConsentDue(), RegisterOfferDue())
	}
}

func TestOnboardingShareNothing(t *testing.T) {
	onboardingFixture(t)
	if err := OnboardingShareNothing(); err != nil {
		t.Fatal(err)
	}
	if got := OnboardingStatus().Step(core.OnboardingTelemetry).State; got != core.OnboardingSkipped || TelemetryEnabled() {
		t.Errorf("declined: %q, enabled %t", got, TelemetryEnabled())
	}
	if TelemetryConsentDue() || RegisterOfferDue() {
		t.Error("declined, it is asked again at the same version")
	}
}

// Where nothing can be sent, the telemetry step is left out.
func TestOnboardingWithoutAReceiver(t *testing.T) {
	onboardingFixture(t)
	t.Setenv(core.TelemetryURLEnv, "")
	if core.TelemetryURL != "" {
		t.Skip("this build has a receiver")
	}
	if s := OnboardingStatus().Step(core.OnboardingTelemetry); s != nil {
		t.Errorf("offered: %+v", s)
	}
}

// The monthly report waits for the first instance.
func TestTelemetryWaitsForAnInstance(t *testing.T) {
	onboardingFixture(t)
	srv, _ := newTelemetryServer(t)
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if res, err := SendTelemetry(false); err != nil || res != TelemetrySkipped || len(srv.reports) != 0 {
		t.Errorf("without an instance: %v %v, %d sent", res, err, len(srv.reports))
	}
}

// Every answer of every step leaves a chem_orc.yml that the next start
// accepts: a key the schema doesn't know would lock chemOrc out.
func TestOnboardingAnswersPassTheSchema(t *testing.T) {
	onboardingFixture(t)
	newRegisterReceiver(t)
	valid := func(what string) {
		t.Helper()
		if err := core.ValidateConfig(core.Conf.ConfigFileUsed()); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	valid("a fresh folder")
	for _, step := range OnboardingSteps {
		for _, answer := range []string{core.OnboardingSkipped, core.OnboardingDone} {
			if err := RecordOnboarding(step, answer, "test"); err != nil {
				t.Fatal(err)
			}
			valid(step + " " + answer)
		}
	}
	if err := OnboardingShare(true, registerTestEmail); err != nil {
		t.Fatal(err)
	}
	valid("telemetry and the mailing list agreed to")
}
