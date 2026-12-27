package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/config"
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

// testSetup creates a temporary environment for tests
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
