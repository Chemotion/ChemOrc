package cli

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	prompt "charm.land/huh/v2"
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// Global helper to manage simulated instance state across commands
var testRunningState bool
var testUserExists bool

// cliTestDozzleComposeTemplate mirrors payload/compose/dozzle.yml's shape —
// main.go's go:embed init() never runs under `go test`, so testSetup fakes
// config.DefaultConfigsFS with this instead.
const cliTestDozzleComposeTemplate = `services:
  dozzle:
    image: amir20/dozzle:v11.6.6
    restart: always
    ports:
      - "8090:8080"
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock:ro
    environment:
      - DOZZLE_FILTER=label=net.chemotion.orc.project
`

// stubPrompter is a test Prompter. Each optional func overrides one prompt; the
// defaults mimic the pre-rewrite stubs (Select→first option, String→"testvalue",
// Confirm→true, Password→"testpassword").
type stubPrompter struct {
	selectFn   func(options []string) string
	stringFn   func() string
	confirmFn  func() bool
	passwordFn func() string
	// multiFn answers MultiSelect; nil keeps the options selected at the
	// start.
	multiFn func(options []string, selected []bool) []int
}

func (s stubPrompter) MultiSelect(msg string, options []string, selected []bool) ([]int, error) {
	if s.multiFn != nil {
		return s.multiFn(options, selected), nil
	}
	var picked []int
	for i, on := range selected {
		if on {
			picked = append(picked, i)
		}
	}
	return picked, nil
}

func (s stubPrompter) Select(msg string, options []string) (string, error) {
	if s.selectFn != nil {
		return s.selectFn(options), nil
	}
	if len(options) > 0 {
		return options[0], nil
	}
	return "", nil
}

func (s stubPrompter) String(msg string, validate func(string) error, suggestions ...string) (string, error) {
	if s.stringFn != nil {
		return s.stringFn(), nil
	}
	return "testvalue", nil
}

func (s stubPrompter) Confirm(msg string, def bool) (bool, error) {
	if s.confirmFn != nil {
		return s.confirmFn(), nil
	}
	return true, nil
}

// Secret answers a hidden single input like Password.
func (s stubPrompter) Secret(msg string) (string, error) { return s.Password(msg) }

func (s stubPrompter) Password(msg string) (string, error) {
	if s.passwordFn != nil {
		return s.passwordFn(), nil
	}
	return "testpassword", nil
}

// Helper to capture stdout and stderr
func captureOutput(f func()) string {
	oldStdout := os.Stdout
	oldStderr := os.Stderr
	r, w, _ := os.Pipe()
	os.Stdout = w
	os.Stderr = w

	core.InitLog()

	f()

	w.Close()
	os.Stdout = oldStdout
	os.Stderr = oldStderr

	core.InitLog()

	var buf bytes.Buffer
	_, _ = io.Copy(&buf, r)
	return buf.String()
}

// resetCommandFlagsRecursively resets every flag on cmd and all its
// descendants back to its registered default and clears its Changed state —
// see testSetup's teardown for why this is needed between tests.
func resetCommandFlagsRecursively(cmd *cobra.Command) {
	cmd.Flags().VisitAll(func(f *pflag.Flag) {
		if f.Changed {
			_ = f.Value.Set(f.DefValue)
			f.Changed = false
		}
	})
	for _, sub := range cmd.Commands() {
		resetCommandFlagsRecursively(sub)
	}
}

// TestSetup creates a temporary environment for tests
func testSetup(t *testing.T) func() {
	coretest.AllPortsFree(t) // the ports the tests name may be in use on this machine
	origAnswered := engine.PortAnswered
	t.Cleanup(func() { engine.PortAnswered = origAnswered })
	engine.PortAnswered = func(string) (string, string, bool) { return "", "", false }
	tempDir := t.TempDir()
	t.Chdir(tempDir)

	// Commands that write to the shared ~/.chemorc_state file (e.g. `advanced
	// dozzle configure`) must never touch the real user's home directory
	// during tests — point os.UserHomeDir() at a temp dir instead.
	origHome, hadHome := os.LookupEnv("HOME")
	_ = os.Setenv("HOME", tempDir)
	// as must the user's shell files be (`system completion`)
	for _, name := range []string{"XDG_CONFIG_HOME", "ZDOTDIR", "SUDO_USER"} {
		t.Setenv(name, "")
	}

	origExitFunc := zerolog.FatalExitFunc
	zerolog.FatalExitFunc = func() {
		panic("fatal exit called")
	}

	// The eln image has none of the config files; restores into the app
	// volume do nothing (they would run Docker).
	origImageFileReader, origAppFileRestorer := config.ImageFileReader, config.AppFileRestorer
	config.ImageFileReader = func(_, name string) (string, bool, error) {
		if name == "config/ketcher_service.yml" {
			return "production:\n  :url: http://ketchersvc:4000/render\n", true, nil
		}
		return "", false, nil
	}
	config.AppFileRestorer = func(string, string, string, bool) error { return nil }

	// Backup original functions and state
	origCallVirtualizer := core.CallVirtualizer
	origCallVirtualizerDir := core.CallVirtualizerDir
	origExecCommandDir := core.ExecCommandDir
	origDownloadFile := core.DownloadFile
	origWorkDir := core.WorkDir
	origConf := core.Conf
	origCurrentInstance := core.CurrentInstance
	origCommandForCLI := core.CommandForCLI
	origInstancePing := engine.InstancePing
	origGetLatestVersion, origCheckLatestVersion := engine.GetLatestVersion, engine.CheckLatestVersion
	origPingInterval := core.PingInterval
	origPingTimeoutExited := core.PingTimeoutExited
	origPingTimeoutDefault := core.PingTimeoutDefault
	origDefaultConfigsFS := config.DefaultConfigsFS
	// No test lists real images: the one-off and the notes see none.
	origListCandidates, origRemoveImages, origStaleNote := listCandidates, removeImages, staleImagesNote
	listCandidates = func() (engine.ImageCleanup, error) { return engine.ImageCleanup{}, nil }
	staleImagesNote = func() string { return "" }
	origAnyInstanceUp := anyInstanceUp
	anyInstanceUp = func() bool { return true }

	// Reset global simulated running state
	testRunningState = false
	testUserExists = false
	cliTestShellStub = cliTestFakeShellOutput

	// Initialize temp state
	core.WorkDir = "."
	core.Conf = core.NewSafeViper()
	core.Conf.SetConfigFile(core.DefaultConfigFilepath)
	core.CommandForCLI = "chemOrc"
	// main.go's go:embed init() never runs under `go test`; fake the embedded
	// payload filesystem with the same service-compose templates it ships,
	// so commands like `system plugins dozzle configure` (which read from it) work
	// the same as they would from the real binary.
	config.DefaultConfigsFS = fstest.MapFS{
		"payload/compose.yml":        &fstest.MapFile{Data: []byte("services:\n  eln:\n    image: eln-image\n    ports:\n      - \"4000:4000\"\n")},
		"payload/compose/dozzle.yml": &fstest.MapFile{Data: []byte(cliTestDozzleComposeTemplate)},
	}

	// Set test-suite-friendly short timers to avoid test delays/timeouts
	core.PingInterval = 1 * time.Millisecond
	core.PingTimeoutExited = 5 * time.Millisecond
	core.PingTimeoutDefault = 10 * time.Millisecond

	// Mock logic functions to prevent actual system interactions
	core.CallVirtualizer = func(args []string) error {
		if cliFakeSnapshotContainers(core.WorkPath(core.InstancesWord, "testinst-12345"), args) {
			return nil
		}
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "up") && !slices.Contains(args, "--no-start") {
			testRunningState = true
		} else if strings.Contains(argsStr, "stop") {
			testRunningState = false
		}
		return nil
	}
	core.CallVirtualizerDir = func(dir string, args []string) error {
		if cliFakeSnapshotContainers(dir, args) {
			return nil
		}
		return core.CallVirtualizer(args)
	}
	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if out, ok := coretest.AnswerPlatform(args, core.PlatformLinuxAmd64, nil); ok {
			return out, nil
		}
		if strings.Contains(argsStr, "--version") {
			return []byte("Docker version 28.3.3"), nil
		}
		if argsStr == "compose version --short" {
			return []byte("2.29.1"), nil
		}
		if strings.Contains(argsStr, "stats") {
			return []byte("elnid|50MiB / 2GiB|5%|1%"), nil
		}
		if strings.HasPrefix(argsStr, "ps ") && strings.HasSuffix(argsStr, "{{.ID}}") {
			return []byte("eln\telnid\n"), nil
		}
		if strings.HasPrefix(argsStr, "ps ") || argsStr == "ps" {
			if testRunningState {
				return []byte("Up testinst-eln-1"), nil
			}
			return []byte("Exited testinst-eln-1"), nil
		}
		if strings.Contains(argsStr, "pg_isready") {
			return []byte("accepting connections"), nil
		}
		if strings.Contains(argsStr, "psql") {
			return []byte("success"), nil
		}
		if strings.Contains(argsStr, "volumes") {
			return []byte("testinst-12345_chemotion_app"), nil
		}
		if len(args) > 1 && args[len(args)-2] == "runner" {
			rubyScript := args[len(args)-1]
			var jsonInput map[string]any
			if stdin != nil {
				dec := json.NewDecoder(stdin)
				_ = dec.Decode(&jsonInput)
			}
			if strings.Contains(rubyScript, "unless found.size == 1") {
				// the user finder: the user is test@example.com, TT for short
				key, _ := jsonInput["user"].(string)
				if !testUserExists || (key != "test@example.com" && !strings.EqualFold(key, "TT")) {
					return []byte(`{"found":[]}`), nil
				}
				found := `[{"id":1,"email":"test@example.com","abbr":"TT","name":"first last"}]`
				switch {
				case strings.Contains(rubyScript, "user.destroy"):
					testUserExists = false
					return []byte(`{"found":` + found + `,"result":"@deleted"}`), nil
				case strings.Contains(rubyScript, "locked_at"):
					return []byte(`{"found":` + found + `,"result":"already"}`), nil
				case strings.Contains(rubyScript, "user.update"):
					return []byte(`{"found":` + found + `,"result":"true"}`), nil
				case strings.Contains(rubyScript, "user.type"):
					return []byte(`{"found":` + found + `,"details":{"firstname":"first","lastname":"last","type":"Person"}}`), nil
				}
				return []byte(`{"found":` + found + `}`), nil
			}
			if strings.Contains(rubyScript, "User.find_by") && strings.Contains(rubyScript, "user ? user.email : 'nil'") {
				if email, ok := jsonInput["email"].(string); ok {
					if email == "test@example.com" && testUserExists {
						return []byte(`[{"email":"test@example.com","abbr":"TT","current":null,"last":null,"has_space":true,"used":0,"allocated":0}]`), nil
					}
				}
				return []byte("nil"), nil
			}
			if strings.Contains(rubyScript, "User.new(data)") {
				testUserExists = true
				return []byte("true"), nil
			}
			if strings.Contains(rubyScript, "User.where(deleted_at: nil)") {
				return []byte(`[{"email":"test@example.com","abbr":"TT","current":null,"last":null,"has_space":true,"used":0,"allocated":0}]`), nil
			}
		}
		fullCmd := name + " " + strings.Join(args, " ")
		return cliTestShellStub(fullCmd)
	}
	core.DownloadFile = func(fileURL string, downloadLocation string) (string, error) {
		// Create a dummy file to satisfy ExistingFile checks
		path := downloadLocation
		_ = core.WriteFileDefault(path, []byte("services:\n  eln:\n    image: eln-image\n    ports:\n      - \"4000:4000\"\n"))
		return path, nil
	}
	engine.InstancePing = func(givenName string) string {
		return "200 OK"
	}
	engine.GetLatestVersion = func() string {
		return core.VersionCLI
	}
	engine.CheckLatestVersion = func() (string, error) {
		return core.VersionCLI, nil
	}

	// Stub the CLI prompter to avoid blocking for user interaction.
	origPrompter := prompter
	prompter = stubPrompter{}
	core.StartSpinner = func(title string, action func(context.Context) error, ctx context.Context) error {
		return action(ctx)
	}

	// Setup mock configuration file
	core.Conf.Set("version", "3.0")
	core.Conf.Set(core.JoinKey(core.StateWord, "version"), core.VersionCLI)
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "testinst")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "name"), "testinst-12345")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "accessAddress"), "http://localhost:4000")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "eln-image-3.1.2")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "port"), 4000)
	// The telemetry question was answered: tests that pretend to be a
	// terminal are not asked it (TestTelemetryConsent* ask it on purpose),
	// and no test touches the real crontab.
	core.Conf.Set(core.JoinKey(core.StateWord, core.TelemetryWord, "asked_version"), core.VersionCLI)
	// and so was the mailing-list question (TestRegister* ask it on purpose)
	core.Conf.Set(core.JoinKey(core.StateWord, core.TelemetryWord, "registered"), true)
	cron := ""
	restoreCrontab := core.SetCrontabMocksForTest(
		func() (string, error) { return cron, nil },
		func(c string) error { cron = c; return nil },
	)
	_ = core.Conf.WriteConfig()

	core.CurrentInstance = "testinst"

	// Reinitialize logging for captured stdout
	core.InitLog()

	return func() {
		config.ImageFileReader, config.AppFileRestorer = origImageFileReader, origAppFileRestorer
		core.ReleaseConfigLock() // a test may leave this process holding chem_orc.lock
		// rootCmd and every subcommand are package-level globals reused by
		// every test — any flag a test sets (e.g. --quiet, or a connect
		// command's --local-port) survives across tests otherwise, since
		// cobra/pflag flags are mutated in place rather than copied per
		// Execute() call (and --quiet specifically is read via a live
		// Viper<->pflag binding, not a one-time copy — see bindFlags'
		// BindPFlag). Reset every flag on every command back to its
		// registered default before the next test runs.
		resetCommandFlagsRecursively(rootCmd)
		zerolog.FatalExitFunc = origExitFunc
		if hadHome {
			_ = os.Setenv("HOME", origHome)
		} else {
			_ = os.Unsetenv("HOME")
		}
		prompter = origPrompter
		// Restore original functions and state
		core.CallVirtualizer = origCallVirtualizer
		core.CallVirtualizerDir = origCallVirtualizerDir
		core.ExecCommandDir = origExecCommandDir
		core.DownloadFile = origDownloadFile
		core.WorkDir = origWorkDir
		core.Conf = origConf
		core.CurrentInstance = origCurrentInstance
		core.CommandForCLI = origCommandForCLI
		config.DefaultConfigsFS = origDefaultConfigsFS
		listCandidates, removeImages, staleImagesNote = origListCandidates, origRemoveImages, origStaleNote
		anyInstanceUp = origAnyInstanceUp
		restoreCrontab()
		engine.InstancePing = origInstancePing
		engine.GetLatestVersion, engine.CheckLatestVersion = origGetLatestVersion, origCheckLatestVersion
		core.PingInterval = origPingInterval
		core.PingTimeoutExited = origPingTimeoutExited
		core.PingTimeoutDefault = origPingTimeoutDefault
	}
}

// cliTestShellStub is a test-only package-level func-var seam. It is the
// default fake fully-arbitrary shell-command output used by ExecCommandDir's
// fallback branch in testSetup; individual tests (e.g. TestCLIManageRestic)
// may temporarily reassign it to layer additional fake behavior for the
// duration of their run, then restore it. It is scoped to the cli test package only.
var cliTestShellStub = cliTestFakeShellOutput

// cliTestFakeShellOutput reproduces the fake shell-command parsing logic of
// the exec stubs in these tests.
func cliTestFakeShellOutput(command string) ([]byte, error) {
	// Mock responses for different system/exec commands
	if strings.Contains(command, "stats") {
		return []byte("eln-container elnid 50MiB 5% 1%"), nil
	}
	if strings.Contains(command, "rails c") {
		// Extract the rails command being echoed to rails c
		_, after, ok := strings.Cut(command, "echo ")
		if ok {
			cmdPart := after
			before, _, ok := strings.Cut(cmdPart, " |")
			if ok {
				railsCmd := before
				railsCmd = strings.Trim(railsCmd, "\\\"'`")

				if strings.Contains(railsCmd, "User.create") {
					testUserExists = true
					return []byte(railsCmd + "\n true"), nil
				}
				if strings.Contains(railsCmd, "User.find_by") && strings.Contains(railsCmd, "destroy") {
					testUserExists = false
					return []byte(railsCmd + "\n@deleted"), nil
				}
				if strings.Contains(railsCmd, ".update") {
					return []byte(railsCmd + "\n true"), nil
				}
				if strings.Contains(railsCmd, "User.find_by") {
					if testUserExists {
						return []byte(railsCmd + "\ntest@example.com"), nil
					}
					return []byte(railsCmd + "\nnil"), nil
				}
				if strings.Contains(railsCmd, "User.where") && strings.Contains(railsCmd, "deleted_at") {
					return []byte(railsCmd + "\n[\"test@example.com\"]"), nil
				}
				if strings.Contains(railsCmd, "User.where") && strings.Contains(railsCmd, "email") {
					return []byte(railsCmd + "\nfirst%last%abbrev%Person"), nil
				}
				return []byte(railsCmd + "\noutput"), nil
			}
		}
	}
	if strings.Contains(command, "--version") {
		return []byte("Docker version 28.3.3"), nil
	}
	if strings.HasSuffix(command, "compose version --short") {
		return []byte("2.29.1"), nil
	}
	if strings.Contains(command, "volume ls -q") {
		return []byte("testinst_chemotion_db\ntestinst_chemotion_data\nother_volume\ndb-backup\ndata-backup\n"), nil
	}
	if strings.Contains(command, "volumes") {
		return []byte("testinst-12345_chemotion_app"), nil
	}
	if strings.Contains(command, "volume rm") {
		return []byte("testinst-12345_chemotion_app"), nil
	}
	if strings.Contains(command, "ps") {
		if testRunningState {
			return []byte("Up testinst-eln-1"), nil
		}
		return []byte("Exited testinst-eln-1"), nil
	}
	return []byte("output"), nil
}

func TestAdvancedInfo(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "check", "info"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "This is what we know about the host machine") {
		t.Errorf("Expected info output, got: %s", output)
	}
}

// In quiet mode `system info` writes a .system.info file; a dry run writes
// none and puts the information into the log instead.
func TestSystemInfoQuietDryRunWritesNoFile(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "check", "info", "--quiet", "--dry-run"})
		_ = rootCmd.Execute()
	})

	if found, _ := filepath.Glob("*.system.info"); len(found) > 0 {
		t.Errorf("a dry run wrote %v", found)
	}
	if log, _ := os.ReadFile(core.LogPath(core.LogFilename)); !strings.Contains(string(log), "[DRY-RUN] would write a .system.info file") {
		t.Errorf("the log lacks the system information:\n%s", log)
	}
}

func TestAdvancedUpdate(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "update", "--disable-autocheck"})
		_ = rootCmd.Execute()
	})

	if strings.Contains(output, "panic") {
		t.Errorf("update --disable-autocheck failed: %s", output)
	}
}

func TestAdvancedUninstall(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	pretendTerminal(t)

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "uninstall"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Uninstall operates in debug mode") {
		t.Errorf("uninstall failed, output: %s", output)
	}
}

func TestOnOffRestart(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Test ON
	outputOn := captureOutput(func() {
		rootCmd.SetArgs([]string{"on"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outputOn, "Successfully started") {
		t.Errorf("on failed, output: %s", outputOn)
	}

	// Test OFF
	outputOff := captureOutput(func() {
		rootCmd.SetArgs([]string{"off"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outputOff, "Successfully stopped") {
		t.Errorf("off failed, output: %s", outputOff)
	}

	// Test RESTART
	outputRestart := captureOutput(func() {
		rootCmd.SetArgs([]string{"restart"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outputRestart, "Successfully started") {
		t.Errorf("restart failed, output: %s", outputRestart)
	}
}

func TestInstanceList(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "instances"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "testinst") {
		t.Errorf("list failed, output: %s", output)
	}
}

// `instance check status` shows the status, then the ping result, then the
// statistics (it replaces `stat` and `ping`).
func TestInstanceCheckStatus(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = true // only an instance that is up is pinged

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "status"})
		_ = rootCmd.Execute()
	})

	iStatus := strings.Index(output, "The status of testinst is")
	iPing := strings.Index(output, "Ping: ")
	iStats := strings.Index(output, "Its stats are")
	if iStatus < 0 || iPing < iStatus || iStats < iPing {
		t.Errorf("want the status, then the ping, then the stats; got offsets %d, %d, %d in output: %s", iStatus, iPing, iStats, output)
	}
	if !strings.Contains(output, "Memory") || !strings.Contains(output, "CPU") {
		t.Errorf("no statistics in the output: %s", output)
	}
}

// An instance that is not up is not pinged.
func TestInstanceCheckStatusSkipsPingWhenDown(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	testRunningState = false

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "status"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(output, "Ping: skipped") {
		t.Errorf("a stopped instance should not be pinged, output: %s", output)
	}
}

func TestInstanceConsole(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	testRunningState = true // Simulate running instance so we can drop into console

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "console", "shell"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Entering shell") {
		t.Errorf("console failed, output: %s", output)
	}
}

func TestInstanceLog(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "check", "logs", "--all"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Printing logs for the instance-service") {
		t.Errorf("log failed, output: %s", output)
	}
}

func TestInstanceSwitch(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Switch requires >1 instances to swtich
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	_ = core.Conf.WriteConfig()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"switch", "otherinst"})
		_ = rootCmd.Execute()
	})

	// Check components independently to avoid ANSI escape sequences (color codes) mismatch
	if !strings.Contains(output, "switched to") || !strings.Contains(output, "otherinst") {
		t.Errorf("switch failed, output: %s", output)
	}
}

// TestInstanceSwitchViaSelectedInstanceFlag covers the equivalence the user
// specified: `-i <name> instance switch` (no positional) must have the same
// effect as `instance switch <name>` (positional, no -i) — -i is a valid
// alternate source for switch's target when no positional is given.
func TestInstanceSwitchViaSelectedInstanceFlag(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	_ = core.Conf.WriteConfig()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"-i", "otherinst", "switch"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "switched to") || !strings.Contains(output, "otherinst") {
		t.Errorf("switch via -i failed, output: %s", output)
	}

	persisted := ""
	_ = core.Conf.UnmarshalKey(core.JoinKey(core.StateWord, core.SelectorWord), &persisted)
	if persisted != "otherinst" {
		t.Errorf("expected the switch to persist to chem_orc.yml, got selected=%q", persisted)
	}
}

// TestInstanceSwitchAmbiguousUsageErrors covers the rule that -i and switch's
// own positional target must never both be given — even when the values
// agree — and that neither source is silently preferred over the other.
func TestInstanceSwitchAmbiguousUsageErrors(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "third", "name"), "third-11111")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "fourth", "name"), "fourth-22222")
	_ = core.Conf.WriteConfig()

	cases := [][]string{
		{"-i", "third", "switch", "third"}, // matching values — still ambiguous
		{"-i", "two", "switch", "fourth"},  // conflicting values
	}
	for _, args := range cases {
		var runErr error
		_ = captureOutput(func() {
			rootCmd.SetArgs(args)
			runErr = rootCmd.Execute()
		})
		if runErr == nil {
			t.Errorf("expected an ambiguous-usage error for args %v, got nil", args)
		}
	}

	// Neither case should have persisted a switch.
	persisted := ""
	_ = core.Conf.UnmarshalKey(core.JoinKey(core.StateWord, core.SelectorWord), &persisted)
	if persisted == "third" || persisted == "fourth" {
		t.Errorf("ambiguous usage must not persist a switch, got selected=%q", persisted)
	}
}

// TestSelectedInstanceIgnoredUnderAdvancedGuiWorkspace covers the warning
// that must fire (not error) whenever -i is passed under advanced/gui/
// workspace — trees where instance selection has no meaning — and that it
// fires for real subcommands under each tree, not just the bare menu.
func TestSelectedInstanceIgnoredUnderAdvancedGuiWorkspace(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	cases := []struct {
		name string
		args []string
	}{
		{"advanced", []string{"-i", "testinst", "system", "check", "info"}},
		{"workspace", []string{"-i", "testinst", "system", "maintain", "files", "list"}},
	}
	for _, c := range cases {
		output := captureOutput(func() {
			rootCmd.SetArgs(c.args)
			_ = rootCmd.Execute()
		})
		if !strings.Contains(output, "has no effect on") {
			t.Errorf("%s: expected the -i-ignored warning, output was:\n%s", c.name, output)
		}
	}
}

// `instance new` makes a new instance: -i has no effect there, and says so.
func TestSelectedInstanceIgnoredByInstanceNew(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { return false }} // no extra options, no start
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"-i", "testinst", "instance", "new", "fresh", "--name", "another", "--address", "http://localhost:4003"})
		_ = rootCmd.Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	if !strings.Contains(output, "has no effect on `chemOrc instance new` commands") {
		t.Errorf("-i was not called ineffective for instance new fresh:\n%s", output)
	}
	if !strings.Contains(output, "Successfully created a new instance") {
		t.Errorf("instance new fresh with -i failed:\n%s", output)
	}
}

// `instance new` needs no instance to exist (the rest of the instance
// branch does): the first instance is made with it.
func TestInstanceNewWithoutInstances(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { return false }} // no extra options, no start
	core.Conf.Set(core.InstancesWord, map[string]any{})
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "")
	core.CurrentInstance = ""
	if n := len(core.AllInstances()); n != 0 {
		t.Fatalf("setup: %d instances left", n)
	}
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "fresh", "--name", "first", "--address", "http://localhost:4004"})
		err = rootCmd.Execute()
	})
	resetCommandFlagsRecursively(rootCmd)
	if err != nil || !strings.Contains(output, "Successfully created a new instance") {
		t.Errorf("instance new fresh with no instances: err = %v, output:\n%s", err, output)
	}
	if strings.Contains(output, "has no effect on") {
		t.Errorf("-i was called ineffective though not given:\n%s", output)
	}
}

// TestSelectedInstanceNotPersistedByUnrelatedWriteConfig is a regression test:
// Conf.BindPFlag on
// selected-instance meant Viper's WriteConfig()/AllSettings() always
// serialized -i's live value, so ANY unrelated WriteConfig() call (e.g.
// proxy/dozzle configure, unrelated to instance selection at all) silently
// persisted the transient -i override to chem_orc.yml. Fixed by not binding
// selected-instance at all (cli/initialize.go's bindFlags).
func TestSelectedInstanceNotPersistedByUnrelatedWriteConfig(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	core.Conf.Set(core.JoinKey(core.StateWord, core.SelectorWord), "testinst")
	_ = core.Conf.WriteConfig()

	// Run any command with -i set to a DIFFERENT instance than the persisted
	// selection — this is what actually registers/parses the flag (and, before
	// the fix, would have bound it into Viper). core.CurrentInstance is left
	// holding the flag's value afterward, same as any real invocation.
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "-i", "otherinst", "system", "check", "info"})
		_ = rootCmd.Execute()
	})
	if core.CurrentInstance != "otherinst" {
		t.Fatalf("expected -i to set core.CurrentInstance in-memory, got %q", core.CurrentInstance)
	}

	// Simulate one of the ~12 unrelated WriteConfig() call sites elsewhere in
	// the codebase (none of which have anything to do with instance selection).
	if err := core.WriteConfig(false); err != nil {
		t.Fatalf("WriteConfig failed: %v", err)
	}

	persisted := ""
	_ = core.Conf.UnmarshalKey(core.JoinKey(core.StateWord, core.SelectorWord), &persisted)
	if persisted != "testinst" {
		t.Errorf("an unrelated WriteConfig() call must not persist -i's transient value; expected selected=testinst, got %q", persisted)
	}
}

func TestInstanceSnapshot(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "snapshot", "--db-only"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Snapshot successful") {
		t.Errorf("snapshot failed, output: %s", output)
	}
}

func TestInstanceRestore(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Create mock files for validation
	dbFile := core.JoinPath(core.WorkDir, "mock.sql.gz")
	fDb, _ := os.Create(dbFile)
	gwDb := gzip.NewWriter(fDb)
	_, _ = gwDb.Write([]byte("-- " + core.PgDumpHeader + "\nSELECT 1;\n-- " + core.PgDumpTrailer + "\n"))
	_ = gwDb.Close()
	_ = fDb.Close()
	dataFile := core.JoinPath(core.WorkDir, "mock.tar.gz")
	_ = core.WriteFileDefault(dataFile, []byte("data content"))

	// Create symlinks
	symlinkDB := "symlink.sql.gz"
	_ = os.Symlink(dbFile, symlinkDB)
	symlinkData := "symlink.tar.gz"
	_ = os.Symlink(dataFile, symlinkData)

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "from-backup", "--db", symlinkDB, "--data", symlinkData, "--name", "restoredinst", "--address", "http://localhost:4001"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Restoration completed successfully") {
		t.Errorf("restore failed, output: %s", output)
	}
}

func TestInstanceNew(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { return false }} // no extra options, no start

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "fresh", "--name", "newinst", "--address", "http://localhost:4002"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Successfully created a new instance") {
		t.Errorf("new failed, output: %s", output)
	}
}

func TestInstanceRemove(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Create multiple instances so deletion is permitted
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "name"), "otherinst-56789")
	core.Conf.Set(core.JoinKey(core.InstancesWord, "otherinst", "port"), 4001)
	_ = core.Conf.WriteConfig()

	// Create temporary folder structure for removal to delete
	_ = core.MkdirAllDefault(core.JoinPath(core.WorkDir, core.InstancesWord, "otherinst-56789"))

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "remove", "--name", "otherinst", "--force"})
		_ = rootCmd.Execute()
	})

	// Core removal should succeed
	if strings.Contains(output, "fail") {
		t.Errorf("remove failed, output: %s", output)
	}
}

func TestInstanceReset(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "reset"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Resetting instance by removing volume") {
		t.Errorf("reset failed, output: %s", output)
	}
}

func TestUserCommands(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	testRunningState = true // Simulate running instance

	// user list
	outList := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "list"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList, "test@example.com") {
		t.Errorf("user list failed, output: %s", outList)
	}

	// user create
	outCreate := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "create", "--email", "test@example.com", "--firstname", "fn", "--lastname", "ln", "--abbreviation", "ab"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outCreate, "User created successfully") {
		t.Errorf("user create failed, output: %s", outCreate)
	}

	// user describe
	outDescribe := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "describe", "--email", "test@example.com"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outDescribe, "firstname") && !strings.Contains(outDescribe, "lastname") {
		t.Errorf("user describe failed, output: %s", outDescribe)
	}

	// user update
	outUpdate := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "update", "--email", "test@example.com", "--firstname", "newname"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outUpdate, "Firstname changed successfully") {
		t.Errorf("user update failed, output: %s", outUpdate)
	}

	// user unlock
	outUnlock := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "unlock", "--email", "test@example.com"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outUnlock, "unlocked successfully") && !strings.Contains(outUnlock, "unlocked state") {
		t.Errorf("user unlock failed, output: %s", outUnlock)
	}

	// user delete
	outDelete := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "users", "delete", "--email", "test@example.com"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outDelete, "deleted successfully") {
		t.Errorf("user delete failed, output: %s", outDelete)
	}
}

func TestCLIManageRestic(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origShellStub := cliTestShellStub
	defer func() { cliTestShellStub = origShellStub }()

	cliTestShellStub = func(command string) ([]byte, error) {
		if strings.Contains(command, "snapshots") {
			return []byte(`[{"id":"12345678","time":"2026-06-22T10:34:08Z","paths":["/archive"],"hostname":"test-host","username":"test-user"}]`), nil
		}
		if strings.Contains(command, "backup") || strings.Contains(command, "restore") || strings.Contains(command, "forget") || strings.Contains(command, "init") {
			return []byte("success"), nil
		}
		return origShellStub(command)
	}

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := os.MkdirAll(instDir, 0755); err != nil {
		t.Fatalf("failed to create mock instance directory: %v", err)
	}
	// an existing restic repository (listing never creates one) and its password
	repoDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceArchiveFolder)
	if err := core.MkdirAllDefault(repoDir); err != nil {
		t.Fatalf("failed to create repo dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(repoDir, "config"), []byte("{}")); err != nil {
		t.Fatalf("failed to write repo config marker: %v", err)
	}
	coretest.SetArchivePassword(t, "testinst-12345", "test-password")

	// Mock DB check and clean DB schema execution
	origCallVirtualizerDir := core.CallVirtualizerDir
	defer func() { core.CallVirtualizerDir = origCallVirtualizerDir }()
	core.CallVirtualizerDir = func(dir string, args []string) error {
		return nil
	}
	// pg_isready is already handled by the base testSetup ExecCommandDir
	// stub, so no additional seam override is needed here.

	// Test instance backup restore <target> where target is a restic snapshot ID: the
	// target is recognised as an archive and reaches backup.ArchiveToSnapshotSet,
	// whose refusal (this archive holds no compose file) comes back as the
	// command's error.

	var errRestore error
	outRestore := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "restore", "12345678", "--take-name", "--move-backups"})
		errRestore = rootCmd.Execute()
	})
	if errRestore == nil || !strings.Contains(errRestore.Error(), "could not restore archive 12345678") || !strings.Contains(errRestore.Error(), "no compose.yml") {
		t.Errorf("expected the archive restore's refusal, got %v, output: %s", errRestore, outRestore)
	}

	// Test instance backup prune --type archive
	outBackups := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "prune", "--type", "archive", "--force"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outBackups, "Existing restic archives") || !strings.Contains(outBackups, "All existing restic archives are within the retention limit") {
		t.Errorf("backups CLI failed, output: %s", outBackups)
	}
}

func TestInstanceFullSnapshot(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// the default: a full snapshot
	outBackup := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "snapshot"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outBackup, "Snapshot successful") {
		t.Errorf("full snapshot failed, output: %s", outBackup)
	}
}

func TestInstanceServices(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// Write mock compose files so that services list works
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
	}
	mockCompose := []byte(`version: '3.9'
services:
  db:
    image: postgres:15
  eln:
    image: complat/chemotion:eln-4.0.2
  ketchersvc:
    image: complat/chemotion:ketchersvc-4.0.2
`)
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), mockCompose); err != nil {
		t.Fatalf("failed to write compose.yml: %v", err)
	}

	// 1. List services
	outList := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "list", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList, "without it: "+core.ServiceStops("ketchersvc")) {
		t.Errorf("list services should say what stops working, output: %s", outList)
	}
	if !strings.Contains(outList, "ketchersvc: on,") {
		t.Errorf("list services failed, output: %s", outList)
	}

	// 2. Disable ketchersvc
	outDisable := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "disable", "ketchersvc", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outDisable, "ketchersvc is off: "+core.ServiceStops("ketchersvc")) {
		t.Errorf("disable should say what stops working, output: %s", outDisable)
	}
	if !strings.Contains(outDisable, "Service ketchersvc successfully disabled") {
		t.Errorf("disable service failed, output: %s", outDisable)
	}

	// 3. Verify ketchersvc is disabled in the services list
	outList2 := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "list", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList2, "ketchersvc: off,") {
		t.Errorf("verifying disabled service failed, output: %s", outList2)
	}

	// 4. Enable ketchersvc
	outEnable := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "enable", "ketchersvc", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outEnable, "Service ketchersvc successfully enabled") {
		t.Errorf("enable service failed, output: %s", outEnable)
	}

	// 5. Verify ketchersvc is enabled again
	outList3 := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "settings", "services", "list", "--name", "testinst"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outList3, "ketchersvc: on,") {
		t.Errorf("verifying enabled service failed, output: %s", outList3)
	}
}

// Quiet mode prints nothing when a service goes off: the line about what
// stops working goes to the log only.
func TestInstanceServicesQuietIsSilent(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  db:\n    image: postgres:15\n  eln:\n    image: complat/chemotion:eln-4.0.2\n  ketchersvc:\n    image: complat/chemotion:ketchersvc-4.0.2\n"
	if err := core.WriteFileDefault(core.JoinPath(instDir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	// InitLog (run by captureOutput) reads quiet from os.Args
	origArgs := os.Args
	os.Args = append(append([]string{}, origArgs...), "--quiet")
	defer func() { os.Args = origArgs; core.InitLog() }()
	out := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "instance", "settings", "services", "disable", "ketchersvc", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("disable: %v", err)
		}
	})
	if strings.TrimSpace(out) != "" {
		t.Errorf("quiet mode printed: %q", out)
	}
}

// TestInstanceFilesCLI exercises `instance maintain files in`/`out`
// end-to-end through the real command tree (rootCmd), proving the "files"
// command dispatches to its "in"/"out" subcommands. core.CallVirtualizer
// is stubbed by testSetup to just return true, so this doesn't touch Docker —
// it only verifies positional-arg resolution, the --name flag, and the
// success messages that engine.CopyIntoInstance/CopyOutInstance's callers emit.
func TestInstanceFilesCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	// 1. Bare `instance maintain files` (no subcommand) must not crash. In quiet mode
	// runMenu refuses outright with a usage hint instead of prompting, which
	// is the established convention for every other bare parent command in
	// this tree (e.g. `system plugins dozzle`, `manage services`). Run this before
	// any non-quiet invocation in this test: core.WriteConfig's quiet/debug
	// preserve-restore round trip (triggered from root's PersistentPreRunE
	// via AutoCheckUpdate) only round-trips through the live --quiet flag
	// correctly the first time a fresh test's Viper has no cached override
	// for that key yet — once a non-quiet call has run and restored an
	// explicit `false`, Viper's Set()-based override permanently shadows the
	// flag on every later Get, by design (see core.WriteConfig).
	err := func() error {
		rootCmd.SetArgs([]string{"--quiet", "instance", "maintain", "files"})
		return rootCmd.Execute()
	}()
	if err == nil {
		t.Errorf("expected bare `instance maintain files` in quiet mode to error out with a usage hint, got nil error")
	} else if !strings.Contains(err.Error(), "requires a subcommand in quiet mode") {
		t.Errorf("expected a usage-hint error for bare `instance maintain files`, got: %v", err)
	}

	// 2. `instance maintain files in` with positional args and --name.
	outIn := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "files", "in", "/host/src/file.txt", "data/file.txt", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance maintain files in failed: %v", err)
		}
	})
	if !strings.Contains(outIn, "Successfully copied /host/src/file.txt to data/file.txt inside instance testinst") {
		t.Errorf("instance maintain files in: unexpected output: %s", outIn)
	}

	// 3. `instance maintain files out` with positional args and --name.
	outOut := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "maintain", "files", "out", "data/file.txt", "/host/dest/file.txt", "--name", "testinst"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("instance maintain files out failed: %v", err)
		}
	})
	if !strings.Contains(outOut, "Successfully copied data/file.txt from instance testinst to /host/dest/file.txt") {
		t.Errorf("instance maintain files out: unexpected output: %s", outOut)
	}
}

func TestCLIManageBackups(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	instDir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345", core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(instDir); err != nil {
		t.Fatalf("failed to create temp instDir: %v", err)
	}

	backupDir := instDir

	now := time.Now()
	formatStamp := func(t time.Time) string {
		return t.Format(core.FileStampLayout)
	}

	// 1. Create a backup from 2 days ago (keep)
	stamp2d := formatStamp(now.AddDate(0, 0, -2))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp2d+".sql.gz"), []byte("db 2d"))

	// 2. Create 3 backups from 10 days ago (keep 2, prune 1)
	t10_0 := time.Date(now.Year(), now.Month(), now.Day()-10, 12, 0, 0, 0, time.Local) // at noon: the three lie in one calendar week
	t10_1 := t10_0.Add(-1 * time.Hour)
	t10_2 := t10_0.Add(-2 * time.Hour)
	stamp10_0 := formatStamp(t10_0)
	stamp10_1 := formatStamp(t10_1)
	stamp10_2 := formatStamp(t10_2)
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_0+".sql.gz"), []byte("db 10-0"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_1+".sql.gz"), []byte("db 10-1"))
	_ = core.WriteFileDefault(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"), []byte("db 10-2"))

	// Quiet prune without --force must fail with a reason and delete
	// nothing, not report "Cleanup aborted." and exit 0.
	var errQuiet error
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "instance", "backup", "prune", "--name", "testinst", "--type", "snapshot"})
		errQuiet = rootCmd.Execute()
	})
	if errQuiet == nil || !strings.Contains(errQuiet.Error(), "--force") {
		t.Errorf("quiet prune without --force must fail and name --force, got %v", errQuiet)
	}
	if exists, _ := core.PathExists(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz")); !exists {
		t.Fatalf("quiet prune without --force deleted a snapshot")
	}

	// List and Prune backups using CLI with --force flag
	outPrune := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "backup", "prune", "--name", "testinst", "--type", "snapshot", "--force"})
		_ = rootCmd.Execute()
	})
	if !strings.Contains(outPrune, stamp2d+": KEEP") || !strings.Contains(outPrune, stamp10_2+": PRUNE") {
		t.Errorf("list backups output failed, output: %s", outPrune)
	}
	if !strings.Contains(outPrune, "Cleanup successful! Deleted 1 old snapshot files.") {
		t.Errorf("prune cleanup message failed, output: %s", outPrune)
	}

	// Verify file was deleted
	exists, _ := core.PathExists(core.JoinPath(backupDir, "testinst-12345-"+stamp10_2+".sql.gz"))
	if exists {
		t.Errorf("Expected file testinst-12345-%s.sql.gz to be deleted", stamp10_2)
	}
}

func TestInstanceDuplicateCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	sourceInternal := "testinst-12345"

	// Create source instance directory and compose file
	srcDir := core.JoinPath(core.WorkDir, core.InstancesWord, sourceInternal)
	if err := core.MkdirAllDefault(srcDir); err != nil {
		t.Fatalf("failed to create source dir: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.ComposeFilename), []byte("services:\n  eln:\n    image: eln-test:4.0\n    ports:\n      - \"4000:4000\"\n")); err != nil {
		t.Fatalf("failed to write source compose file: %v", err)
	}
	if err := core.WriteFileDefault(core.JoinPath(srcDir, core.OrcComposeFilename), []byte("services:\n  eln:\n    environment:\n      - PUBLIC_URL=http://localhost:4000\n")); err != nil {
		t.Fatalf("failed to write source cli compose: %v", err)
	}

	// Create a mock backup for the source instance
	backupDir := core.JoinPath(core.WorkDir, core.InstancesWord, sourceInternal, core.InstanceBackupFolder)
	if err := core.MkdirAllDefault(backupDir); err != nil {
		t.Fatalf("failed to create backup dir: %v", err)
	}

	now := time.Now()
	stamp := now.Format(core.FileStampLayout)
	dbFile := toSprintf("%s-%s.sql.gz", sourceInternal, stamp)
	dataFile := toSprintf("%s-%s.data.tar.gz", sourceInternal, stamp)

	fDb, err := os.Create(core.JoinPath(backupDir, dbFile))
	if err != nil {
		t.Fatalf("failed to create mock db backup file: %v", err)
	}
	gwDb := gzip.NewWriter(fDb)
	_, _ = gwDb.Write([]byte("-- " + core.PgDumpHeader + "\nSELECT 1;\n-- " + core.PgDumpTrailer + "\n"))
	_ = gwDb.Close()
	_ = fDb.Close()
	if err := core.WriteFileDefault(core.JoinPath(backupDir, dataFile), []byte("mock data")); err != nil {
		t.Fatalf("failed to write mock data backup: %v", err)
	}
	coretest.WriteFullSetParts(t, core.JoinPath(backupDir, strings.TrimSuffix(dataFile, core.SnapshotDataSuffix)))

	// Capture execution of CLI command
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"instance", "new", "duplicate", "local", "--name", "dupinst"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Restoration completed successfully") {
		t.Errorf("duplicate command failed, output: %s", output)
	}

	// Verify duplicate configurations exist in Conf
	dupName := core.Conf.GetString(core.JoinKey(core.InstancesWord, "dupinst", "name"))
	if dupName == "" {
		t.Fatalf("expected dupinst to be configured in Conf")
	}

	// Verify duplicate compose file exists
	dupDir := core.JoinPath(core.WorkDir, core.InstancesWord, dupName)
	exists, _ := core.PathExists(core.JoinPath(dupDir, core.ComposeFilename))
	if !exists {
		t.Errorf("expected duplicate compose file to exist at %s", core.JoinPath(dupDir, core.ComposeFilename))
	}
}

func TestAdvancedCleanupCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origExecCommandDir := core.ExecCommandDir
	defer func() { core.ExecCommandDir = origExecCommandDir }()

	core.ExecCommandDir = func(dir string, stdin io.Reader, name string, args ...string) ([]byte, error) {
		command := strings.Join(args, " ")
		if strings.Contains(command, "ps -a") && strings.Contains(command, "--filter") {
			return []byte("c2\tstaleinst-eln\tstaleinst-123\t" + core.InstallationID() + "\n"), nil // this installation's
		}
		return origExecCommandDir(dir, stdin, name, args...)
	}

	// Capture execution of CLI command
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "maintain", "cleanup"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Found 2 stale Docker resource") || !strings.Contains(output, "Stale resources cleanup completed successfully") {
		t.Errorf("cleanup command failed. Output was:\n%s", output)
	}
}

func TestProxyCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	selectOptCalls := 0
	getStringCalls := 0
	prompter = stubPrompter{
		selectFn: func(opts []string) string {
			selectOptCalls++
			switch selectOptCalls {
			case 1:
				return "set up the reverse proxy with nginx" // outer "system plugins proxy" menu: none configured yet
			default:
				return "none - HTTP only" // --ssl-type prompt
			}
		},
		stringFn: func() string {
			getStringCalls++
			if getStringCalls == 1 {
				return "80"
			}
			return "443"
		},
		confirmFn: func() bool { return false },
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "proxy"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Successfully configured nginx reverse proxy!") {
		t.Errorf("proxy configure command failed. Output was:\n%s", output)
	}
}

func TestDozzleCLI(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	prompter = stubPrompter{
		selectFn: func(opts []string) string {
			// Before Dozzle is configured, only the setup option (plus "back") is
			// offered — pick whichever configure/setup option is actually present.
			for _, o := range opts {
				if o == "setup Dozzle - a docker logs monitoring tool" || o == "configure - set up Dozzle parameters" {
					return o
				}
			}
			return opts[0]
		},
		stringFn:  func() string { return "8080" },
		confirmFn: func() bool { return true },
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Successfully configured Dozzle!") {
		t.Errorf("dozzle configure command failed. Output was:\n%s", output)
	}

	// Re-running now that Dozzle is configured should print the status directly
	// (not offer it as a menu choice) and offer only the actions that make
	// sense for that status — in the test environment `docker compose ps`
	// reports nothing running, so DozzleStatus() reads "Stopped": only
	// "start" and "configure" should be offered, not "stop"/"restart"/"status".
	// Capture the first call's options, then answer with the exit sentinel so
	// runMenu returns errUserExit immediately instead of cascading into any
	// further prompt (returning something runMenu can't match to a menu item
	// would fall through to dispatching with nil args, which re-enters the
	// top-level interactive menu and loops forever).
	var offeredOpts []string
	prompter = stubPrompter{
		selectFn: func(opts []string) string {
			if offeredOpts == nil {
				offeredOpts = opts
			}
			return core.ColoredExit
		},
	}
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle"})
		_ = rootCmd.Execute()
	})

	if !strings.Contains(output, "Dozzle Service Status: Stopped") {
		t.Errorf("expected the status to be printed directly, output was:\n%s", output)
	}
	if !slices.Contains(offeredOpts, "start - start Dozzle service") ||
		!slices.Contains(offeredOpts, "configure - set up Dozzle parameters") {
		t.Errorf("expected start+configure to be offered while stopped, got: %v", offeredOpts)
	}
	if slices.Contains(offeredOpts, "status - check Dozzle running status") {
		t.Errorf("status should no longer be a menu choice (it's printed directly), got: %v", offeredOpts)
	}
	if slices.Contains(offeredOpts, "stop - stop Dozzle service") || slices.Contains(offeredOpts, "restart - restart Dozzle service") {
		t.Errorf("stop/restart should not be offered while stopped, got: %v", offeredOpts)
	}
}

// TestGuiConnectResolvesRemoteSessionAndTunnels exercises `gui connect` end
// to end: it requires the server as a positional argument, and its SSH calls
// go through the mockable sshTunnelCommand var. The local port defaults to the
// resolved remote GUI port.
func TestGuiConnectResolvesRemoteSessionAndTunnels(t *testing.T) {
	opened := stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate a free port for the test: %v", err)
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	origCmd := sshTunnelCommand
	defer func() { sshTunnelCommand = origCmd }()

	var sawTunnelArgs []string
	arm, stop := interruptAfter(1200 * time.Millisecond)
	defer stop()
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		argsStr := strings.Join(arg, " ")
		if strings.Contains(argsStr, "-N") && strings.Contains(argsStr, "-L") {
			sawTunnelArgs = arg
			arm()
			return exec.Command("sleep", "30")
		}
		// The remote session-info lookup (~/.chemorc_state's gui_state section).
		return exec.Command("echo", fmt.Sprintf("gui_state:\n    port: %d\n    token: faketoken", freePort))
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "gui", "connect", "fakehost"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("gui connect failed: %v", err)
		}
	})

	if want := fmt.Sprintf("http://127.0.0.1:%d/?token=code-for-faketoken", freePort); !opened.contains(want) {
		t.Errorf("expected the local port to default to the resolved remote GUI port %d, output was:\n%s", freePort, output)
	}
	found := false
	prefix := fmt.Sprintf("127.0.0.1:%d:127.0.0.1:%d", freePort, freePort)
	for _, a := range sawTunnelArgs {
		if strings.HasPrefix(a, prefix) {
			found = true
		}
	}
	if !found {
		t.Errorf("expected local==remote port %d in the tunnel args, got: %v", freePort, sawTunnelArgs)
	}
}

// TestGuiConnectSkipsSSHResolutionWhenAllFlagsGiven covers the "all flags
// given" branch (cli/gui-connect.go): when --remote-gui-port and --token
// are both explicitly provided, the SSH-based session-info lookup (`cat
// ~/.chemorc_state`) must be skipped entirely — only the tunnel's own SSH
// call should happen. Previously only the opposite (SSH-resolution) branch
// was tested (TestGuiConnectResolvesRemoteSessionAndTunnels, above). A real
// Execute() of `gui connect` lets Cobra merge a parent's PersistentFlags into
// the command's LocalFlags() cache for the rest of the test binary's run;
// TestCommandTreeSnapshot (tree_test.go, which runs after this file) passes
// with that cache in place.
func TestGuiConnectSkipsSSHResolutionWhenAllFlagsGiven(t *testing.T) {
	opened := stubOpenBrowser(t)
	teardown := testSetup(t)
	defer teardown()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("failed to allocate a free port for the test: %v", err)
	}
	freePort := ln.Addr().(*net.TCPAddr).Port
	ln.Close()

	origCmd := sshTunnelCommand
	defer func() { sshTunnelCommand = origCmd }()

	resolutionCallSeen := false
	arm, stop := interruptAfter(1200 * time.Millisecond)
	defer stop()
	sshTunnelCommand = func(name string, arg ...string) *exec.Cmd {
		argsStr := strings.Join(arg, " ")
		if strings.Contains(argsStr, "-N") && strings.Contains(argsStr, "-L") {
			// The tunnel's own SSH call - expected, let it run briefly then exit.
			arm()
			return exec.Command("sleep", "30")
		}
		// Anything else here means the SSH-based session resolution ran,
		// which it must not when --remote-gui-port/--token are both given.
		resolutionCallSeen = true
		return exec.Command("echo", "should not have been called")
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "gui", "connect", "fakehost",
			"--remote-gui-port", fmt.Sprintf("%d", freePort), "--token", "faketoken",
			"--local-port", fmt.Sprintf("%d", freePort)})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("gui connect failed: %v", err)
		}
	})

	if resolutionCallSeen {
		t.Errorf("expected the SSH-based session resolution to be skipped when --remote-gui-port/--token are both given")
	}
	if want := fmt.Sprintf("http://127.0.0.1:%d/?token=code-for-faketoken", freePort); !opened.contains(want) {
		t.Errorf("expected the explicitly-given port/token to be used, output was:\n%s", output)
	}
}

// TestDozzleConfigureOffersRestartOnlyWhenRunningAndChanged covers the
// restart-after-configure behavior: only offer it when Dozzle is currently
// running AND the configure actually changed something — not on a fresh
// configure (nothing was running yet), and not when re-running configure
// with the exact same values (nothing changed).
func TestDozzleConfigureOffersRestartOnlyWhenRunningAndChanged(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origExecCommand := core.ExecCommand
	defer func() { core.ExecCommand = origExecCommand }()
	dozzleRunning := false
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "compose") && strings.Contains(argsStr, "ps") {
			if dozzleRunning {
				return []byte("Up 5 minutes"), nil
			}
			return []byte(""), nil
		}
		return origExecCommand(stdin, name, args...)
	}

	restartConfirmAsked := false
	prompter = stubPrompter{
		confirmFn: func() bool {
			restartConfirmAsked = true
			return true
		},
	}

	// 1. First-time configure: Dozzle was never running, so no restart offer
	// should happen even though the configuration is brand new.
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=8080", "--scope-all", "--pull=false"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("initial configure failed: %v", err)
		}
	})
	if restartConfirmAsked {
		t.Error("should not have offered a restart: Dozzle was not running yet")
	}
	if strings.Contains(output, "restarted successfully") {
		t.Errorf("should not have restarted, output was:\n%s", output)
	}

	// 2. Now simulate Dozzle running, then re-configure with the SAME values:
	// nothing actually changed, so still no restart offer.
	dozzleRunning = true
	restartConfirmAsked = false
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=8080", "--scope-all", "--pull=false"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("unchanged re-configure failed: %v", err)
		}
	})
	if restartConfirmAsked {
		t.Error("should not have offered a restart: configuration did not change")
	}
	if strings.Contains(output, "restarted successfully") {
		t.Errorf("should not have restarted (unchanged config), output was:\n%s", output)
	}

	// 3. Still running, but this time actually change the port: a restart
	// should be offered, and (confirmFn answering yes) actually performed.
	restartConfirmAsked = false
	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=9090", "--scope-all", "--pull=false"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("changed re-configure failed: %v", err)
		}
	})
	if !restartConfirmAsked {
		t.Error("should have offered a restart: Dozzle is running and its config changed")
	}
	if !strings.Contains(output, "restarted successfully") {
		t.Errorf("expected a restart to have happened, output was:\n%s", output)
	}
}

// TestDozzleConfigurePullOffersRestartEvenIfComposeUnchanged covers the case
// added alongside the --pull flag: pulling a fresh image is a real reason to
// offer a restart even when the compose file's bytes are byte-identical to
// before (same port/scope) — the running container won't use the new image
// until it's recreated.
func TestDozzleConfigurePullOffersRestartEvenIfComposeUnchanged(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	origExecCommand := core.ExecCommand
	defer func() { core.ExecCommand = origExecCommand }()
	core.ExecCommand = func(stdin io.Reader, name string, args ...string) ([]byte, error) {
		argsStr := strings.Join(args, " ")
		if strings.Contains(argsStr, "compose") && strings.Contains(argsStr, "ps") {
			return []byte("Up 5 minutes"), nil
		}
		return origExecCommand(stdin, name, args...)
	}

	prompter = stubPrompter{confirmFn: func() bool { return true }}

	// DozzleStatus is faked above to always report "Running" — seed the
	// compose file first via a quiet configure (--pull=false so it doesn't
	// touch the restart-offer path at all), then re-configure with identical
	// port/scope values and --pull=true.
	rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "dozzle", "configure", "--port=8090", "--scope-all", "--pull=false"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("seed configure failed: %v", err)
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"system", "plugins", "dozzle", "configure", "--port=8090", "--scope-all", "--pull=true"})
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("configure with --pull failed: %v", err)
		}
	})
	if !strings.Contains(output, "Dozzle image pulled successfully!") {
		t.Errorf("expected the image to have been pulled, output was:\n%s", output)
	}
	if !strings.Contains(output, "restarted successfully") {
		t.Errorf("expected a restart to be offered/performed after pulling despite unchanged compose content, output was:\n%s", output)
	}
}

// TestDozzleAndProxyDirectQuietInvocation covers `system plugins dozzle`/`system plugins proxy`
// in quiet mode: `./chemOrc --quiet system plugins dozzle configure --port=...
// --scope-all` must work although the menu entry itself can't be answered. As
// each menu action is a real Cobra subcommand, this must succeed with no prompts touched.
func TestDozzleAndProxyDirectQuietInvocation(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	prompter = stubPrompter{
		selectFn:  func([]string) string { t.Fatal("no prompt should fire in quiet mode"); return "" },
		stringFn:  func() string { t.Fatal("no prompt should fire in quiet mode"); return "" },
		confirmFn: func() bool { t.Fatal("no prompt should fire in quiet mode"); return false },
	}

	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "dozzle", "configure", "--port=9999", "--scope-all"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("dozzle configure --quiet failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully configured Dozzle!") {
		t.Errorf("dozzle configure --quiet failed. Output was:\n%s", output)
	}

	status, err := dozzle.Tool.Status()
	if err != nil || status == "Not Configured" {
		t.Errorf("expected dozzle to be configured after --quiet configure, got status=%q err=%v", status, err)
	}

	output = captureOutput(func() {
		rootCmd.SetArgs([]string{"--quiet", "system", "plugins", "proxy", "configure", "--type=nginx"})
		if err := rootCmd.Execute(); err != nil {
			t.Errorf("proxy configure --quiet failed: %v", err)
		}
	})
	if !strings.Contains(output, "Successfully configured nginx reverse proxy!") {
		t.Errorf("proxy configure --quiet failed. Output was:\n%s", output)
	}
}

func TestReleaseCLIBuild(t *testing.T) {
	// Paths relative to cli/ directory
	repoRoot := ".."

	// 1. Copy payload files to root (simulating workflow cp commands)
	filesToCopy := []struct {
		src string
		dst string
	}{
		{filepath.Join(repoRoot, "payload", "compose.yml"), filepath.Join(repoRoot, "compose.yml")},
	}

	for _, f := range filesToCopy {
		data, err := os.ReadFile(f.src)
		if err != nil {
			t.Fatalf("Failed to read source file %s: %v", f.src, err)
		}
		// Write to destination
		err = os.WriteFile(f.dst, data, 0644)
		if err != nil {
			t.Fatalf("Failed to write destination file %s: %v", f.dst, err)
		}
		// Register cleanup to remove the copied file
		t.Cleanup(func() {
			_ = os.Remove(f.dst)
		})
	}

	// 2. Run go mod verify
	verifyCmd := exec.Command("go", "mod", "verify")
	verifyCmd.Dir = repoRoot
	if output, err := verifyCmd.CombinedOutput(); err != nil {
		t.Fatalf("go mod verify failed: %v\nOutput:\n%s", err, string(output))
	}

	// 3. Compile for each platform using the build commands from release-cli.yml
	tempDir := t.TempDir()

	builds := []struct {
		goos   string
		goarch string
		output string
	}{
		{"linux", "amd64", "chemOrc"},
		{"darwin", "arm64", "chemOrc.arm.osx"},
		{"darwin", "amd64", "chemOrc.amd.osx"},
		{"windows", "amd64", "chemOrc.exe"},
	}

	for _, b := range builds {
		t.Run(b.goos+"-"+b.goarch, func(t *testing.T) {
			outputPath := filepath.Join(tempDir, b.output)
			cmd := exec.Command("go", "build", "-trimpath",
				`-ldflags=-s -w -X github.com/Chemotion/chemOrc/core.VersionCLI=test-tag`,
				"-o", outputPath, "../main.go")

			// Set the environment variables
			cmd.Env = append(os.Environ(),
				"CGO_ENABLED=0",
				"GOOS="+b.goos,
				"GOARCH="+b.goarch,
			)

			output, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("Failed to build for %s/%s. Error: %v\nOutput:\n%s", b.goos, b.goarch, err, string(output))
			}

			// For the platform matching the test host, actually run the binary
			// and confirm the ldflag really reached core.VersionCLI - a broken
			// symbol path (e.g. the wrong package) would otherwise only be
			// caught by someone noticing every release reports the same
			// version, which is exactly the bug this test exists to catch.
			if b.goos == runtime.GOOS && b.goarch == runtime.GOARCH {
				verCmd := exec.Command(outputPath, "--version")
				verOut, err := verCmd.CombinedOutput()
				if err != nil {
					t.Fatalf("Failed to run built binary --version: %v\nOutput:\n%s", err, string(verOut))
				}
				if !strings.Contains(string(verOut), "test-tag") {
					t.Fatalf("--version output does not contain the ldflag-injected version %q; got:\n%s", "test-tag", string(verOut))
				}
			}
		})
	}
}

// TestManagePatchConsoleUserRejectExtraPositionals is the regression test
// for the Args validator of `instance settings patch`, `instance maintain console`
// and `manage user`: without one cobra silently accepts unlimited positionals
// even though each handler only reads args[0], violating the "at most one
// positional" convention.
func TestManagePatchConsoleUserRejectExtraPositionals(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()

	cases := [][]string{
		{"--quiet", "instance", "settings", "patch", "a.yml", "b.yml"},
		{"--quiet", "instance", "maintain", "console", "shell", "extra"},
		{"--quiet", "instance", "users", "list", "extra"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			rootCmd.SetArgs(args)
			if err := rootCmd.Execute(); err == nil {
				t.Errorf("expected an error for two positional arguments, got none")
			}
		})
	}
}

// browserStub records the URLs openBrowser was asked to open.
type browserStub struct {
	mu     sync.Mutex
	opened []string
}

func (b *browserStub) urls() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.opened...)
}

func (b *browserStub) contains(url string) bool {
	return slices.Contains(b.urls(), url)
}

// stubOpenBrowser replaces openBrowser for one test. The dashboard URL carries
// a login code and deliberately doesn't reach the log, so tests check the
// URL handed to the browser instead of the command's output. The remote
// dashboard answers "code-for-<token>".
func stubOpenBrowser(t *testing.T) *browserStub {
	t.Helper()
	stub := &browserStub{}
	orig, origAsk := openBrowser, askLoginCode
	t.Cleanup(func() { openBrowser, askLoginCode = orig, origAsk })
	askLoginCode = func(_, token string) (string, bool, error) { return "code-for-" + token, true, nil }
	openBrowser = func(url string) {
		stub.mu.Lock()
		defer stub.mu.Unlock()
		stub.opened = append(stub.opened, url)
	}
	return stub
}

// A fatal must end the command by panicking up to Execute, never by exiting
// the process: os.Exit skips Execute's deferred ReleaseConfigLock, every
// deferred cleanup on the way up, and the recover that turns the fatal into
// main's exit code. zerolog's .Fatal() calls os.Exit, so neither the console
// notifier nor the prompt error path may use it. Runs in a child process,
// because the bug being guarded against would kill the test binary itself.
func TestFatalDoesNotExitTheProcess(t *testing.T) {
	if os.Getenv("CHEMORC_FATAL_CHILD") == "1" {
		fatalChild()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestFatalDoesNotExitTheProcess$", "-test.count=1")
	cmd.Env = append(os.Environ(), "CHEMORC_FATAL_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child process failed (%v); a fatal exited the process:\n%s", err, out)
	}
	for _, marker := range []string{"AFTER-NOTIFY", "PROMPT-ABORT-RECOVERED", "PROMPT-FAIL-RECOVERED"} {
		if !strings.Contains(string(out), marker) {
			t.Errorf("child output lacks %s:\n%s", marker, out)
		}
	}
}

func fatalChild() {
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)
	core.NotifyUI("fatal", "notify fatal from the test")
	println("AFTER-NOTIFY")
	for _, c := range []struct {
		err    error
		marker string
	}{{prompt.ErrUserAborted, "PROMPT-ABORT-RECOVERED"}, {toError("boom"), "PROMPT-FAIL-RECOVERED"}} {
		func() {
			defer func() {
				if r := recover(); r != nil && (core.FatalToError(r) != nil || r == errUserCancelled) {
					println(c.marker)
				}
			}()
			checkPromptErr(c.err, "test")
		}()
	}
}

// Execute's recover turns a engine fatal into the returned error with its
// cause intact, so callers can errors.Is it instead of matching text.
func TestExecuteKeepsTheFatalCause(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	sentinel := errors.New("planted cause")
	planted := &cobra.Command{Use: "plantedfatal", Hidden: true, RunE: func(*cobra.Command, []string) error {
		core.Fatal(toError("doing the thing: %w", sentinel), "planted fatal")
		return nil
	}}
	rootCmd.AddCommand(planted)
	defer rootCmd.RemoveCommand(planted)
	var err error
	_ = captureOutput(func() {
		rootCmd.SetArgs([]string{"plantedfatal"})
		err = Execute()
	})
	if !errors.Is(err, sentinel) {
		t.Errorf("Execute returned %v, which does not wrap the fatal's cause", err)
	}
}

// The last line of a failed run names the command and the reference a user
// quotes in a ticket ("<run>/<op>" of the action that failed), and says the
// details are in chem_orc.log; a fatal recovered by Execute gets the same.
func TestTheFinalErrorLineCarriesTheReference(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	var failedOp string
	planted := &cobra.Command{Use: "plantedfail", Hidden: true, RunE: func(*cobra.Command, []string) (err error) {
		done := core.ActionStart("planted", "")
		defer func() { done(err, recover()) }()
		failedOp = core.CurrentOpID()
		return toError("planted failure")
	}}
	plantedFatal := &cobra.Command{Use: "plantedfatal2", Hidden: true, RunE: func(*cobra.Command, []string) error {
		core.Fatal(toError("planted cause"), "planted fatal")
		return nil
	}}
	rootCmd.AddCommand(planted, plantedFatal)
	defer rootCmd.RemoveCommand(planted, plantedFatal)
	origBoth := core.ZBoth
	defer func() { core.ZBoth = origBoth }()
	for _, name := range []string{"plantedfail", "plantedfatal2"} {
		var buf bytes.Buffer
		_ = captureOutput(func() {
			core.ZBoth = zerolog.New(&buf) // captureOutput rebuilds the loggers
			rootCmd.SetArgs([]string{name})
			_ = Execute()
		})
		lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
		var last map[string]any
		if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
			t.Fatalf("%s: last line not JSON: %v", name, lines)
		}
		ref, _ := last["ref"].(string)
		if !strings.HasPrefix(ref, core.RunID()) {
			t.Errorf("%s: ref %q does not start with the run %s", name, ref, core.RunID())
		}
		if name == "plantedfail" && ref != core.RunID()+"/"+failedOp {
			t.Errorf("ref %q, want the failed action's %s/%s", ref, core.RunID(), failedOp)
		}
		want := "`" + rootCmd.Name() + " " + name + "` failed (reference " + ref + "); details in " + core.LogDisplayName
		if last["message"] != want || last["level"] != "error" || last["error"] == nil {
			t.Errorf("%s: final line %v, want message %q at error with the error", name, last, want)
		}
	}
}

// Without a terminal (cron, scripts, a dashboard under nohup or systemd) the
// spinner can't start; the action must still run. Failing at once
// with "could not open TTY" without running the ping would make `chemOrc -q on`
// report a timeout for an instance that had come up.
func TestRunWithSpinnerRunsActionWithoutTerminal(t *testing.T) {
	orig := stdioIsTerminal
	t.Cleanup(func() { stdioIsTerminal = orig })
	stdioIsTerminal = func() bool { return false }

	ran := false
	err := runWithSpinner(" Pinging instance called x.", func(context.Context) error {
		ran = true
		return nil
	}, t.Context())
	if err != nil || !ran {
		t.Fatalf("action ran=%v err=%v, want it run without error", ran, err)
	}
}

// TestMain keeps the package's log out of the package folder. root.go's init
// opens the log in the working directory's logs/ folder, which for a test run
// is cli/, before any test sets up a temp dir. So the logger is re-opened
// inside a temp dir, the folder init made is removed, and after the run it
// fails if any log file turned up in cli/logs again.
func TestMain(m *testing.M) {
	pkgDir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "TestMain:", err)
		os.Exit(1)
	}
	logDir, err := os.MkdirTemp("", "chemorc-cli-log")
	if err != nil {
		fmt.Fprintln(os.Stderr, "TestMain:", err)
		os.Exit(1)
	}
	strayLogs := filepath.Join(pkgDir, core.LogFolder)
	_ = os.Chdir(logDir)
	core.InitLog()
	_ = os.Chdir(pkgDir)
	_ = os.RemoveAll(strayLogs)

	code := m.Run()

	if entries, _ := os.ReadDir(strayLogs); len(entries) > 0 {
		fmt.Fprintf(os.Stderr, "FAIL: the cli tests left log files in %s: %d entries\n", strayLogs, len(entries))
		for _, e := range entries {
			fmt.Fprintln(os.Stderr, "  ", e.Name())
		}
		_ = os.RemoveAll(strayLogs)
		code = 1
	}
	_ = os.RemoveAll(logDir)
	os.Exit(code)
}

// The root usage line must carry the program name: rootCmd is built before
// init() captures os.Args[0], so init() has to set Use afterwards.
func TestRootUseHasProgramName(t *testing.T) {
	if rootCmd.Use == "" || rootCmd.Use != os.Args[0] {
		t.Fatalf("rootCmd.Use = %q, want the program name %q", rootCmd.Use, os.Args[0])
	}
}

// A cancelled prompt (Ctrl-C, Esc) ends the command with "Cancelled." and
// nothing else: no failure line with an op reference, no warn-log entry; the
// exit code stays non-zero.
func TestCancelEndsQuietly(t *testing.T) {
	for name, run := range map[string]func() error{
		"prompt":                     func() error { checkPromptErr(prompt.ErrUserAborted, "selection"); return nil },
		"download":                   func() error { return toError("could not get it: %w", core.ErrPullCancelled) },
		"download deep in an action": func() error { core.StopCancelled(core.ErrPullCancelled); return nil },
	} {
		t.Run(name, func(t *testing.T) { cancelEndsQuietly(t, run) })
	}
}

func cancelEndsQuietly(t *testing.T, run func() error) {
	teardown := testSetup(t)
	defer teardown()
	planted := &cobra.Command{Use: "plantedcancel", Hidden: true, RunE: func(*cobra.Command, []string) error { return run() }}
	rootCmd.AddCommand(planted)
	defer rootCmd.RemoveCommand(planted)
	var err error
	output := captureOutput(func() {
		rootCmd.SetArgs([]string{"plantedcancel"})
		err = Execute()
	})
	if !errors.Is(err, errUserCancelled) {
		t.Errorf("Execute returned %v, want the cancel sentinel", err)
	}
	if code := ExitCode(fmt.Errorf("the restore: %w", &core.InterruptedError{Signal: syscall.SIGTERM})); code != 143 {
		t.Errorf("an interrupted operation ends with %d, want 143", code)
	}
	if code := ExitCode(err); code != 130 || ExitCode(nil) != 0 || ExitCode(errors.New("x")) != 1 {
		t.Errorf("the exit code is %d, want 130 as after Ctrl-C", code)
	}
	if !strings.Contains(output, "Cancelled.") {
		t.Errorf("no \"Cancelled.\" in the output: %q", output)
	}
	for _, bad := range []string{"failed", "reference", "Cannot proceed"} {
		if strings.Contains(output, bad) {
			t.Errorf("the output of a cancel mentions %q: %q", bad, output)
		}
	}
}
