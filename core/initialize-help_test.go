package core

import (
	"os"
	"strings"
	"testing"

	"github.com/chigopher/pathlib"
	"github.com/rs/zerolog"
)

func TestHelpOrVersionArgs(t *testing.T) {
	for line, want := range map[string]bool{
		"--help": true, "-h": true, "--version": true, "-v": true,
		"help": true, "help instance": true, "-q help": true,
		"instance --help": true, "instance on -h": true,
		"": false, "instance on": false, "-q": false, "instance -- --help": false,
		"instance help": false,
		"-qh":           true, "-hq": true, "-qv": true, "-dqh": true, "instance on -qh": true,
		"-ih": false, "-qih": false, "-ni": false, "-hi": true, "-qd": false,
		"-q-h": false, "-Hh": false, "-qh --": true, "-- -qh": false,
	} {
		if got := helpOrVersionArgs(strings.Fields(line)); got != want {
			t.Errorf("helpOrVersionArgs(%q) = %v, want %v", line, got, want)
		}
	}
}

// InitLog leaves no file for help and version, and creates the log for a
// normal run.
func TestInitLogHelpAndVersionLeaveNoLog(t *testing.T) {
	origWD, origArgs, origLevel := WorkDir, os.Args, zerolog.GlobalLevel()
	origFile, origQuiet, origIface, origLog, origBoth := logFile, logQuiet, logIface, ZLog, ZBoth
	origQuietArgs := quietArgs // InitLog sets it from -q; later tests must not run quiet
	t.Cleanup(func() {
		WorkDir, os.Args, quietArgs = origWD, origArgs, origQuietArgs
		logFile, logQuiet, logIface, ZLog, ZBoth = origFile, origQuiet, origIface, origLog, origBoth
		zerolog.SetGlobalLevel(origLevel)
	})
	for _, args := range [][]string{
		{"--help"}, {"-h"}, {"help"}, {"help", "instance"}, {"instance", "--help"},
		{"--version"}, {"-v"},
	} {
		dir := t.TempDir()
		WorkDir = *pathlib.NewPath(dir)
		os.Args = append([]string{"chemOrc"}, args...)
		InitLog()
		LogRunHeader()
		ZLog.Info().Msg("probe")
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%v left files in the work folder: %v", args, entries)
		}
	}
	dir := t.TempDir()
	WorkDir = *pathlib.NewPath(dir)
	os.Args = []string{"chemOrc", "-q", "instance", "on"}
	InitLog()
	ZLog.Info().Msg("probe")
	if !ExistingFile(WorkDir.Join(LogFilename).String()) {
		t.Errorf("a normal run did not create %s", LogFilename)
	}
}
