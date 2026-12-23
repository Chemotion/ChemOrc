package core

import (
	"os"

	"charm.land/lipgloss/v2"

	"github.com/charmbracelet/colorprofile"
)

// NoColorTerminal reports whether the terminal on stdout shows no colour:
// NO_COLOR is set (and not empty), TERM is dumb, or the colour profile of
// stdout is below 16 colours (not a terminal, or a terminal without colour).
// It is a variable so tests can simulate either case.
var NoColorTerminal = func() bool {
	if os.Getenv(EnvNoColor) != "" || os.Getenv(EnvTerm) == TermDumb {
		return true
	}
	return colorprofile.Detect(os.Stdout, os.Environ()) <= colorprofile.ASCII
}

// Accessible reports the stored accessible-mode setting (cli_state.accessible
// in chem_orc.yml), set by the user with --accessible.
func Accessible() bool {
	return Conf.GetBool(JoinKey(StateWord, "accessible"))
}

// AccessibleRun reports whether this run is in accessible mode: the user
// turned it on (it stays on until --accessible=false), or the terminal has
// no colour. The second case holds for this run only and is never stored.
func AccessibleRun() bool {
	return Accessible() || NoColorTerminal()
}

// PersistAccessible stores the user's choice of --accessible in chem_orc.yml
// the way PersistAirgap stores --airgap: set directly and not bound with
// Conf.BindPFlag (see PersistAirgap for why), and the flag's value is stored,
// so --accessible=false stores false. It is called only when the flag was
// passed, never for the automatic accessible mode of a terminal without colour.
func PersistAccessible(on bool) error {
	key := JoinKey(StateWord, "accessible")
	if Conf.IsSet(key) && Accessible() == on {
		return nil
	}
	Conf.Set(key, on)
	if PendingMigration != "" {
		return nil // the takeover of the chemCLI folder writes chem_orc.yml with it
	}
	return WriteConfig(!ExistingFile(Conf.ConfigFileUsed()))
}

// Paint renders text in the given styles (TextGreen, TextRed, TextYellow,
// TextBold, TextDim). On a terminal without colour (NoColorTerminal) the text
// comes back unchanged, so output to a pipe, a log or a NO_COLOR terminal
// carries no escape codes.
func Paint(text string, styles ...string) string {
	if text == "" || len(styles) == 0 || NoColorTerminal() {
		return text
	}
	st := lipgloss.NewStyle()
	for _, s := range styles {
		switch s {
		case TextGreen:
			st = st.Foreground(lipgloss.Green)
		case TextRed:
			st = st.Foreground(lipgloss.Red)
		case TextYellow:
			st = st.Foreground(lipgloss.Yellow)
		case TextBold:
			st = st.Bold(true)
		case TextDim:
			st = st.Faint(true)
		}
	}
	return st.Render(text)
}
