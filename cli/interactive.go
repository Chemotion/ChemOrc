package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// errUserExit signals that the user chose the exit entry in a menu or prompt.
// It unwinds through the normal error path so deferred cleanups (locks, config
// state) run — unlike os.Exit, which skips them. Execute() converts it into a
// clean (nil) exit. Prompts without an error return raise it via panic; the
// recover in Execute() handles that path too.
var errUserExit = toError("exited at user's request")

// errUserCancelled signals that the user cancelled a prompt (Ctrl-C or Esc).
// Execute() ends the run with "Cancelled." at info level, no failure line and
// no entry in chem_orc.warn.log; the exit code is ExitCodeCancelled, because
// what the command was to do was not done (a script chaining on it must not go on).
var errUserCancelled = toError("cancelled at user's request")

// errNoTerminal: a question was to be asked, but the input is not a
// terminal (a script, a pipe, a scheduled job), so nobody can answer it.
var errNoTerminal = toError("the input is not a terminal, so nobody can answer: run it in a terminal, or give the values as flags and add -q")

// errInputEnded: the input ended before a prompt had its answer (Ctrl-D,
// piped answers running out, no input at all); a cancellation.
var errInputEnded = fmt.Errorf("the input ended before the question was answered: %w", errUserCancelled)

// Prompter abstracts interactive input. Handlers obtain values through
// resolveString/resolveConfirm/runMenu rather than asking "am I interactive?" —
// the interactivity decision lives here, not in handlers. Tests swap `prompter`
// for a stub. The default implementation uses the huh-backed real* prompts.
type Prompter interface {
	String(msg string, validate func(string) error, suggestions ...string) (string, error)
	Select(msg string, options []string) (string, error)
	Confirm(msg string, def bool) (bool, error)
	Password(msg string) (string, error)
	// MultiSelect asks for any number of options; selected says which are
	// selected at the start. It returns the indices chosen, ascending.
	MultiSelect(msg string, options []string, selected []bool) ([]int, error)
}

// huhPrompter is the production Prompter, backed by the huh TUI prompts.
type huhPrompter struct{}

func (huhPrompter) String(msg string, validate func(string) error, suggestions ...string) (string, error) {
	return realGetString(msg, suggestions, validate), nil
}

func (huhPrompter) Select(msg string, options []string) (string, error) {
	return realSelectOpt(options, msg), nil
}

func (huhPrompter) Confirm(msg string, def bool) (bool, error) {
	return realSelectYesNo(msg, def), nil
}

func (huhPrompter) Password(msg string) (string, error) {
	return realGetPassword(), nil
}

func (huhPrompter) MultiSelect(msg string, options []string, selected []bool) ([]int, error) {
	return realMultiSelect(msg, options, selected), nil
}

// styledSelector is what a Prompter may also offer: a selection whose
// choices have a display text (the item's label in its colour) apart from the
// value that is returned. runMenu uses it when the prompter has it; a prompter
// without it (a test stub) gets the plain labels.
type styledSelector interface {
	SelectStyled(msg string, options []styledOption) (string, error)
}

func (huhPrompter) SelectStyled(msg string, options []styledOption) (string, error) {
	return realSelectStyled(options, msg), nil
}

// describedPrompter is what a Prompter may also offer: a question with a
// longer explanation under it. confirmDescribed and selectDescribed use it
// when the prompter has it; for one without it (a test stub) they print the
// explanation and ask the plain question.
type describedPrompter interface {
	ConfirmDescribed(msg, description string, def bool) (bool, error)
	SelectDescribed(msg, description string, options []string) (string, error)
	// StringDescribed asks for a text that starts as def (which may be empty).
	StringDescribed(msg, description, def string, validate func(string) error) (string, error)
}

func (huhPrompter) ConfirmDescribed(msg, description string, def bool) (bool, error) {
	return realConfirmDescribed(msg, description, def), nil
}

func (huhPrompter) SelectDescribed(msg, description string, options []string) (string, error) {
	return realSelectDescribed(msg, description, options), nil
}

func (huhPrompter) StringDescribed(msg, description, def string, validate func(string) error) (string, error) {
	return realGetStringDescribed(msg, description, def, validate), nil
}

// secretPrompter asks for one hidden value, once, which may be empty; a
// Prompter without it is asked with Password.
type secretPrompter interface {
	Secret(msg string) (string, error)
}

func (huhPrompter) Secret(msg string) (string, error) { return realGetSecret(msg), nil }

// hiddenInput asks for a value that is not shown (a login of a storage).
func hiddenInput(msg string) (string, error) {
	if sp, ok := prompter.(secretPrompter); ok {
		return sp.Secret(msg)
	}
	return prompter.Password(msg)
}

// confirmDescribed asks a yes/no question with its explanation.
func confirmDescribed(msg, description string, def bool) (bool, error) {
	if dp, ok := prompter.(describedPrompter); ok {
		return dp.ConfirmDescribed(msg, description, def)
	}
	consoleln(description)
	return prompter.Confirm(msg, def)
}

// selectDescribed asks for one of options with an explanation; the first
// option is the default.
func selectDescribed(msg, description string, options []string) (string, error) {
	if dp, ok := prompter.(describedPrompter); ok {
		return dp.SelectDescribed(msg, description, options)
	}
	consoleln(description)
	return prompter.Select(msg, options)
}

// stringDescribed asks for a text with an explanation; def is what the text
// starts as.
func stringDescribed(msg, description, def string, validate func(string) error) (string, error) {
	if dp, ok := prompter.(describedPrompter); ok {
		return dp.StringDescribed(msg, description, def, validate)
	}
	consoleln(description)
	if def == "" {
		return prompter.String(msg, validate)
	}
	return prompter.String(msg, validate, def)
}

// prompter is the active Prompter; tests swap it for a stub.
var prompter Prompter = huhPrompter{}

// quietMode reports whether the CLI is in scripted (non-interactive) mode.
// This is the single source of the interactivity decision: --quiet drives it, there is no TTY autodetection.
func quietMode() bool {
	return core.Conf.GetBool(core.JoinKey(core.StateWord, "quiet"))
}

// consolef, consoleln and console are the only way the CLI writes to the
// terminal directly (lists, file contents, reports): in quiet mode they
// print nothing, as every other output (-q prints nothing).
// The guard internal/guards/console-print_test.go keeps fmt.Print* out of
// the rest of cli/.
func consolef(format string, a ...any) {
	if !quietMode() {
		fmt.Printf(format, a...)
	}
}

// consoleln is consolef for fmt.Println.
func consoleln(a ...any) {
	if !quietMode() {
		fmt.Println(a...)
	}
}

// console is consolef for fmt.Print.
func console(a ...any) {
	if !quietMode() {
		fmt.Print(a...)
	}
}

// resolveString returns a required string: the flag value if the user set it
// (validated), otherwise an interactive prompt, otherwise an error in quiet mode.
// It replaces the per-handler flag-or-prompt-or-fatal dance at call sites.
func resolveString(cmd *cobra.Command, flag, msg string, validate func(string) error) (string, error) {
	if flagChanged(cmd, flag) {
		v := flagVal(cmd, flag)
		if validate != nil {
			if err := validate(v); err != nil {
				return "", toError("--%s: %w", flag, err)
			}
		}
		return v, nil
	}
	if quietMode() {
		return "", toError("required value not provided: --%s must be set in quiet mode", flag)
	}
	return prompter.String(msg, validate)
}

// resolvePositionalOrPrompt returns a required positional value with no
// logical default (e.g. a source/destination path): args[index] if present,
// otherwise an interactive prompt with a blank suggestion, otherwise an
// error in quiet mode. Mirrors resolveString's shape for commands that take
// a positional argument instead of a flag for their one no-default value.
func resolvePositionalOrPrompt(args []string, index int, msg string) (string, error) {
	if index < len(args) && args[index] != "" {
		return args[index], nil
	}
	if quietMode() {
		return "", toError("required value not provided: expected %d positional argument(s) in quiet mode", index+1)
	}
	return prompter.String(msg, newPathValidate)
}

// resolveConfirm answers an OPTIONAL yes/no question, one where either answer
// is a valid outcome (an add-on, a restart to apply a change): the given
// default in quiet mode (recorded in the log), otherwise an interactive
// confirm. Never use it for the confirmation of the action the command was
// run for - in quiet mode a default "no" there turns the command into a
// silent no-op that exits 0; use confirmAction.
func resolveConfirm(msg string, def bool) (bool, error) {
	if quietMode() {
		core.ZLog.Info().Msgf("Quiet mode: %q answered with its default (%t).", msg, def)
		return def, nil
	}
	return prompter.Confirm(msg, def)
}

// confirmAction confirms the action the command was run for (restore, prune,
// remove). Interactively it asks, defaulting to no; a "no" there is the user's
// own decision. Quiet mode can't ask:
//   - commandLineSaysSo: the command line itself names what to act on (e.g.
//     the backup to restore), which is the confirmation - proceed, and log it;
//   - otherwise fail with quietHint (how to say so on the command line), so a
//     script gets a non-zero exit and a reason, never a silent no-op.
func confirmAction(msg string, commandLineSaysSo bool, quietHint string) (bool, error) {
	if quietMode() {
		if commandLineSaysSo {
			core.ZBoth.Info().Msgf("Quiet mode: proceeding as requested on the command line (%s).", msg)
			return true, nil
		}
		return false, toError("this needs a confirmation that quiet mode can't ask for (%s); %s", msg, quietHint)
	}
	return prompter.Confirm(msg, false)
}

// handlePendingMigration runs the migration that InitConf flagged via
// core.PendingMigration (the takeover of a chemCLI 0.2 folder), then
// re-initialises from the new configuration. Prompting lives here (not in
// engine).
func handlePendingMigration() error {
	if core.PendingMigration != "0.2_to_3.0" {
		return toError("unknown configuration migration %q", core.PendingMigration)
	}
	takeover, err := takeOverChemCLI()
	if err != nil {
		return err
	}
	core.PendingMigration = ""
	core.InitConf() // reload from the migrated configuration
	// chemOrc's own entries in each instance's compose.orc.yml, so that
	// every command finds the instances as it finds those chemOrc made
	finishTakeover()
	reportTakeover(takeover)
	if takeover.done.Interrupted {
		return toError("interrupted: the takeover was finished first, and %s stops here", core.NameCLI)
	}
	// One-time notice for users coming from 0.2 (the takeover runs exactly
	// once): the 0.2 commands were regrouped in 3.0 into instance and system.
	core.ZBoth.Info().Msg(core.Paint("Note:", core.TextYellow, core.TextBold) + toSprintf(
		" the commands of 0.2 moved in version 3.0. What acts on the chosen instance (backups, logs, users, upgrade, config, consoles) and making new instances is now under `%s instance`, for example `%s instance backup snapshot` or `%s instance new fresh`; what acts on the whole installation (the instance list, proxy, Dozzle, update, cleanup, workspace files) is under `%s system`, for example `%s system instances`. Run `%s --help` to see the new tree.",
		core.CommandForCLI, core.CommandForCLI, core.CommandForCLI, core.CommandForCLI, core.CommandForCLI, core.CommandForCLI))
	// chemCLI 0.2 installed ELN 3 and older, which chemOrc no longer
	// manages: say which instances must be upgraded first.
	warnBelowMinimumELN()
	return nil
}

// pickComposeToUse asks which compose file to use, from the list engine
// builds for purpose (engine.ComposeForNew or engine.ComposeForUpgrade): the
// built-in one, the other ELN versions this chemOrc ships, or a file of the
// user's own (path or URL, asked for next). A newer ELN than this chemOrc
// ships is a line of text before the menu, not a choice.
func pickComposeToUse(purpose, currentVersion, action string) (string, error) {
	list := engine.ComposeSources(purpose, currentVersion)
	if newer := list.Newer(); newer != nil {
		core.ZBoth.Info().Msg(newer.Label)
	}
	sources := list.Selectable()
	labels := make([]string, len(sources))
	for i, s := range sources {
		labels[i] = s.Label
	}
	choice, err := prompter.Select(toSprintf("Select the compose file (ELN version) to %s", action), labels)
	if err != nil {
		return "", err
	}
	for _, s := range sources {
		if s.Label != choice {
			continue
		}
		if s.Kind == engine.ComposeSourceOwn {
			return prompter.String("Enter the path or URL of your compose file", newPathValidate)
		}
		return s.Value, nil
	}
	return list.Default, nil
}

// composeUseHelp is the help text of a --use flag; what says what the
// compose file is used for.
func composeUseHelp(what string) string {
	return toSprintf("Compose file to %s: %q for the one built into %s (ELN %s, needs no network), or a path or URL of your own",
		what, core.ComposeEmbedded, core.NameCLI, core.LatestForThisCLIRelease)
}

// promptString returns `current` if non-empty; otherwise prompts (interactive) or
// returns an error in quiet mode naming `flagHint`. For values that come from a
// flag first and fall back to a prompt.
func promptString(current, flagHint, msg string, validate func(string) error) (string, error) {
	if current != "" {
		return current, nil
	}
	if quietMode() {
		return "", toError("%s is required in quiet mode", flagHint)
	}
	return prompter.String(msg, validate)
}

// menuDepth tracks how deep we are inside runMenu re-dispatch. The root
// PersistentPreRunE runs its expensive/user-visible work only when depth == 0,
// so a menu hop (which re-enters root.Execute) does not re-fire it. It is a
// counter (not a bool) so nested menus unwind correctly, and it returns to 0
// after every top-level invocation.
var menuDepth int

// menuItem is one choice in an interactive menu: a display label plus the full
// argument path (relative to root) to dispatch through cobra when chosen.
type menuItem struct {
	label string
	args  []string
}

// subItems builds menu items for subcommands of the menu command `cmd`, where the
// display label is the subcommand name and it dispatches as "<cmd-path> <name>".
func subItems(cmd *cobra.Command, names ...string) []menuItem {
	base := commandPathArgs(cmd)
	items := make([]menuItem, len(names))
	for i, n := range names {
		items[i] = menuItem{label: n, args: append(append([]string{}, base...), n)}
	}
	return items
}

// labeledSubItems is like subItems, but each entry gets its own display label
// instead of reusing the subcommand name — for menus (e.g. system plugins dozzle/proxy)
// where a friendlier description reads better than the bare action name.
func labeledSubItems(cmd *cobra.Command, pairs ...[2]string) []menuItem {
	base := commandPathArgs(cmd)
	items := make([]menuItem, len(pairs))
	for i, p := range pairs {
		items[i] = menuItem{label: p[1], args: append(append([]string{}, base...), p[0])}
	}
	return items
}

// errMenuBack is what a menu returns when the user chose "back": the menu
// above, which dispatched it, shows itself again.
var errMenuBack = toError("back to the menu above")

// runMenu presents a menu and re-dispatches the chosen entry through cobra, so
// flag parsing, Args validation and pre-run hooks all apply uniformly. Call it as
// the tail of a parent command's RunE:
//
//	return runMenu(cmd, subItems(cmd, "new", "list"), "Choose ...")
//
// It appends the exit sentinel (and "back" when reached from a higher menu, i.e.
// menuDepth > 0); "back" ends this menu and the one above shows itself again
// (a loop, not a nested call). A menu cannot run in quiet mode — that returns
// an error.
func runMenu(cmd *cobra.Command, items []menuItem, msg string) error {
	if quietMode() {
		return toError("`%s` requires a subcommand in quiet mode; see --help", cmd.CommandPath())
	}
	for {
		choice, target, err := askMenu(cmd.Root(), items, msg)
		if err != nil {
			return err
		}
		switch choice {
		case core.ColoredExit:
			return errUserExit
		case "back":
			return errMenuBack
		}
		if err := dispatch(cmd.Root(), target[choice]); !errors.Is(err, errMenuBack) {
			return err
		}
	}
}

// askMenu shows the menu and returns the choice with the argument path of
// each entry that was offered.
func askMenu(root *cobra.Command, items []menuItem, msg string) (string, map[string][]string, error) {
	labels := make([]string, 0, len(items)+2)
	styled := make([]styledOption, 0, len(items)+2)
	target := make(map[string][]string, len(items))
	for _, it := range items {
		if refuseBelowMinimumELN(root, strings.Join(it.args, " "), core.CurrentInstance) != nil {
			continue // an instance below ELN 4: offer only what it may still do
		}
		labels = append(labels, it.label)
		styled = append(styled, styledOption{display: menuLabel(it), value: it.label})
		target[it.label] = it.args
	}
	if menuDepth > 0 {
		labels = append(labels, "back")
		styled = append(styled, styledOption{"back", "back"})
	}
	labels = append(labels, core.ColoredExit)
	styled = append(styled, styledOption{core.ColoredExit, core.ColoredExit})

	var choice string
	var err error
	if sp, ok := prompter.(styledSelector); ok {
		choice, err = sp.SelectStyled(msg, styled)
	} else {
		choice, err = prompter.Select(msg, labels)
	}
	return choice, target, err
}

// dispatch re-runs the given argument path through cobra as a nested execution,
// suppressing the root pre-run (via the menuDepth guard) for the hop.
func dispatch(root *cobra.Command, args []string) error {
	menuDepth++
	defer func() { menuDepth-- }()
	root.SetArgs(args)
	err := root.Execute()
	if errors.Is(err, errMenuBack) {
		historyAfterCommand(nil)
		return err
	}
	historyAfterCommand(err) // the command picked from the menu ends here
	return err
}

// selectInstanceOrError picks an instance interactively, or errors in quiet mode.
func selectInstanceOrError(action string) (string, error) {
	if quietMode() {
		return "", toError("no instance specified; provide it via flag in quiet mode")
	}
	return selectInstance(action), nil
}

// commandPathArgs returns the argument path of cmd relative to the root
// (excluding the root), robust to a root name that may contain spaces.
func commandPathArgs(cmd *cobra.Command) []string {
	var parts []string
	for c := cmd; c != nil && c.HasParent(); c = c.Parent() {
		parts = append([]string{c.Name()}, parts...)
	}
	return parts
}
