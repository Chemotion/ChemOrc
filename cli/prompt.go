package cli

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"

	prompt "charm.land/huh/v2"
	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
)

// checkPromptErr funnels the repeated huh prompt-error handling: nil passes,
// user-abort and other failures end the run with a consistent message.
func checkPromptErr(err error, what string) {
	switch {
	case err == nil:
	case errors.Is(err, errUserExit):
		panic(errUserExit)
	case errors.Is(err, errUserCancelled):
		panic(err) // the input ended (runForm): cancelled, like Ctrl-C
	case errors.Is(err, errNoTerminal):
		core.Fatal(err, "Can't ask for the %s", what)
	case errors.Is(err, prompt.ErrUserAborted):
		core.ZLog.Debug().Msgf("The %s prompt was cancelled by the user", what)
		panic(errUserCancelled) // Ctrl-C or Esc: Execute ends the run quietly
	default:
		core.Fatal(err, "Prompt failed! Check log. ABORT!")
	}
}

func selectOpt(acceptedOpts []string, msg string) string {
	return realSelectOpt(acceptedOpts, msg)
}

// newForm builds a huh form from the groups, in huh's accessible mode (plain
// prompts that a screen reader can follow, no redrawing) when this run is
// accessible. Every prompt of chemOrc is built here or by runField.
func newForm(groups ...*prompt.Group) *prompt.Form {
	return prompt.NewForm(groups...).WithAccessible(core.AccessibleRun())
}

// runField runs one huh field (select, confirm, input) as a form of its own,
// like huh.Run, but in accessible mode when this run is accessible.
func runField(field prompt.Field) error {
	return runForm(newForm(prompt.NewGroup(field)).WithShowHelp(false))
}

// runForm runs a form. huh v2.0.3's accessible prompts panic when their input
// ends (Ctrl-D, or piped answers running out: Select.RunAccessible indexes -1),
// which would crash chemOrc with a stack trace; an ended input is the user
// leaving, so it ends the run like Ctrl-C does: cancelled, exit code
// ExitCodeCancelled, because what was asked was not done.
//
// Without a terminal to answer from, nothing is asked: errNoTerminal.
func runForm(form *prompt.Form) (err error) {
	if !stdinIsTerminal() {
		return errNoTerminal
	}
	defer func() {
		if r := recover(); r != nil {
			if !core.AccessibleRun() {
				panic(r)
			}
			core.ZLog.Warn().Msgf("The prompt's input ended (%v); leaving", r)
			err = errInputEnded
		}
	}()
	return form.Run()
}

// styledOption is a choice whose display text (a label with colour codes)
// differs from the value that is returned when it is picked.
type styledOption struct {
	display, value string
}

// Prompt to select a value from a given set of values.
func realSelectOpt(acceptedOpts []string, msg string) (result string) {
	options := make([]styledOption, len(acceptedOpts))
	for i, opt := range acceptedOpts {
		options[i] = styledOption{opt, opt}
	}
	return realSelectStyled(options, msg)
}

// Prompt to select one of the given choices, each shown as its display text.
func realSelectStyled(choices []styledOption, msg string) (result string) {
	values := make([]string, len(choices))
	for i, c := range choices {
		values[i] = c.value
	}
	core.ZLog.Debug().Msgf("Selection prompt with options %s:", values)
	if msg == "" {
		if core.CurrentInstance == "" {
			msg = "Select one of the following"
		} else {
			msg = core.Paint(toSprintf("{%s} ", core.CurrentInstance), core.TextGreen, core.TextDim) + "Select one of the following"
		}
	}
	options := make([]prompt.Option[string], len(choices))
	for i, c := range choices {
		options[i] = prompt.NewOption(c.display, c.value)
	}
	sel := prompt.NewSelect[string]().Title(msg).Options(options...)
	var err error
	if core.AccessibleRun() {
		// No default in accessible mode: bound to a variable (Value), huh's
		// plain prompt takes an empty answer — or the end of the input — as
		// the current entry, so Ctrl-D or a stray Enter would run the first
		// item of a menu. Unbound, an empty answer asks again and the end of
		// the input ends the run (runForm).
		err = runField(sel)
		if v, ok := sel.GetValue().(string); ok {
			result = v
		}
	} else {
		err = runField(sel.Value(&result))
	}
	checkPromptErr(err, "selection")
	core.ZLog.Debug().Msgf("Selected option: %s", result)
	if result == core.ColoredExit {
		core.ZLog.Debug().Msgf("Chose to exit")
		// no error return here; raise the sentinel so Execute() unwinds cleanly
		// (deferred cleanups run, unlike with os.Exit)
		panic(errUserExit)
	}
	return
}

// Prompt to pick any number of options (space toggles, enter accepts);
// selected marks those picked at the start. Returns the indices, ascending.
func realMultiSelect(msg string, choices []string, selected []bool) (result []int) {
	core.ZLog.Debug().Msgf("Multiple-choice prompt with options %s:", choices)
	options := make([]prompt.Option[int], len(choices))
	for i, c := range choices {
		on := i < len(selected) && selected[i]
		options[i] = prompt.NewOption(c, i).Selected(on)
		if on {
			result = append(result, i)
		}
	}
	err := runField(prompt.NewMultiSelect[int]().Title(msg).Options(options...).Value(&result))
	checkPromptErr(err, "multiple-choice")
	slices.Sort(result)
	core.ZLog.Debug().Msgf("Selected options: %v", result)
	return result
}

// A simple yes or no question prompt. Yes = True, No = False.
func realSelectYesNo(question string, defValue bool) (result bool) {
	logQuestion("Binary question: %s; default is: "+strconv.FormatBool(defValue), question)
	result = defValue
	err := runField(prompt.NewConfirm().Title(question).Inline(true).Value(&result))
	checkPromptErr(err, "yes/no")
	core.ZLog.Debug().Msgf("Selected option: %t", result)
	return
}

// realConfirmDescribed is realSelectYesNo with an explanation under the
// question. huh's plain (accessible) prompt shows no description, so in
// accessible mode the explanation is printed as plain lines first.
func realConfirmDescribed(question, description string, defValue bool) (result bool) {
	if core.AccessibleRun() {
		consoleln(description)
		return realSelectYesNo(question, defValue)
	}
	logQuestion("Binary question: %s; default is: "+strconv.FormatBool(defValue), question)
	result = defValue
	err := runField(prompt.NewConfirm().Title(question).Description(description).Value(&result))
	checkPromptErr(err, "yes/no")
	core.ZLog.Debug().Msgf("Selected option: %t", result)
	return
}

// realSelectDescribed is realSelectOpt with an explanation under the
// question (printed first in accessible mode, as realConfirmDescribed).
func realSelectDescribed(msg, description string, options []string) (result string) {
	if core.AccessibleRun() {
		consoleln(description)
		return realSelectOpt(options, msg)
	}
	core.ZLog.Debug().Msgf("Selection prompt with options %s:", options)
	opts := make([]prompt.Option[string], len(options))
	for i, o := range options {
		opts[i] = prompt.NewOption(o, o)
	}
	err := runField(prompt.NewSelect[string]().Title(msg).Description(description).Options(opts...).Value(&result))
	checkPromptErr(err, "selection")
	core.ZLog.Debug().Msgf("Selected option: %s", result)
	return
}

// realGetStringDescribed is realGetString with an explanation under the
// question (printed first in accessible mode, as realConfirmDescribed); the
// text starts as def and may be empty.
func realGetStringDescribed(msg, description, def string, validator func(string) error) (result string) {
	if core.AccessibleRun() {
		consoleln(description)
		if def == "" {
			return realGetString(msg, nil, validator)
		}
		return realGetString(msg, []string{def}, validator)
	}
	logQuestion("String prompt with message: %s", msg)
	result = def
	err := runField(prompt.NewInput().Title(msg).Description(description).Validate(nonNilValidator(validator)).Value(&result))
	checkPromptErr(err, "text input")
	logAnswer(msg, result)
	return
}

func emailValidate(input string) (err error) {
	return core.EmailValidate(input)
}

func textValidate(input string) (err error) {
	return core.TextValidate(input)
}

func passwordValidate(input string) (err error) {
	return core.PasswordValidate(input)
}

// shaListValidate checks a list of full commit SHAs separated by spaces.
func shaListValidate(input string) error {
	shas := strings.Fields(input)
	if len(shas) == 0 {
		return toError("can not accept empty value")
	}
	for _, sha := range shas {
		if !fullSHAPattern.MatchString(sha) {
			return toError("%q is not a full 40-character commit SHA", sha)
		}
	}
	return nil
}

var fullSHAPattern = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

func nameValidate(input string) (err error) {
	return core.NameValidate(input)
}

func instanceValidate(input string) (err error) {
	return core.InstanceValidate(input)
}

func addressValidate(input string) (err error) {
	return core.AddressValidate(input)
}

// promptAddress asks for a web address. The answer starts as
// core.AddressPrefill, which the user may delete; each entry is checked
// (core.AddressValidate) and the reason of a refusal is shown before the
// question is asked again.
func promptAddress(msg string) (string, error) {
	return prompter.String(msg, addressValidate, core.AddressPrefill)
}

// portValidate checks that input is a well-formed TCP port number and that
// nothing is currently listening on it. It's a best-effort, point-in-time
// check (not a reservation) — mainly meant to catch an obvious typo/conflict
// before writing a config, not to guarantee the port will still be free by
// the time the service actually starts. If the service being configured is
// itself already bound to that same port (e.g. re-running configure on an
// already-running Dozzle/proxy without changing the port), this will report
// it as "in use" even though re-selecting the same port is perfectly valid —
// stop the service first, or ignore the message and proceed if you're sure.
func portValidate(input string) (err error) {
	if err = textValidate(input); err != nil {
		return err
	}
	port, convErr := strconv.Atoi(input)
	if convErr != nil {
		return toError("port must be a number between 1 and %d", core.MaxPort)
	}
	return core.CheckPortAvailable(port)
}

// portValidateOwn is portValidate for something that may run already: the
// ports it holds itself are no collision.
func portValidateOwn(own []int) func(string) error {
	return func(input string) error {
		if port, err := strconv.Atoi(strings.TrimSpace(input)); err == nil && slices.Contains(own, port) {
			return nil
		}
		return portValidate(input)
	}
}

// portNumberValidate checks only that input is a well-formed TCP port
// number (1 to MaxPort) — unlike portValidate, it does NOT check local
// availability. Used for values that name a REMOTE port (e.g. --ssh-port)
// — portValidate's "must be free right now" check doesn't apply to it.
func portNumberValidate(input string) (err error) {
	if input == "" {
		return nil
	}
	if err = textValidate(input); err != nil {
		return err
	}
	port, convErr := strconv.Atoi(input)
	if convErr != nil || port <= 0 || port > core.MaxPort {
		return toError("port must be a number between 1 and %d", core.MaxPort)
	}
	return nil
}

// newPathValidate accepts the path of a file to write, or a path or address
// that is checked when it is used: like fileValidate's, it may hold spaces
// and, on Windows, backslashes.
func newPathValidate(input string) error {
	if strings.TrimSpace(input) == "" {
		return toError("can not accept empty value")
	}
	if strings.ContainsAny(input, "\t\r\n") {
		return toError("a path can not have tabs or line breaks")
	}
	return nil
}

// fileValidate accepts the path of an existing file. Spaces and other
// characters are fine: paths reach engine as argv elements, never through a
// shell. (textValidate would reject valid paths with
// spaces, and overwrite the empty-input error with "does not exist".)
func fileValidate(input string) error {
	if input == "" {
		return toError("can not accept empty value")
	}
	if !core.ExistingFile(input) {
		return toError("this file does not exist")
	}
	return nil
}

// newInstanceValidate accepts a name a new instance may take: well-formed,
// not taken, not reserved (core.NewInstanceNameValidate). A reserved
// name's refusal is logged as a decision.
func newInstanceValidate(input string) error {
	if err := core.NewInstanceNameValidate(input); err != nil {
		_ = core.RefuseReservedName(input, "command line")
		return err
	}
	return nil
}

func getString(message string, suggestions []string, validator func(string) error) string {
	return realGetString(message, suggestions, validator)
}

// nonNilValidator guards against a nil validator func: huh calls it
// unconditionally on every submit, and a nil func value there panics inside
// bubbletea's event loop, which leaves the terminal stuck in raw/alt-screen
// mode (no output, needs Ctrl+C) since the panic isn't recovered with a
// terminal restore. Callers with no real validation (e.g. typed-confirmation
// prompts) pass nil, so this gives it a no-op rather than relying on every
// call site to remember.
func nonNilValidator(validator func(string) error) func(string) error {
	if validator == nil {
		return func(string) error { return nil }
	}
	return validator
}

// Get user input in form of a string by giving them the message.
func realGetString(message string, suggestions []string, validator func(string) error) (result string) {
	logQuestion("String prompt with message: %s", message)
	validator = nonNilValidator(validator)
	var err error
	switch len(suggestions) {
	case 0:
		err = runField(prompt.NewInput().Title(message).Inline(true).Validate(validator).Value(&result))
	case 1:
		// A single "suggestion" is really just a default value to prefill, not a
		// list to pick from. huh's Value() accessor reads the bound variable's
		// current content as the initial (editable) input text, so pre-seeding
		// `result` here shows it as a normal inline default the user can accept
		// with Enter or overwrite — instead of the multi-option "Suggested
		// options: ..." description below, which reads oddly with only one entry
		// (e.g. "Suggested options:\n and 8080.").
		result = suggestions[0]
		err = runField(prompt.NewInput().Title(message).Inline(true).Validate(validator).Value(&result))
	default:
		err = runForm(newForm(prompt.NewGroup(prompt.
			NewInput().Title(message).
			Suggestions(suggestions).
			Description("Suggested options:\n" + strings.Join(suggestions[:len(suggestions)-1], ", ") + " and " + suggestions[len(suggestions)-1] + ".").
			Inline(false).Validate(validator).Value(&result))))
	}
	checkPromptErr(err, "text input")
	logAnswer(message, result)
	return
}

// personalQuestions start the questions whose answers are never logged: who
// a person is, or the login of a storage or a mail server. (E-mail addresses
// are taken out of every answer.)
var personalQuestions = []string{registerEmailPrompt, storageLoginPrompt, adminFirstNamePrompt, adminLastNamePrompt, alertUserPrompt}

// unloggedAnswer reports whether the answer to the prompt message stays out
// of the log.
func unloggedAnswer(message string) bool {
	return aboutUsers(lastCommand) || slices.ContainsFunc(personalQuestions, func(q string) bool { return strings.HasPrefix(message, q) })
}

// logQuestion logs a question; format has one %s for it. The questions about
// the ELN's users repeat their names, so they are left out.
func logQuestion(format, question string) {
	if aboutUsers(lastCommand) {
		question = core.Redacted
	}
	core.ZLog.Debug().Msgf(format, core.WithoutEmails(question))
}

// logAnswer logs the answer to the prompt message, without what names a
// person.
func logAnswer(message, answer string) {
	if unloggedAnswer(message) {
		answer = core.Redacted
	}
	core.ZLog.Debug().Msgf("Given answer: %s", core.WithoutEmails(answer))
}

// realGetSecret asks for one hidden value (no confirmation, may be empty);
// the answer is never logged.
func realGetSecret(message string) (secret string) {
	core.ZLog.Debug().Msgf("Hidden input prompt with message: %s", message)
	err := runField(prompt.NewInput().Title(message).EchoMode(prompt.EchoModePassword).Inline(true).Value(&secret))
	checkPromptErr(err, "hidden input")
	core.ZLog.Debug().Msg("Given answer: " + core.Redacted)
	return
}

// to select an instance, gives a list to select from if 4 or less, else a text input
func selectInstance(action string) (instance string) {
	listInstances := core.AllInstances()
	if len(listInstances) < 5 {
		instance = selectOpt(append(listInstances, core.ColoredExit), toSprintf("Please pick the instance to %s:", action))
	} else {
		core.ZLog.Debug().Msg("String prompt to select instance")
		instance = getString("Please name the instance to "+action, listInstances, instanceValidate)
	}
	return
}

func getPassword() string {
	return realGetPassword()
}

// to get a new password
func realGetPassword() (password string) {
	if zerolog.GlobalLevel() <= zerolog.DebugLevel {
		core.ZBoth.Warn().Err(toError("password in debug mode")).Msg("You are gathering password while in debug mode. " + core.Paint("!!! The password will be stored in the log file as plain-text !!!", core.TextRed) + " Exit now to avoid this.")
	}
	var confirm string
	err := runField(prompt.NewInput().Title("Please enter new password").
		Validate(passwordValidate).
		EchoMode(prompt.EchoModePassword).
		Inline(true).Value(&password))
	checkPromptErr(err, "password")
	core.ZLog.Debug().Msgf("Password, first attempt gathered")
	confirm = password
	password = ""
	err = runField(prompt.NewInput().Title("Please re-enter the same password to confirm it").
		Validate(passwordValidate).
		EchoMode(prompt.EchoModePassword).
		Inline(true).Value(&password))
	checkPromptErr(err, "password confirmation")
	core.ZLog.Debug().Msgf("Password, second attempt gathered")
	if password != confirm {
		core.ZBoth.Warn().Err(toError("password mismatch")).Msgf("The re-entered password does not match, please try again.")
		password = getPassword()
	}
	return
}
