package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var completionRootCmd = &cobra.Command{
	Use: "completion",
	// the user's shell files only
	Annotations: traits(readOnly, startupFree),
	Args:        cobra.NoArgs,
	Short:       "Complete commands, flags and instance names with the Tab key",
	RunE: func(cmd *cobra.Command, _ []string) error {
		on := engine.CompletionEnabled()
		items := [][2]string{{"enable", "enable - for the shell you use"}}
		if len(on) > 0 {
			core.ZBoth.Info().Msgf("Completion with Tab is on for %s.", strings.Join(on, ", "))
			items = append(items, [2]string{"disable", "disable - take it away again"})
		}
		return runMenu(cmd, labeledSubItems(cmd, items...), "Completion with Tab:")
	},
}

// completionArgs: at most one of the shells.
var completionArgs = cobra.MatchAll(cobra.MaximumNArgs(1), func(_ *cobra.Command, args []string) error {
	if len(args) == 1 && !slices.Contains(core.CompletionShells, args[0]) {
		return toError("no completion for %q; use one of: %s", args[0], strings.Join(core.CompletionShells, ", "))
	}
	return nil
})

var completionEnableCmd = &cobra.Command{
	Use:         "enable [bash|zsh|fish|powershell]",
	Annotations: traits(readOnly, startupFree),
	Args:        completionArgs,
	Short:       "Switch completion with Tab on (default: for your login shell)",
	Long: "Switch completion with Tab on, for your user and every installation of yours. It writes one script to your configuration folder and, " +
		"except for fish, adds a marked block that loads it to your shell's start-up file (.bashrc, .zshrc or the PowerShell profile). " +
		"`system completion disable` takes both away again.",
	RunE: func(_ *cobra.Command, args []string) error {
		shell := engine.CompletionShell()
		if len(args) == 1 {
			shell = args[0]
		} else if shell == "" {
			if quietMode() {
				return toError("name your shell in quiet mode: %s", strings.Join(core.CompletionShells, ", "))
			}
			var err error
			if shell, err = prompter.Select("Which shell do you use?", core.CompletionShells); err != nil {
				return err
			}
		}
		script, err := completionScript(shell)
		if err != nil {
			return err
		}
		files, err := engine.EnableCompletion(shell, script)
		if err != nil {
			return toError("could not switch completion on for %s: %w", shell, err)
		}
		if msg, ok := core.DoneMessage("Completion with Tab is on for %s (%s). Open a new terminal to use it.", "", shell, strings.Join(files, ", ")); ok {
			core.ZBoth.Info().Msg(msg)
		}
		if name := programName(); name != core.NameCLI {
			core.ZBoth.Warn().Msgf("It works for a program called %s; this one is called %s.", core.NameCLI, name)
		}
		if shell == core.ShellPowerShell && runtime.GOOS == "windows" && !engine.PowerShellRunsProfiles() {
			core.ZBoth.Warn().Msg("PowerShell does not load start-up files on this machine. Allow it with: Set-ExecutionPolicy -Scope CurrentUser RemoteSigned")
		}
		return nil
	},
}

var completionDisableCmd = &cobra.Command{
	Use:         "disable [bash|zsh|fish|powershell]",
	Annotations: traits(readOnly, startupFree),
	Args:        completionArgs,
	Short:       "Switch completion with Tab off again (default: in every shell it is on for)",
	RunE: func(_ *cobra.Command, args []string) error {
		shells := args
		if len(shells) == 0 {
			shells = engine.CompletionEnabled()
		}
		done := 0
		for _, shell := range shells {
			files, err := engine.DisableCompletion(shell)
			if err != nil {
				return toError("could not switch completion off for %s: %w", shell, err)
			}
			if len(files) == 0 {
				continue
			}
			done++
			if msg, ok := core.DoneMessage("Completion with Tab is off for %s (%s). Terminals that are open keep it until you close them.", "", shell, strings.Join(files, ", ")); ok {
				core.ZBoth.Info().Msg(msg)
			}
		}
		if done == 0 {
			core.ZBoth.Info().Msg("Completion with Tab was not on.")
		}
		return nil
	},
}

// programName is the name this chemOrc was started by.
func programName() string {
	return strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
}

// bashWords replaces how cobra's bash script splits the line: that needs a
// function of the bash-completion package, which not every server has.
// Without it the line is split at blanks.
const bashWords = `
__chemOrc_init_completion() {
    COMPREPLY=()
    if declare -F _get_comp_words_by_ref >/dev/null 2>&1; then
        _get_comp_words_by_ref "$@" cur prev words cword
        return
    fi
    local line="${COMP_LINE:0:$COMP_POINT}"
    read -r -a words <<<"$line"
    case "$line" in *[[:space:]]) words+=("") ;; esac
    cword=$((${#words[@]} - 1))
    cur="${words[cword]}"
    prev=""
    if ((cword > 0)); then prev="${words[cword - 1]}"; fi
}
`

// zshStart loads zsh's completion where the user's own start-up file has not.
const zshStart = `#compdef chemOrc
if ! (( $+functions[compdef] )); then autoload -Uz compinit && compinit -i; fi
`

// completionScript is cobra's script for shell. It registers the plain name
// of the program: shells use that for ./chemOrc and full paths too.
func completionScript(shell string) (string, error) {
	use := rootCmd.Use
	rootCmd.Use = core.NameCLI
	defer func() { rootCmd.Use = use }()
	var out bytes.Buffer
	var err error
	switch shell {
	case core.ShellBash:
		err = rootCmd.GenBashCompletionV2(&out, true)
		out.WriteString(bashWords)
	case core.ShellZsh:
		out.WriteString(zshStart)
		err = rootCmd.GenZshCompletion(&out)
	case core.ShellFish:
		err = rootCmd.GenFishCompletion(&out, true)
	case core.ShellPowerShell:
		err = rootCmd.GenPowerShellCompletionWithDesc(&out)
	default:
		err = toError("no completion for %q", shell)
	}
	return out.String(), err
}

func init() {
	completionRootCmd.AddCommand(completionEnableCmd, completionDisableCmd)
	// cobra's own command prints the plain script of a shell, for who
	// installs it by other means; `system completion` is the way shown.
	rootCmd.CompletionOptions.HiddenDefaultCmd = true
}
