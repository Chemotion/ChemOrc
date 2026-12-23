package engine

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/Chemotion/chemOrc/engine/glances"
	"github.com/Chemotion/chemOrc/engine/goaccess"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/Chemotion/chemOrc/engine/webtool"
)

// The onboarding is a short guided list offered before the first instance
// exists: the history of chemOrc's files, the plugins (the web tools and the
// reverse proxy), and what the user may share with the developers. The CLI's
// interactive run and the dashboard's "Getting started" page offer the same
// steps in the same order, with the same explanations (written here, once).
// Each answer is stored once under cli_state.onboarding.<step>: done or
// skipped. A step whose feature is already on counts as done, whatever was
// answered. A step that can't be of any use here is left out altogether (not
// offered, not counted): the history while git is missing or too old, and
// telemetry where nothing can be sent. Nothing is offered once an instance
// exists.

// OnboardingGitCheck says why the history can't be turned on here (no git,
// or one too old; the error's text is the message to show), nil when it
// can; tests replace it.
var OnboardingGitCheck = history.HistoryGitCheck

// OnboardingChoice is one answer of a step with several (the proxy types).
type OnboardingChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

// OnboardingStep is one step: its state (OnboardingPending, OnboardingDone,
// OnboardingSkipped, or OnboardingUnavailable with its Reason), and what to say about it: what it is and why it helps
// (Text), what it costs, and how to undo it later, in the CLI (UndoCLI) and
// in the dashboard (UndoDashboard). Place is where the dashboard has it, for
// doing it later. Action is what "yes" does, in the words
// of a button. Recommended is the answer to suggest: yes (do it) or no (skip,
// or later). Plugin marks an add-on that runs in containers of its own and
// can be removed again.
type OnboardingStep struct {
	Name          string             `json:"name"`
	State         string             `json:"state"`
	Reason        string             `json:"reason,omitempty"`
	Title         string             `json:"title"`
	Text          string             `json:"text"`
	Cost          string             `json:"cost"`
	UndoCLI       string             `json:"undoCLI"`
	UndoDashboard string             `json:"undoDashboard"`
	Place         string             `json:"place"`
	Action        string             `json:"action,omitempty"`
	Recommended   bool               `json:"recommended"`
	Plugin        bool               `json:"plugin"`
	Choices       []OnboardingChoice `json:"choices,omitempty"`
	Sharing       *OnboardingSharing `json:"sharing,omitempty"`
}

// OnboardingSharing is the telemetry step's own part: its two questions with
// what each sends, and what was agreed to already.
type OnboardingSharing struct {
	Telemetry   string `json:"telemetry"`
	TelemetryOn bool   `json:"telemetryOn"`
	MailingList string `json:"mailingList"`
	Registered  bool   `json:"registered"`
	PrivacyURL  string `json:"privacyUrl"`
}

// Onboarding is the whole list. Show: there is no instance yet, so the
// dashboard has its "Getting started" page. Offer: a step waits for an
// answer too, so the CLI asks; Reason says why it doesn't.
type Onboarding struct {
	Show          bool             `json:"show"`
	Offer         bool             `json:"offer"`
	Reason        string           `json:"reason,omitempty"`
	Airgapped     bool             `json:"airgapped"`
	Welcome       string           `json:"welcome"`
	FirstInstance string           `json:"firstInstance"`
	Steps         []OnboardingStep `json:"steps"`
}

// Step is the step called name, nil when there is none.
func (o Onboarding) Step(name string) *OnboardingStep {
	for i := range o.Steps {
		if o.Steps[i].Name == name {
			return &o.Steps[i]
		}
	}
	return nil
}

// OnboardingSteps are the steps, in the order they are offered.
var OnboardingSteps = []string{
	core.OnboardingHistory,
	core.OnboardingGlances,
	core.OnboardingProxy,
	core.OnboardingDozzle,
	core.OnboardingGoAccess,
	core.OnboardingTelemetry,
}

const (
	onboardingWelcome = core.NameCLI + " installs and looks after the " + core.NameProject + ", an electronic lab notebook, on this computer. " +
		"Here are a few things that make it easier to use. Each one is optional, takes a click or two, and can be changed later; all together about two minutes."
	onboardingFirstInstance = "An instance is one " + core.NameProject + ", with its own data and its own web address."
)

// onboardingTools are the steps that set up a web tool, each with how it is
// configured for a port: its usual settings.
var onboardingTools = map[string]struct {
	tool      *webtool.Tool
	configure func(port int) error
}{
	core.OnboardingGlances:  {glances.Tool, glances.Configure},
	core.OnboardingDozzle:   {dozzle.Tool, func(port int) error { return dozzle.ConfigureDozzle(port, true) }},
	core.OnboardingGoAccess: {goaccess.Tool, func(port int) error { return goaccess.Configure(port, true) }},
}

// OnboardingTool is the web tool a step sets up, nil when it sets up none.
func OnboardingTool(step string) *webtool.Tool { return onboardingTools[step].tool }

// onboardingProxyImages are the images a proxy type of the onboarding
// needs on this host.
var onboardingProxyImages = map[string][]string{
	"nginx":   {core.ImageNginx},
	"traefik": {core.ImageTraefik, core.ImageNginx},
	"apache":  {core.ImageHttpd},
}

func onboardingKey(step string) string {
	return core.JoinKey(core.StateWord, core.OnboardingKey, step)
}

// onboardingAnswer is the stored answer of a step, "" when none.
func onboardingAnswer(step string) string {
	return core.Conf.GetString(onboardingKey(step))
}

// OnboardingStatus is the list as it stands, and whether to offer it.
func OnboardingStatus() Onboarding {
	airgapped := core.Airgapped()
	o := Onboarding{
		Show:          len(core.AllInstances()) == 0,
		Airgapped:     airgapped,
		Welcome:       onboardingWelcome,
		FirstInstance: onboardingFirstInstance,
		Steps:         []OnboardingStep{},
	}
	if h, ok := historyStep(); ok {
		o.Steps = append(o.Steps, h)
	}
	o.Steps = append(o.Steps, glancesStep(airgapped), proxyStep(airgapped), dozzleStep(airgapped))
	if g, ok := goaccessStep(airgapped); ok {
		o.Steps = append(o.Steps, g)
	}
	if t, ok := telemetryStep(); ok {
		o.Steps = append(o.Steps, t)
	}
	switch {
	case !o.Show:
		o.Reason = "an instance exists"
	case !slices.ContainsFunc(o.Steps, func(s OnboardingStep) bool { return s.State == core.OnboardingPending }):
		o.Reason = "every step is answered"
	default:
		o.Offer = true
	}
	return o
}

// historyStep is the history's step; ok is false when it is to be left out
// (git is missing or too old, and there is no answer or history yet).
func historyStep() (step OnboardingStep, ok bool) {
	s := OnboardingStep{
		Name:  core.OnboardingHistory,
		Title: "Keep a history of chemOrc's settings files",
		Text: "chemOrc can keep a history of its own settings files. " +
			"Then you (or a helpdesk) can see each change later, and undo it. " +
			"It is not a backup of your data.",
		Cost:          "A few MB in this folder. It uses git (2.32 or newer).",
		UndoCLI:       fmt.Sprintf("You can turn it off any time: `%s system history disable`.", core.CommandForCLI),
		UndoDashboard: "You can turn it off any time: Advanced → History of chemOrc's Files.",
		Place:         "Advanced → History of chemOrc's Files",
		Action:        "Turn on",
		Recommended:   true,
	}
	switch answer := onboardingAnswer(s.Name); {
	case history.HistoryEnabled():
		s.State = core.OnboardingDone
	case answer != "":
		s.State = answer
	default:
		if err := OnboardingGitCheck(); err != nil {
			core.LogDebug("The onboarding leaves out the history step: %s", err.Error())
			return s, false
		}
		s.State = core.OnboardingPending
	}
	return s, true
}

// toolCost is what running a web tool costs. size: of its image on disk, in
// MB; containers: in words.
func toolCost(t *webtool.Tool, size int, containers string) string {
	return fmt.Sprintf("It is downloaded once (about %d MB on disk). %s all the time. "+
		"It uses one port on this computer (%d, or the next free one); other computers can't reach it.", size, containers, t.DefaultPort)
}

// toolStep completes the step of a web tool: how to undo it, and its state.
// panel: its heading on the Plugins page.
func toolStep(s OnboardingStep, panel string, airgapped bool) OnboardingStep {
	t := OnboardingTool(s.Name)
	s.Plugin = true
	s.UndoCLI = fmt.Sprintf("You can stop it any time: `%s system plugins %s stop`.", core.CommandForCLI, t.Companion.Name)
	s.Place = "Plugins → " + panel
	s.UndoDashboard = fmt.Sprintf("You can stop it any time: %s → Stop %s.", s.Place, t.Title)
	switch answer := onboardingAnswer(s.Name); {
	case t.Configured():
		s.State = core.OnboardingDone
		return s
	case answer != "":
		s.State = answer
		return s
	}
	s.State = core.OnboardingPending
	if airgapped {
		if missing := core.MissingImages(t.Companion.Images); len(missing) > 0 {
			s.State = core.OnboardingUnavailable
			s.Reason = fmt.Sprintf("%s needs the image(s) %s, which are not on this computer, and an air-gapped installation can't download them. "+
				"Load them by hand as the air-gap guide shows (%s), then set it up from the plug-ins.", t.Title, strings.Join(missing, ", "), core.AirgapGuideURL)
		}
	}
	return s
}

func glancesStep(airgapped bool) OnboardingStep {
	return toolStep(OnboardingStep{
		Name:  core.OnboardingGlances,
		Title: core.GlancesTitle + ": see how busy this computer is",
		Text: "It shows the processor, the memory, the disks and the running programs and containers of this computer, on one web page. " +
			"It helps when the ELN feels slow, and before a disk is full. It only shows; it can't change anything.",
		Cost:        toolCost(glances.Tool, 185, "One small container runs"),
		Action:      "Start the " + core.GlancesTitle,
		Recommended: true,
	}, core.GlancesTitle+" (Glances)", airgapped)
}

func dozzleStep(airgapped bool) OnboardingStep {
	return toolStep(OnboardingStep{
		Name:  core.OnboardingDozzle,
		Title: "Dozzle: see what every part of the ELN is doing, in your browser",
		Text: "Dozzle shows the live messages (logs) of every part of the ELN, and of chemOrc, on one web page. " +
			"It helps when something goes wrong, and when you ask someone for help.",
		Cost:        toolCost(dozzle.Tool, 100, "Two small containers run"),
		Action:      "Start Dozzle",
		Recommended: true,
	}, "Dozzle Log Viewer", airgapped)
}

// goaccessStep is the Network Dashboard's step. It reads the reverse proxy's
// log, so it is offered only once a proxy is set up (the proxy step comes
// before it): ok is false while there is none and the step is unanswered.
func goaccessStep(airgapped bool) (step OnboardingStep, ok bool) {
	s := toolStep(OnboardingStep{
		Name:  core.OnboardingGoAccess,
		Title: core.GoAccessTitle + ": see who visits",
		Text: "It shows how many people visit your instances, when, and which pages they open, read from the reverse proxy's log. " +
			"The last part of each visitor's address is left out.",
		Cost:        toolCost(goaccess.Tool, 35, "One small container runs"),
		Action:      "Start the " + core.GoAccessTitle,
		Recommended: true,
	}, core.GoAccessTitle+" (GoAccess)", airgapped)
	if s.State == core.OnboardingPending && !proxy.ProxyConfigured() {
		core.LogDebug("The onboarding leaves out the Network Dashboard step: no reverse proxy is set up")
		return s, false
	}
	return s, true
}

// telemetryStep is what the user may share: the monthly report and an e-mail
// address for the mailing list. ok is false when it is to be left out
// (nothing can be sent from here, and there is no answer yet).
func telemetryStep() (step OnboardingStep, ok bool) {
	s := OnboardingStep{
		Name:  core.OnboardingTelemetry,
		Title: "Help the Chemotion team",
		Text: "Two things help the developers, and both are off unless you agree: a small monthly report that shows how the ELN is used, " +
			"and your e-mail address, if you would like news about the ELN.",
		Cost:          "Nothing on this computer. The report is sent once a month, and only once you have an instance.",
		UndoCLI:       fmt.Sprintf("You can change your mind any time: `%s system telemetry`.", core.CommandForCLI),
		UndoDashboard: "You can change your mind any time: Instance → Installation → Telemetry.",
		Place:         "Instance → Installation → Telemetry",
		Sharing: &OnboardingSharing{
			Telemetry:   TelemetryExplained,
			TelemetryOn: TelemetryEnabled(),
			MailingList: RegisterExplained,
			Registered:  Registered(),
			PrivacyURL:  core.TelemetryPrivacyURL,
		},
	}
	switch answer := onboardingAnswer(s.Name); {
	case answer != "":
		s.State = answer
	case RegisterUnavailable() != "":
		core.LogDebug("The onboarding leaves out the telemetry step: %s", RegisterUnavailable())
		return s, false
	case TelemetryConsentDue() || RegisterOfferDue():
		s.State = core.OnboardingPending
	case TelemetryEnabled() || Registered():
		s.State = core.OnboardingDone
	default:
		s.State = core.OnboardingSkipped
	}
	return s, true
}

func proxyStep(airgapped bool) OnboardingStep {
	s := OnboardingStep{
		Name:  core.OnboardingProxy,
		Title: "Reverse proxy: the web address people use, with HTTPS",
		Text: "A reverse proxy gives the ELN a proper web address, such as eln.example.org, and encrypts everything with HTTPS. " +
			"You need one as soon as other people use the ELN. " +
			"It needs a host name and a choice of certificates, so you may well set it up later.",
		Cost:          "One more container runs all the time. It uses the web ports of this computer (80 and 443, unless you pick others).",
		UndoCLI:       fmt.Sprintf("You can set it up, change or stop it later: `%s system plugins proxy`.", core.CommandForCLI),
		UndoDashboard: "You can set it up, change or stop it later: Plugins → Reverse Proxy Settings.",
		Place:         "Plugins → Reverse Proxy Settings",
		Recommended:   false,
		Plugin:        true,
	}
	all := []OnboardingChoice{
		{Value: "nginx", Label: "nginx", Text: "Simple and light. A good choice for one ELN. Can get its certificates from Let's Encrypt and renews them by itself."},
		{Value: "traefik", Label: "Traefik", Text: "A good choice for several ELNs. Can get its certificates from Let's Encrypt and renews them by itself."},
		{Value: "apache", Label: "Apache", Text: "Choose it if people should sign in with their university account (Shibboleth), which you set up afterwards. Can get its certificates from Let's Encrypt and renews them by itself."},
	}
	for _, c := range all {
		if airgapped {
			if len(core.MissingImages(onboardingProxyImages[c.Value])) > 0 {
				continue // its image can't be fetched
			}
		}
		s.Choices = append(s.Choices, c)
	}
	switch answer := onboardingAnswer(s.Name); {
	case proxy.ProxyConfigured():
		s.State = core.OnboardingDone
	case answer != "":
		s.State = answer
	case len(s.Choices) == 0:
		s.State = core.OnboardingUnavailable
		s.Reason = fmt.Sprintf("The proxy's images are not on this computer, and an air-gapped installation can't download them. "+
			"Load them by hand as the air-gap guide shows (%s), then set the proxy up from the plug-ins.", core.AirgapGuideURL)
	default:
		s.State = core.OnboardingPending
	}
	return s
}

// RecordOnboarding stores the answer (OnboardingDone or OnboardingSkipped)
// of a step, with a decision line saying why. A dry run stores nothing.
func RecordOnboarding(step, answer, reason string) error {
	if !slices.Contains(OnboardingSteps, step) {
		return core.ToError("unknown onboarding step %q (one of: %s)", step, strings.Join(OnboardingSteps, ", "))
	}
	if answer != core.OnboardingDone && answer != core.OnboardingSkipped {
		return core.ToError("unknown onboarding answer %q (%s or %s)", answer, core.OnboardingDone, core.OnboardingSkipped)
	}
	core.LogDecision("", "onboarding "+step).Str("choice", answer).Str("reason", reason).
		Msgf("Onboarding: %s %s", step, answer)
	if core.DryRun() {
		core.LogInfo("[DRY-RUN] Would note the onboarding step %s as %s.", step, answer)
		return nil
	}
	core.Conf.Set(onboardingKey(step), answer)
	return core.WriteConfig(!core.ExistingFile(core.Conf.ConfigFileUsed()))
}

// onboardingConfigExists writes chem_orc.yml when there is none yet: the
// history is kept beside it, and the answers are stored in it.
func onboardingConfigExists() error {
	if core.ExistingFile(core.Conf.ConfigFileUsed()) || core.DryRun() {
		return nil
	}
	return core.WriteConfig(true)
}

// OnboardingEnableHistory is the history step's "yes": it turns the history
// on (iface: who asked, for its first record) and notes the step as done.
func OnboardingEnableHistory(iface string) (err error) {
	done := core.ActionStart("onboarding history", "")
	defer func() { done(err, recover()) }()
	if err = onboardingConfigExists(); err != nil {
		return err
	}
	if err = history.HistoryEnable(iface); err != nil {
		return err
	}
	return RecordOnboarding(core.OnboardingHistory, core.OnboardingDone, "turned on")
}

// OnboardingStartTool is the "yes" of a web tool's step: the tool with its
// usual settings on the first free port from its default, started (which
// pulls its image when it isn't there: the time it took is logged), and the
// step noted as done. It returns the port. It refuses while the step is
// unavailable or not offered.
func OnboardingStartTool(name string) (port int, err error) {
	t, ok := onboardingTools[name]
	if !ok {
		return 0, core.ToError("the onboarding step %q starts no web tool", name)
	}
	done := core.ActionStart("onboarding "+name, "")
	defer func() { done(err, recover()) }()
	step := OnboardingStatus().Step(name)
	switch {
	case step == nil && name == core.OnboardingGoAccess:
		return 0, core.ToError("%s", core.GoAccessNeedsProxy)
	case step == nil:
		return 0, core.ToError("the onboarding has no step %q here", name)
	case step.State == core.OnboardingUnavailable:
		return 0, core.ToError("%s", step.Reason)
	}
	if err = onboardingConfigExists(); err != nil {
		return 0, err
	}
	configured := t.tool.Configured()
	if port, err = t.tool.FreePort(); err != nil {
		return 0, err
	}
	if err = t.configure(port); err != nil {
		return 0, err
	}
	timed := core.TimeStep("", name+" start (may pull its image)")
	err = t.tool.Start()
	timed(err)
	if err != nil {
		if !configured {
			onboardingForgetTool(t.tool)
		}
		return 0, err
	}
	return port, RecordOnboarding(name, core.OnboardingDone, "started")
}

// onboardingForgetTool takes back the configuration of a tool that did not
// start, so that its step doesn't count as done and is offered again.
func onboardingForgetTool(t *webtool.Tool) {
	if err := t.Stop(); err != nil {
		core.LogWarn(err, "Could not take down what had started of %s.", t.Title)
	}
	if err := os.Remove(t.Companion.ComposePath()); err != nil && !os.IsNotExist(err) {
		core.LogWarn(err, "Could not remove the configuration of %s, which did not start.", t.Title)
	}
}

// OnboardingShare is the telemetry step's "yes": the monthly report
// (telemetry), an e-mail address for the mailing list (email, "" for none),
// or both. The address is checked before anything is done. Both questions
// count as asked for this version. An address that can't be delivered is an
// error, and the step stays open: it can be sent again, or skipped.
func OnboardingShare(telemetry bool, email string) (err error) {
	done := core.ActionStart("onboarding "+core.OnboardingTelemetry, "")
	defer func() { done(err, recover()) }()
	email = strings.TrimSpace(email)
	if !telemetry && email == "" {
		return core.ToError("nothing was chosen to share")
	}
	if reason := RegisterUnavailable(); reason != "" {
		return core.ToError("%s: nothing can be sent", reason)
	}
	if email != "" {
		if err = RegisterEmailValidate(email); err != nil {
			return err
		}
	}
	if err = onboardingConfigExists(); err != nil {
		return err
	}
	if telemetry && !TelemetryEnabled() && !core.DryRun() {
		if err = EnableTelemetry(); err != nil {
			return err
		}
	}
	if email != "" {
		if _, err = RegisterForMailingList(email); err != nil {
			return core.ToError("the e-mail address could not be sent (details in the log); try again, or leave it out")
		}
	}
	return onboardingSharingAnswered(core.OnboardingDone, "agreed")
}

// OnboardingShareNothing is the telemetry step's "no". What was agreed to
// before stays as it is.
func OnboardingShareNothing() error {
	if TelemetryEnabled() || Registered() {
		return onboardingSharingAnswered(core.OnboardingDone, "agreed before")
	}
	return onboardingSharingAnswered(core.OnboardingSkipped, "declined")
}

// onboardingSharingAnswered notes that both questions were asked, so that
// they come back only after an upgrade, and the step's answer.
func onboardingSharingAnswered(answer, reason string) error {
	if !core.DryRun() {
		if err := RecordTelemetryAsked(); err != nil {
			return err
		}
		if err := RecordRegisterAsked(); err != nil {
			return err
		}
	}
	return RecordOnboarding(core.OnboardingTelemetry, answer, reason)
}
