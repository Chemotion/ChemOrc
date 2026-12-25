package cli

import (
	"errors"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// The CLI's side of the onboarding (engine/onboarding.go): before the first
// instance exists, an interactive run of `chemOrc` goes through its steps,
// with the explanation under each question. Then the root menu offers
// install.

// The onboarding's calls into engine; tests replace them.
var (
	onboardingStatus        = engine.OnboardingStatus
	onboardingRecord        = engine.RecordOnboarding
	onboardingEnableHistory = engine.OnboardingEnableHistory
	onboardingStartTool     = engine.OnboardingStartTool
	onboardingShare         = engine.OnboardingShare
	onboardingShareNothing  = engine.OnboardingShareNothing
	// the first instance: made with its download left for later, then set up
	// (images downloaded, started if asked) once the questions are answered
	onboardingCreateInstance = createFirstInstance
	onboardingSetUpInstance  = setUpFirstInstance
	// onboardingConfigureProxy is configureProxyFromOnboarding (set in
	// init: it reaches rootCmd, whose run reaches it).
	onboardingConfigureProxy func(proxyType string) error
)

// configureProxyFromOnboarding runs `system plugins proxy configure` for
// the chosen type: the same questions as the command itself.
func configureProxyFromOnboarding(proxyType string) error {
	return dispatch(rootCmd, []string{"system", "plugins", "proxy", "configure", "--type", proxyType})
}

func init() { onboardingConfigureProxy = configureProxyFromOnboarding }

// firstInstance is the instance the onboarding made: its name, its address
// and whether it is turned on once its images are downloaded; name is empty
// when none was made.
type firstInstance struct {
	name, address string
	start         bool
	// admin replaces the default admin account once the instance has
	// started (nil: the default one stays); kept in this process only
	admin *engine.AdminAccount
}

// createFirstInstance asks what `instance new fresh` asks (the name, the
// address, the ELN version, the extra options, the admin account) and makes the instance
// without downloading its images: that is done once the other questions are
// answered (setUpFirstInstance). Declining the first question makes none.
func createFirstInstance() (firstInstance, error) {
	details := map[string]string{}
	create, err := processInstanceCreateCmd(newInstanceRootCmd, details)
	if err != nil || !create {
		return firstInstance{}, err
	}
	start, err := freshExtras(newInstanceRootCmd, details)
	if err != nil {
		return firstInstance{}, err
	}
	admin, err := freshAdmin(newInstanceRootCmd, start)
	if err != nil {
		return firstInstance{}, err
	}
	details[engine.DetailDeferSetup] = "true"
	if err := engine.InstanceCreate(details); err != nil {
		return firstInstance{}, toError("failed to create instance: %w", err)
	}
	return firstInstance{name: details["givenName"], address: details["accessAddress"], start: start, admin: admin}, nil
}

// setUpFirstInstance downloads the images of the instance (Docker shows its
// own progress) and turns it on when that was asked.
func setUpFirstInstance(f firstInstance) error {
	consoleln("Downloading the images of " + f.name + "...")
	if err := engine.InstanceSetup(f.name); err != nil {
		return err
	}
	if f.start {
		if err := startNewInstance(f.name); err != nil {
			return err
		}
		core.ShowDone("Your instance is created and started. It can be found at: %s", "", f.address)
		setUpGivenAdmin(f.name, f.admin)
		return nil
	}
	core.ShowDone("Your instance is created. Once switched on, it can be found at: %s", "", f.address)
	return nil
}

// onboardingLater is the proxy step's "not now" answer, its default.
const onboardingLater = "later - set it up another time"

// onboardingExplanation is what is said under a step's question.
func onboardingExplanation(s engine.OnboardingStep) string {
	return s.Text + "\nWhat it costs: " + s.Cost + "\n" + s.UndoCLI
}

// onboardingHeading is a step's title, marked when it is a plugin.
func onboardingHeading(s engine.OnboardingStep) string {
	switch {
	case !s.Plugin:
		return s.Title
	case core.AccessibleRun():
		return "[Plugin] " + s.Title
	}
	return "📌 Plugin · " + s.Title
}

// offerOnboarding offers the onboarding's pending steps, once: only
// interactively (never in quiet mode, without a terminal or in a dry run),
// while no instance exists, and while a step is unanswered. An answer is
// stored as soon as it is given; a step whose action fails is not, so it
// is offered again next time.
func offerOnboarding(cmd *cobra.Command) error {
	switch {
	case quietMode():
		return nil
	case !stdioIsTerminal() || core.DryRun() || core.PendingMigration != "" || !engine.ConfigWritable():
		core.ZLog.Debug().Msg("The onboarding is not offered: no terminal, a dry run, a pending takeover, or the dashboard holds the configuration")
		return nil
	}
	o := onboardingStatus()
	if !o.Offer {
		core.ZLog.Debug().Msgf("The onboarding is not offered: %s", o.Reason)
		return nil
	}
	release, ok := lockForOffer(cmd, "onboarding")
	if !ok {
		return nil
	}
	defer release()
	consoleln("\n" + o.Welcome)
	consoleln("\nFirst, your first instance. " + o.FirstInstance + " It is created now and downloaded after the questions below.")
	first, err := onboardingCreateInstance()
	if err != nil {
		return err
	}
	var tools []string // the plugins to start at the end
	for _, name := range engine.OnboardingSteps {
		// as it stands now: an earlier step may have changed it (the
		// Network Dashboard's step appears once a proxy is set up)
		step := onboardingStatus().Step(name)
		if step == nil {
			continue
		}
		switch step.State {
		case core.OnboardingUnavailable:
			core.LogDecision("", "onboarding "+step.Name).Str("choice", "not offered").Str("reason", step.Reason).Msgf("Onboarding: %s is not available here", step.Name)
			core.ZBoth.Info().Msgf("%s: not available here. %s", step.Title, step.Reason)
			continue
		case core.OnboardingPending:
		default:
			continue
		}
		switch step.Name {
		case core.OnboardingHistory:
			err = onboardHistory(*step)
		case core.OnboardingProxy:
			err = onboardProxy(*step)
		case core.OnboardingTelemetry:
			err = onboardTelemetry(*step)
		default:
			var yes bool
			if yes, err = onboardTool(*step); yes {
				tools = append(tools, step.Name)
			}
		}
		if err != nil {
			return err
		}
	}
	if first.name != "" {
		if err := onboardingSetUpInstance(first); err != nil {
			if errors.Is(err, core.ErrPullCancelled) {
				return err
			}
			core.LogDecision(first.name, "onboarding instance").Str("choice", "failed").Err(err).Msg("Onboarding: the setup of the first instance failed")
			core.ZBoth.Warn().Err(err).Msgf("The instance %s is created, but its setup did not work. `%s on` tries again.", first.name, core.CommandForCLI)
		}
	}
	if err := startOnboardingTools(tools); err != nil {
		return err
	}
	if first.name == "" {
		consoleln("\nNext: create your first instance. " + o.FirstInstance + " Pick install in the menu below.")
	}
	return nil
}

// onboardFailed reports a step whose action failed: said, and not stored,
// so it is offered again next time. A cancelled prompt ends the run.
func onboardFailed(step string, err error) error {
	if errors.Is(err, errUserCancelled) || errors.Is(err, errUserExit) || errors.Is(err, core.ErrPullCancelled) {
		return err
	}
	core.LogDecision("", "onboarding "+step).Str("choice", "failed").Err(err).Msgf("Onboarding: %s failed; it is offered again next time", step)
	core.ZBoth.Warn().Err(err).Msgf("That did not work; %s offers it again next time.", core.NameCLI)
	return nil
}

func onboardHistory(step engine.OnboardingStep) error {
	yes, err := confirmDescribed(step.Title+"?", onboardingExplanation(step), step.Recommended)
	if err != nil {
		return err
	}
	if !yes {
		return onboardingRecord(step.Name, core.OnboardingSkipped, "declined")
	}
	if err := onboardingEnableHistory(historyIface()); err != nil {
		return onboardFailed(step.Name, err)
	}
	core.ShowDone("The history of chemOrc's files is on.", "")
	return nil
}

// onboardTool is the step of a web tool: yes says it is to be started, at the
// end, together with the instance's download (startOnboardingTools); no is
// stored as the answer.
func onboardTool(step engine.OnboardingStep) (yes bool, err error) {
	yes, err = confirmDescribed(step.Action+" now?", onboardingHeading(step)+"\n"+onboardingExplanation(step), step.Recommended)
	if err != nil {
		return false, err
	}
	if !yes {
		return false, onboardingRecord(step.Name, core.OnboardingSkipped, "declined")
	}
	return true, nil
}

// startOnboardingTools starts the web tools that were answered yes. A tool
// that fails is said and offered again next time.
func startOnboardingTools(names []string) error {
	for _, name := range names {
		tool := engine.OnboardingTool(name)
		// No spinner: Docker shows its own progress, which a spinner would draw over.
		consoleln("Starting " + tool.Title + " (the first time, it is downloaded)...")
		if _, err := onboardingStartTool(name); err != nil {
			if err := onboardFailed(name, err); err != nil {
				return err
			}
			continue
		}
		core.ShowDone(tool.Title+" is running.", "")
		announceWebTool(tool)
	}
	return nil
}

// onboardTelemetry asks what the user wants to share: the monthly report,
// then the mailing list, each off unless agreed to.
func onboardTelemetry(step engine.OnboardingStep) error {
	consoleln("\n" + step.Title + "\n" + onboardingExplanation(step))
	telemetry, email := false, ""
	var err error
	if !step.Sharing.TelemetryOn {
		if telemetry, err = confirmTelemetry(); err != nil {
			return err
		}
	}
	if !step.Sharing.Registered {
		if email, err = askMailingListAddress(); err != nil {
			return err
		}
	}
	if !telemetry && email == "" {
		return onboardingShareNothing()
	}
	if err := onboardingShare(telemetry, email); err != nil {
		return onboardFailed(step.Name, err)
	}
	core.ShowDone("Thank you for helping.", "share what you agreed to")
	return nil
}

func onboardProxy(step engine.OnboardingStep) error {
	options := []string{onboardingLater}
	byOption := map[string]string{}
	for _, c := range step.Choices {
		option := c.Label + " - " + c.Text
		options = append(options, option)
		byOption[option] = c.Value
	}
	choice, err := selectDescribed(onboardingHeading(step), onboardingExplanation(step), options)
	if err != nil {
		return err
	}
	proxyType, ok := byOption[choice]
	if !ok {
		return onboardingRecord(step.Name, core.OnboardingSkipped, "later")
	}
	core.LogDecision("", "onboarding proxy type").Str("choice", proxyType).Msgf("Onboarding: setting up the reverse proxy with %s", strings.TrimSpace(choice))
	if err := onboardingConfigureProxy(proxyType); err != nil {
		return onboardFailed(step.Name, err)
	}
	return onboardingRecord(step.Name, core.OnboardingDone, "configured "+proxyType)
}
