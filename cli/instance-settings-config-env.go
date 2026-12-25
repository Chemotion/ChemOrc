package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/spf13/cobra"
)

// The questions of `instance settings config set .env`: the settings the
// catalogue describes, asked by group and by their kind, with what the
// catalogue says about each as its explanation. Answers are kept until the
// user saves them all together.

// Entries of the menu besides the groups.
const (
	envMenuOther  = "Other variable"
	envMenuMail   = "Send a test e-mail"
	envMenuSave   = "Save and finish"
	envMenuCancel = "Cancel"
)

// Answers of a saved secret.
const (
	envSecretKeep   = "Keep it"
	envSecretChange = "Change it"
	envSecretRemove = "Remove it"
)

// envQuestions are the answers given so far: the settings changed, by the
// variable's name, as they are to be written.
type envQuestions struct {
	instance   string
	settings   config.EnvSettings
	values     map[string]string
	wasRunning bool
	otherSaved bool // a variable of its own was saved on the way
}

func newEnvQuestions(instance string) (*envQuestions, error) {
	settings, err := config.GetEnvSettings(instance)
	if err != nil {
		return nil, toError("failed to read the settings of %s: %w", instance, err)
	}
	return &envQuestions{instance: instance, settings: settings, values: map[string]string{},
		wasRunning: core.InstanceStatus(instance) == core.StatusUp}, nil
}

// changedIn is the number of settings of the group that have a new value.
func (q *envQuestions) changedIn(g config.EnvGroupValues) int {
	n := 0
	for _, s := range g.Settings {
		if _, ok := q.values[s.Name]; ok {
			n++
		}
	}
	return n
}

// run asks until the user saves or cancels.
func (q *envQuestions) run() error {
	for {
		entries := []string{}
		groups := map[string]config.EnvGroupValues{}
		for _, g := range q.settings.Groups {
			entry := g.Title
			if n := q.changedIn(g); n > 0 {
				entry += fmt.Sprintf(" (%d changed)", n)
			}
			entries = append(entries, entry)
			groups[entry] = g
		}
		entries = append(entries, envMenuOther, envMenuMail, envMenuSave, envMenuCancel)
		choice, err := prompter.Select("Which settings do you want to change?", entries)
		if err != nil {
			return err
		}
		switch choice {
		case envMenuOther:
			err = q.askOther()
		case envMenuMail:
			err = q.askTestMail()
		case envMenuSave:
			if done, err := q.save(); err != nil || done {
				return err
			}
		case envMenuCancel:
			return q.cancel()
		default:
			err = q.askGroup(groups[choice])
		}
		if err != nil {
			return err
		}
	}
}

func (q *envQuestions) askGroup(g config.EnvGroupValues) error {
	for _, s := range g.Settings {
		if err := q.ask(s); err != nil {
			return err
		}
	}
	return nil
}

// ask puts one setting's question; an answer equal to what the file has
// leaves nothing to write.
func (q *envQuestions) ask(s config.EnvSettingValue) error {
	explanation := s.Help
	if s.Problem != "" {
		explanation += fmt.Sprintf("\nThe value now in the file %s.", s.Problem)
	}
	explanation += "\n(" + s.Name + ")"
	set := func(value, saved string) {
		if value == saved {
			delete(q.values, s.Name)
		} else {
			q.values[s.Name] = value
		}
	}
	switch s.Kind {
	case config.EnvSwitch:
		on := s.Enabled
		if v, changed := q.values[s.Name]; changed {
			on = v == s.On
		}
		answer, err := confirmDescribed(s.Title+"?", explanation, on)
		if err != nil {
			return err
		}
		if answer == s.Enabled {
			delete(q.values, s.Name)
		} else if answer {
			q.values[s.Name] = s.On
		} else {
			q.values[s.Name] = s.Off
		}
	case config.EnvChoice:
		now := s.Value
		if v, changed := q.values[s.Name]; changed {
			now = v
		}
		labels, values := envChoices(s, now)
		label, err := selectDescribed(s.Title+":", explanation, labels)
		if err != nil {
			return err
		}
		for i, l := range labels {
			if l == label {
				set(values[i], s.Value)
			}
		}
	case config.EnvNumber, config.EnvText:
		now := s.Value
		if v, changed := q.values[s.Name]; changed {
			now = v
		}
		title := s.Title
		if s.Unit != "" {
			title += " (" + s.Unit + ")"
		}
		if s.Default != "" {
			explanation += "\nEmpty: " + s.Default + "."
		}
		if s.Example != "" {
			explanation += "\nFor example: " + s.Example
		}
		answer, err := stringDescribed(title+":", explanation, now, func(v string) error {
			if problem := s.EnvSetting.Problem(strings.TrimSpace(v)); problem != "" {
				return fmt.Errorf("%s %s", s.Title, problem)
			}
			return nil
		})
		if err != nil {
			return err
		}
		set(strings.TrimSpace(answer), s.Value)
	case config.EnvSecret:
		return q.askSecret(s, explanation)
	}
	return nil
}

// envChoices are the labels and the values of a choice, the one it has now
// first; a value the list doesn't have is kept as an entry of its own.
func envChoices(s config.EnvSettingValue, now string) (labels, values []string) {
	known := false
	for _, c := range s.Choices {
		if c.Value == now {
			known = true
			labels, values = append([]string{c.Label}, labels...), append([]string{c.Value}, values...)
		} else {
			labels, values = append(labels, c.Label), append(values, c.Value)
		}
	}
	if !known && now != "" {
		labels, values = append([]string{"As it is now: " + now}, labels...), append([]string{now}, values...)
	}
	return labels, values
}

// askSecret asks for a secret that is not shown. Left empty it stays as it
// is; a saved one can also be removed.
func (q *envQuestions) askSecret(s config.EnvSettingValue, explanation string) error {
	if s.HasValue {
		action, err := selectDescribed(s.Title+" (saved):", explanation, []string{envSecretKeep, envSecretChange, envSecretRemove})
		if err != nil {
			return err
		}
		switch action {
		case envSecretRemove:
			q.values[s.Name] = ""
			return nil
		case envSecretKeep:
			delete(q.values, s.Name)
			return nil
		}
	} else {
		consoleln(explanation)
	}
	answer, err := hiddenInput(s.Title + " (leave empty to keep it as it is):")
	if err != nil {
		return err
	}
	if answer == "" {
		delete(q.values, s.Name)
	} else {
		q.values[s.Name] = answer
	}
	return nil
}

// askConfigValue asks for the value of key, hidden when it looks like a
// secret's.
func askConfigValue(key string) (string, error) {
	if core.IsSecretName(key) {
		return hiddenInput("Enter the value (it is not shown):")
	}
	return prompter.String("Enter the value:", nil)
}

// askOther asks for a variable the catalogue doesn't have, as the command
// does without --key; it is saved at once.
func (q *envQuestions) askOther() error {
	key, err := prompter.String("Enter the config key to set (dotted, e.g. chemspectra.url):", textValidate)
	if err != nil {
		return err
	}
	if _, ok := config.FindEnvSetting(key); ok {
		core.ZBoth.Warn().Msgf("%s is one of the settings above; change it there.", key)
		return nil
	}
	value, err := askConfigValue(key)
	if err != nil {
		return err
	}
	changed, err := config.SetStructuredConfigValue(q.instance, "env", key, value, "")
	if err != nil {
		core.ZBoth.Warn().Err(err).Msgf("Failed to set %s.", key)
		return nil
	}
	q.otherSaved = q.otherSaved || changed
	core.ShowDone("Configuration key %s successfully set in %s for instance %s.", "set configuration key %s in %s for instance %s", key, core.InstanceEnvFilename, q.instance)
	return nil
}

// askTestMail sends a test e-mail with the answers, saved or not.
func (q *envQuestions) askTestMail() error {
	to, err := prompter.String("Send the test e-mail to:", emailValidate)
	if err != nil {
		return err
	}
	if err := engine.SendTestMail(q.instance, to, q.values); err != nil {
		core.ZLog.Warn().Err(engine.WithoutEmails(err)).Msg("The test e-mail was not sent")
		consoleln(core.Paint(err.Error(), core.TextYellow))
		return nil
	}
	showTestMailSent(to)
	return nil
}

// showTestMailSent says that the test e-mail to an address was accepted; the
// log leaves the address out.
func showTestMailSent(to string) {
	if core.DryRun() {
		return // the engine said what it would do
	}
	core.InfoWithSecret(toSprintf("The mail server accepted the test e-mail to %s. Look whether it arrives, in the spam folder too.", to), to)
}

// save writes the answers; done is false when the values can't be used
// (what is wrong was said, the questions go on).
func (q *envQuestions) save() (done bool, err error) {
	changed, err := config.SetEnvSettings(q.instance, q.values)
	if errors.Is(err, config.ErrEnvSetting) {
		core.ZBoth.Warn().Msg(err.Error())
		return false, nil
	}
	if err != nil {
		return false, toError("failed to save the settings of %s: %w", q.instance, err)
	}
	core.ShowDone("The settings of %s are saved.", "save the settings of %s", q.instance)
	warnEnvSettings(q.instance)
	return true, offerConfigRestart(q.instance, q.wasRunning, changed || q.otherSaved)
}

// cancel leaves after asking when answers would be lost.
func (q *envQuestions) cancel() error {
	if len(q.values) > 0 {
		discard, err := prompter.Confirm("Throw away the settings you changed?", false)
		if err != nil {
			return err
		}
		if !discard {
			return q.run()
		}
	}
	core.ZBoth.Info().Msg("Operation cancelled.")
	if q.otherSaved {
		return offerConfigRestart(q.instance, q.wasRunning, true)
	}
	return nil
}

// warnEnvSettings says what in the file does nothing or doesn't go together.
func warnEnvSettings(instance string) {
	settings, err := config.GetEnvSettings(instance)
	if err != nil {
		return
	}
	for _, w := range settings.Warnings {
		core.ZBoth.Warn().Msg(w.Text)
	}
}

// warnEnvKey warns when the value given with --key is one the ELN doesn't
// understand for a setting of the catalogue. It is saved all the same.
func warnEnvKey(key, value string) {
	if s, ok := config.FindEnvSetting(key); ok {
		if problem := s.Problem(value); problem != "" {
			core.ZBoth.Warn().Msgf("%s (%s) %s. It is saved as given.", s.Title, key, problem)
		}
	}
}

var configTestMailCmd = &cobra.Command{
	Use: "test-mail",
	// sends one e-mail; nothing is changed
	Annotations: traits(readOnly),
	Short:       "Send a test e-mail with the instance's saved mail settings",
	Long: "Send a test e-mail from the instance's ELN with the mail settings saved in its .env, and say whether the mail server " +
		"accepted it or why not. The instance has to be on: the ELN itself sends the e-mail. Nothing is changed. " +
		"Set the mail settings with `instance settings config set .env`.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		to, err := resolveString(cmd, "to", "Send the test e-mail to:", emailValidate)
		if err != nil {
			return err
		}
		if err := engine.SendTestMail(instanceName, to, nil); err != nil {
			return toError("%w", err)
		}
		showTestMailSent(to)
		return nil
	},
}

func init() {
	configTestMailCmd.Flags().StringP("name", "n", "", "Name of the instance")
	configTestMailCmd.Flags().String("to", "", "Address to send the test e-mail to")
	configInstanceCmd.AddCommand(configTestMailCmd)
}
