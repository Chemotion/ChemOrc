package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

func telemetryStateKey(name string) string {
	return core.JoinKey(core.StateWord, core.TelemetryWord, name)
}

// telemetryAsking prepares a run that is asked the consent question: a
// terminal, an unanswered question, and a prompter that counts and answers.
func telemetryAsking(t *testing.T, answer bool) (asked *int) {
	t.Helper()
	pretendTerminal(t)
	// consent is only asked for when there is somewhere to send to
	t.Setenv(core.TelemetryURLEnv, "https://telemetry.example.org")
	t.Cleanup(engine.SetTelemetryReceiverAnswersForTest(true))
	core.Conf.Set(telemetryStateKey("asked_version"), "")
	n := 0
	prompter = stubPrompter{confirmFn: func() bool { n++; return answer }}
	return &n
}

// The daily job runs a real, runnable command with flags it accepts (a
// sibling of TestScheduledBackupJobsResolve).
func TestScheduledTelemetryJobResolves(t *testing.T) {
	args := engine.ScheduledTelemetryArgs()
	var path []string
	i := 0
	for ; i < len(args) && !strings.HasPrefix(args[i], "-"); i++ {
		path = append(path, args[i])
	}
	cmd := findCommand(t, strings.Join(path, " "))
	if cmd == nil || !cmd.Runnable() {
		t.Fatalf("the telemetry job runs %q, which is not a runnable command", strings.Join(path, " "))
	}
	for _, arg := range args[i:] {
		if strings.HasPrefix(arg, "-") && !flagDefined(cmd, arg) {
			t.Errorf("%q doesn't accept %s", cmd.CommandPath(), arg)
		}
	}
	if !cmd.Hidden {
		t.Error("send must be hidden")
	}
}

// send is in no menu, and the system menu stays within its limit.
func TestTelemetrySendIsInNoMenu(t *testing.T) {
	telemetry := findCommand(t, "system telemetry")
	if telemetry == nil {
		t.Fatal("no system telemetry")
	}
	for _, name := range []string{"status", "preview", "enable", "disable"} {
		if c := findCommand(t, "system telemetry "+name); c == nil || !c.Runnable() || c.Hidden {
			t.Errorf("system telemetry %s is missing or hidden", name)
		}
	}
	if n := len(subcommandsOf(findCommand(t, "system"))); n > 7 {
		t.Errorf("the system menu has %d items", n)
	}
}

func TestTelemetryConsentFirstRunDefaultsNo(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked := telemetryAsking(t, false)

	out, _ := runCapture("system", "instances")
	if *asked != 1 {
		t.Fatalf("asked %d times, want 1\n%s", *asked, out)
	}
	if engine.TelemetryEnabled() {
		t.Error("a no enabled telemetry")
	}
	if got := core.Conf.GetString(telemetryStateKey("asked_version")); got != core.VersionCLI {
		t.Errorf("asked_version = %q after a no", got)
	}
	// not asked again at the same version
	_ = runCLI(t, "system", "instances")
	if *asked != 1 {
		t.Errorf("asked again at the same version (%d)", *asked)
	}
	// asked again after an upgrade
	orig := core.VersionCLI
	t.Cleanup(func() { core.VersionCLI = orig })
	core.VersionCLI = "99.0.0"
	_ = runCLI(t, "system", "instances")
	if *asked != 2 {
		t.Errorf("not asked again after an upgrade (%d)", *asked)
	}
}

func TestTelemetryConsentYesEnables(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked := telemetryAsking(t, true)
	_ = runCLI(t, "system", "instances")
	if *asked != 1 || !engine.TelemetryEnabled() || engine.TelemetryInstallID() == "" {
		t.Errorf("asked %d, enabled %v", *asked, engine.TelemetryEnabled())
	}
	// on: never asked again, even after an upgrade
	orig := core.VersionCLI
	t.Cleanup(func() { core.VersionCLI = orig })
	core.VersionCLI = "99.0.0"
	_ = runCLI(t, "system", "instances")
	if *asked != 1 {
		t.Error("asked while telemetry is on")
	}
}

func TestTelemetryConsentNeverAskedWhen(t *testing.T) {
	cases := map[string]func(t *testing.T){
		"quiet": func(t *testing.T) {},
		"air-gapped": func(t *testing.T) {
			core.Conf.Set(core.JoinKey(core.StateWord, "airgap"), true)
		},
		"the dashboard holds the configuration": func(t *testing.T) {
			lock, err := core.AcquireGUILock()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(lock.Unlock)
		},
		"no terminal": func(t *testing.T) {
			stdioIsTerminal = func() bool { return false }
		},
	}
	for name, arrange := range cases {
		t.Run(name, func(t *testing.T) {
			teardown := testSetup(t)
			defer teardown()
			asked := telemetryAsking(t, true)
			arrange(t)
			args := []string{"system", "instances"}
			if name == "quiet" {
				args = append([]string{"-q"}, args...)
			}
			_ = runCLI(t, args...)
			if *asked != 0 || engine.TelemetryEnabled() {
				t.Errorf("asked %d times, enabled %v", *asked, engine.TelemetryEnabled())
			}
			if name == "the dashboard holds the configuration" {
				// next time (the lock is gone) it asks
				core.ReleaseConfigLock()
			}
		})
	}
}

func TestTelemetryConsentAskedAfterDashboardEnds(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	asked := telemetryAsking(t, false)
	lock, err := core.AcquireGUILock()
	if err != nil {
		t.Fatal(err)
	}
	_ = runCLI(t, "system", "instances")
	lock.Unlock()
	if *asked != 0 {
		t.Fatal("asked under the dashboard's lock")
	}
	_ = runCLI(t, "system", "instances")
	if *asked != 1 {
		t.Errorf("not asked next time (%d)", *asked)
	}
}

func TestTelemetryCommandsQuiet(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	prompter = stubPrompter{confirmFn: func() bool { t.Error("prompted"); return true }}

	// The logger's quiet is fixed at start from os.Args, so a test run still
	// prints the welcome lines; what must be absent is the command's own text.
	for _, sub := range []string{"status", "preview"} {
		out, err := runCapture("-q", "system", "telemetry", sub)
		if err != nil {
			t.Errorf("%s: %v", sub, err)
		}
		for _, text := range []string{"Telemetry is", "install_id", core.TelemetrySignatureHeader, "Privacy"} {
			if strings.Contains(out, text) {
				t.Errorf("quiet %s printed %q:\n%s", sub, text, out)
			}
		}
	}
	// enable is allowed as an explicit command in quiet mode; so is disable
	if _, err := runCapture("-q", "system", "telemetry", "enable"); err != nil || !engine.TelemetryEnabled() {
		t.Errorf("quiet enable: %v, enabled %v", err, engine.TelemetryEnabled())
	}
	if _, err := runCapture("-q", "system", "telemetry", "disable"); err != nil || engine.TelemetryEnabled() {
		t.Errorf("quiet disable: %v, enabled %v", err, engine.TelemetryEnabled())
	}
}

func TestTelemetryStatusAndPreviewOutput(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	out, _ := runCapture("system", "telemetry", "status")
	if !strings.Contains(out, "Telemetry is off") {
		t.Errorf("status when off:\n%s", out)
	}
	out, _ = runCapture("system", "telemetry", "preview")
	for _, want := range []string{`"install_id"`, `"instances"`, `"public_key": "` + core.TelemetryPreviewRedacted + `"`, core.TelemetryPreviewNote, "nothing is sent"} {
		if !strings.Contains(out, want) {
			t.Errorf("preview lacks %q:\n%s", want, out)
		}
	}
	for _, gone := range []string{"X-Telemetry", core.TelemetrySignatureHeader} {
		if strings.Contains(out, gone) {
			t.Errorf("preview still shows %q:\n%s", gone, out)
		}
	}
	_ = runCLI(t, "system", "telemetry", "enable")
	out, _ = runCapture("system", "telemetry", "status")
	if !strings.Contains(out, "Telemetry is on") || !strings.Contains(out, engine.TelemetryInstallID()) {
		t.Errorf("status when on:\n%s", out)
	}
}

func TestTelemetrySendIsSilentWhenOffOrWithoutEndpoint(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	t.Setenv(core.TelemetryURLEnv, "")
	if err := runCLI(t, "-q", "system", "telemetry", "send"); err != nil {
		t.Errorf("send while off: %v", err)
	}
	_ = runCLI(t, "-q", "system", "telemetry", "enable")
	if err := runCLI(t, "-q", "system", "telemetry", "send"); err != nil {
		t.Errorf("send without an endpoint: %v", err)
	}
	if core.Conf.GetString(telemetryStateKey("last_sent")) != "" {
		t.Error("last_sent set although nothing was sent")
	}
}

func TestTelemetryFailureNoticeOnce(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	if err := engine.EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(telemetryStateKey("failures"), core.TelemetryFailureNotice)
	_ = core.WriteConfig(false)
	notice := "could not be delivered"
	out, _ := runCapture("system", "instances")
	if !strings.Contains(out, notice) {
		t.Fatalf("no notice after %d failures:\n%s", core.TelemetryFailureNotice, out)
	}
	out, _ = runCapture("system", "instances")
	if strings.Contains(out, notice) {
		t.Error("the notice is repeated at the next command")
	}
	core.Conf.Set(telemetryStateKey("failures"), core.TelemetryFailureNotice)
	_ = core.WriteConfig(false)
	// quiet says nothing, so the count stays for the next interactive command
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true) // as -q does (a bound flag can't win over an earlier write here)
	_, _ = runCapture("system", "instances")
	if got := core.Conf.GetInt(telemetryStateKey("failures")); got != core.TelemetryFailureNotice {
		t.Errorf("a quiet run took the notice (failures = %d)", got)
	}
}

// runCapture runs the CLI and returns what it printed.
func runCapture(args ...string) (out string, err error) {
	out = captureOutput(func() {
		rootCmd.SetArgs(args)
		err = Execute()
	})
	return out, err
}

// The consent question and the command's help name the address, which is
// more than a count, so the admin agrees to it knowingly.
func TestTelemetryConsentAndHelpNameTheAddress(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	_ = telemetryAsking(t, false)
	out, _ := runCapture("system", "instances")
	if !strings.Contains(out, "each instance's address") {
		t.Errorf("the consent text does not name the address:\n%s", out)
	}
	if !strings.Contains(findCommand(t, "system telemetry").Long, "each instance's address") {
		t.Error("the telemetry help does not name the address")
	}
}
