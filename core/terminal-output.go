package core

import (
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"
)

// progressCommands are the docker and docker compose commands that draw
// their progress on a terminal, and print it line by line elsewhere.
var progressCommands = []string{"pull", "up", "down", "build", "create", "start", "stop", "restart", "kill", "rm"}

// stdoutIsTerminal reports whether stdout and stderr both are a terminal; a
// variable so that tests can say so.
var stdoutIsTerminal = func() bool {
	return term.IsTerminal(os.Stdout.Fd()) && term.IsTerminal(os.Stderr.Fd())
}

// drawsProgress reports whether the command may draw on the terminal of
// this run. Not in quiet or accessible mode (a screen reader can't follow a
// display that is redrawn), nor when the dashboard follows its output.
func drawsProgress(args []string) bool {
	if Conf.GetBool(JoinKey(StateWord, "quiet")) || AccessibleRun() || progressFollowed() || !stdoutIsTerminal() {
		return false
	}
	words := strings.Fields(CommandOp(Virtualizer, args))
	command := words[len(words)-1]
	if words = words[1:]; len(words) == 2 && words[0] != "compose" {
		return false // `docker volume rm` and the like
	}
	return slices.Contains(progressCommands, command)
}

// terminalCodes are the sequences that move the cursor, colour or erase.
var terminalCodes = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07\x1b]*(?:\x07|\x1b\\)|[@-Z\\^_78=>])`)

// drawnLine is a line of compose's display, a mark and what it is about
// ("⠋ Image a:1 Pulling   0.1s", "[+] up 0/1"): the next frame draws it again,
// with another mark, state or time.
var drawnLine = regexp.MustCompile(`^\s*(?:[\x{2800}-\x{28FF}✔✘✓!]\s+(\S+\s+\S+)|(\[\+\]\s+\S+))`)

// plainTerminalOutput is what a command drew, as text: without the codes,
// and each line of a display that is redrawn once, as it was drawn last.
func plainTerminalOutput(out []byte) []byte {
	text := terminalCodes.ReplaceAllString(string(out), "")
	lines := strings.FieldsFunc(text, func(r rune) bool { return r == '\n' || r == '\r' })
	seen := map[string]bool{}
	var kept []string
	for _, line := range slices.Backward(lines) {
		line = strings.TrimRight(line, " \t")
		key := line
		if m := drawnLine.FindStringSubmatch(line); m != nil {
			key = m[1] + m[2]
			line = strings.Join(strings.Fields(line), " ")
		}
		if line == "" || seen[key] {
			continue
		}
		seen[key] = true
		kept = append(kept, line)
	}
	slices.Reverse(kept)
	return []byte(strings.Join(kept, "\n"))
}
