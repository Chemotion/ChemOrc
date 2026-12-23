package core

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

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
		"-i help": false, "-qi help": false, "--selected-instance help": false, "-i help --help": true,
		"-q -i help status": false, "-ihelp": false, "-i x help": true,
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
		WorkDir = dir
		os.Args = append([]string{"chemOrc"}, args...)
		InitLog()
		LogRunHeader()
		ZLog.Info().Msg("probe")
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%v left files in the work folder: %v", args, entries)
		}
	}
	dir := t.TempDir()
	WorkDir = dir
	os.Args = []string{"chemOrc", "-q", "instance", "on"}
	InitLog()
	ZLog.Info().Msg("probe")
	if !ExistingFile(LogPath(LogFilename)) {
		t.Errorf("a normal run did not create %s", LogFilename)
	}
}

// Quiet and debug are read from the flags, up to a bare "--".
func TestQuietDebugArgs(t *testing.T) {
	for line, want := range map[string][2]bool{
		"instance on": {false, false}, "-q on": {true, false}, "--quiet on": {true, false},
		"--debug on": {false, true}, "-dq on": {true, true}, "on -- -q": {false, false},
		"on -- --quiet --debug": {false, false}, "-q -- -d": {true, false},
	} {
		if quiet, debug := quietDebugArgs(strings.Fields(line)); quiet != want[0] || debug != want[1] {
			t.Errorf("quietDebugArgs(%q) = %v %v, want %v", line, quiet, debug, want)
		}
	}
}

// The log files live in their own folder of the work folder, made on the
// first run, also in quiet mode, readable by its owner only.
func TestInitLogMakesTheLogFolderPrivate(t *testing.T) {
	origArgs, origWorkDir, origLog, origBoth := os.Args, WorkDir, ZLog, ZBoth
	origLevel, origQuiet, origFile, origIface := zerolog.GlobalLevel(), quietArgs, logFile, logIface
	t.Cleanup(func() {
		os.Args, WorkDir, ZLog, ZBoth = origArgs, origWorkDir, origLog, origBoth
		zerolog.SetGlobalLevel(origLevel)
		quietArgs, logFile, logIface = origQuiet, origFile, origIface
	})
	dir := t.TempDir()
	WorkDir = dir
	os.Args = []string{"chemOrc", "-q", "instance", "on"}
	InitLog()
	ZLog.Info().Msg("probe")
	info, err := os.Stat(filepath.Join(dir, LogFolder))
	if err != nil || !info.IsDir() {
		t.Fatalf("no log folder: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != LogFolderMode {
		t.Errorf("log folder mode %v, want %v", info.Mode().Perm(), os.FileMode(LogFolderMode))
	}
	for _, name := range []string{LogFilename, LogLockFilename} {
		if !ExistingFile(LogPath(name)) {
			t.Errorf("%s is not in the log folder", name)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("the work folder holds more than the log folder: %v", entries)
	}
}
