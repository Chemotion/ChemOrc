//go:build !windows

package core

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// onATerminal makes this run one on a terminal, or not.
func onATerminal(t *testing.T, is bool) {
	t.Helper()
	origTerminal, origColor, origConf := stdoutIsTerminal, NoColorTerminal, Conf
	t.Cleanup(func() { stdoutIsTerminal, NoColorTerminal, Conf = origTerminal, origColor, origConf })
	NoColorTerminal = func() bool { return !is }
	stdoutIsTerminal = func() bool { return is }
	Conf = NewSafeViper()
}

func TestDrawsProgress(t *testing.T) {
	onATerminal(t, true)
	for command, want := range map[string]bool{
		"compose up -d": true, "compose -f a.yml pull": true, "pull a:1": true, "compose down --volumes": true, "compose build --pull apache": true,
		"compose exec eln chemotion shell": false, "run --rm busybox": false, "volume rm x": false, "network rm x": false, "compose ps": false, "compose logs -f": false,
	} {
		if got := drawsProgress(strings.Fields(command)); got != want {
			t.Errorf("%s: %v", command, got)
		}
	}
	up := []string{"compose", "up", "-d"}
	for _, mode := range []string{"quiet", "accessible"} {
		Conf.Set(JoinKey(StateWord, mode), true)
		if drawsProgress(up) {
			t.Errorf("it draws in %s mode", mode)
		}
		Conf.Set(JoinKey(StateWord, mode), false)
	}
	end := ProgressBegin()
	if drawsProgress(up) {
		t.Error("it draws while the dashboard follows")
	}
	end()
	stdoutIsTerminal = func() bool { return false }
	if drawsProgress(up) {
		t.Error("it draws without a terminal")
	}
}

// A command that may draw gets a terminal for its output and keeps this
// run's input; what it said when it failed is in the error, without codes.
func TestCommandDrawsOnATerminal(t *testing.T) {
	onATerminal(t, true)
	origRun, origOut := RunProcess, os.Stdout
	t.Cleanup(func() { RunProcess, os.Stdout = origRun, origOut })
	screen, err := os.CreateTemp(t.TempDir(), "screen")
	if err != nil {
		t.Fatal(err)
	}
	defer screen.Close()
	os.Stdout = screen
	RunProcess = func(cmd *exec.Cmd) error {
		if cmd.Stdin != os.Stdin {
			t.Error("the command lost the input")
		}
		script := exec.Command("sh", "-c", `[ -t 1 ] && [ -t 2 ] || echo plain
printf '\033[1A\033[2K\033[34mworker Pulling\033[0m\n'; printf '\033[1A\033[2Kworker Pulling\n'; echo "manifest unknown" >&2; exit 18`)
		script.Stdout, script.Stderr = cmd.Stdout, cmd.Stderr
		return script.Run()
	}
	err = CallVirtualizerDir(t.TempDir(), []string{"compose", "pull"})
	if opErr, ok := errors.AsType[*OpError](err); !ok || opErr.ExitCode != 18 || opErr.Output != "worker Pulling\nmanifest unknown" {
		t.Fatalf("%+v", err)
	}
	if _, err := screen.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	shown, _ := io.ReadAll(screen)
	if !strings.Contains(string(shown), "\x1b[34mworker Pulling") || strings.Contains(string(shown), "plain") {
		t.Errorf("the terminal got %q", shown)
	}
}

// Of a display that was redrawn, its last state is kept, and what was
// printed under it.
func TestPlainTerminalOutput(t *testing.T) {
	frame := func(mark, state, time string) string {
		return "\x1b[1A\x1b[1A\x1b[0G\x1b[?25l[+] up 0/1\r\n \x1b[33m" + mark + "\x1b[0m Image a:1 " + state + "      \x1b[34m" + time + " \x1b[0m\x1b[?25h\r\n"
	}
	got := string(plainTerminalOutput([]byte(frame("⠋", "Pulling", "0.1s") + frame("⠙", "Pulling", "0.2s") + frame("✘", "Error not found", "0.8s") + "Error response from daemon: not found\r\n")))
	if want := "[+] up 0/1\n✘ Image a:1 Error not found 0.8s\nError response from daemon: not found"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
