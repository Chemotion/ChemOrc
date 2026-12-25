package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

// A flag that would do nothing where it is given is refused, not ignored.
func TestFlagsThatDoNothingAreRefused(t *testing.T) {
	defer testSetup(t)()
	secret := secretFile(t, "x")
	for _, tc := range []struct{ args, want string }{
		{"instance upgrade --prepare --start", "upgrade nothing"},
		{"instance upgrade --pull-only --start", "upgrade nothing"},
		{"instance upgrade --prepare --no-backup", "takes a snapshot"},
		{"instance new from-backup -n x --copy-backups", "--copy-backups goes with --scan"},
		{"instance new from-backup -n x --skip-schedules", "--skip-schedules goes with --scan"},
		{"instance new from-backup -n x --instances a", "--instances goes with --scan"},
		{"instance new from-backup --scan . --storage-logins-file " + secret, "goes with --archive-location"},
		{"instance new from-backup -n x --adopt-installation", "without instances"},
		{"instance settings config set .env --value x", "--value needs --key"},
		{"gui connect server --port 5000", "--local-port"},
		{"system maintain update now", "unknown command"},
		{"system plugins alerts mail --to a@example.org --from b@example.org --host smtp.example.org --password-file " + secret, "give --username too"},
		{"system plugins proxy configure --type nginx --dashboard-port 9000", "--dashboard-port needs --type traefik"},
		{"system plugins proxy configure --type nginx --ssl-email a@example.org", "--ssl-email needs --ssl-type letsencrypt"},
		{"system plugins sign-in shibboleth apache chemorc --elsewhere", "not for chemOrc's own"},
	} {
		_, err := runCapture(append([]string{"-q"}, strings.Fields(tc.args)...)...)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", tc.args, err, tc.want)
		}
		resetCommandFlagsRecursively(rootCmd)
	}
}

// An upgrade that will be refused is refused before the snapshot and the
// stop, and with --prepare and --pull-only too.
func TestUpgradeToAnOlderELNIsRefusedFirst(t *testing.T) {
	defer testSetup(t)()
	dir := core.JoinPath(core.WorkDir, core.InstancesWord, "testinst-12345")
	if err := core.MkdirAllDefault(dir); err != nil {
		t.Fatal(err)
	}
	compose := "services:\n  eln:\n    image: complat/chemotion:eln-4.0.2\n    ports:\n      - \"4000:4000\"\n"
	if err := core.WriteFileDefault(core.JoinPath(dir, core.ComposeFilename), []byte(compose)); err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(t.TempDir(), "older.yml")
	if err := os.WriteFile(older, []byte(strings.ReplaceAll(compose, "4.0.2", "4.0.1")), 0o600); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.InstancesWord, "testinst", "image"), "complat/chemotion:eln-4.0.2")
	origPrompter, origSnapshot, origRunning := prompter, snapshotBeforeUpgrade, testRunningState
	defer func() { prompter, snapshotBeforeUpgrade, testRunningState = origPrompter, origSnapshot, origRunning }()
	prompter = stubPrompter{selectFn: func(options []string) string { return options[0] }, confirmFn: func() bool { return false }}
	snapshotBeforeUpgrade = func(string, string) error {
		t.Error("a snapshot was taken for an upgrade that is refused")
		return nil
	}
	for _, args := range [][]string{{"--quiet=false"}, {"--quiet=false", "--prepare"}, {"--quiet=false", "--pull-only"}, {"-q"}} {
		testRunningState = args[0] != "-q"
		_, err := runCapture(append([]string{"instance", "upgrade", "--use", older}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "never goes back") {
			t.Errorf("%v: %v", args, err)
		}
		resetCommandFlagsRecursively(rootCmd)
	}
}

// A retention that can't be used leaves the schedule as it was.
func TestBadRetentionChangesNoSchedule(t *testing.T) {
	defer testSetup(t)()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--snapshot", "daily", "--keep-days", "-3"); err == nil {
		t.Error("--keep-days -3 was accepted")
	}
	if strings.Contains(crontab, "snapshot") {
		t.Errorf("the schedule was saved all the same:\n%s", crontab)
	}
}

func TestRestoreTypeMustFitTheTarget(t *testing.T) {
	cmd := &cobra.Command{}
	cmd.Flags().String("type", "", "")
	if err := checkRestoreType(cmd, "20261224-100000", true); err != nil {
		t.Errorf("without --type: %v", err)
	}
	_ = cmd.Flags().Set("type", core.BackupKindSnapshot)
	if err := checkRestoreType(cmd, "20261224-100000", false); err != nil {
		t.Errorf("a snapshot as said: %v", err)
	}
	if err := checkRestoreType(cmd, "1a2b", true); err == nil {
		t.Error("an archive was accepted with --type snapshot")
	}
}

func TestRecoveryNamesAnInstanceOnce(t *testing.T) {
	defer testSetup(t)()
	cmd := &cobra.Command{}
	cmd.Flags().String(flagInstances, "", "")
	_ = cmd.Flags().Set(flagInstances, "a, a,a")
	source := engine.RecoverySource{GivenName: "a", Sets: []backup.SnapshotInfo{{TimestampStr: "20261224-100000", Full: true}}}
	if ok, why := source.Recoverable(); !ok {
		t.Fatal(why)
	}
	if chosen, err := chooseRecoverySources(cmd, []engine.RecoverySource{source}); err != nil || len(chosen) != 1 {
		t.Errorf("%d chosen, %v", len(chosen), err)
	}
}

func TestDefaultEditors(t *testing.T) {
	if got := defaultEditors("windows"); len(got) != 1 || got[0][0] != "notepad" {
		t.Errorf("on Windows: %v", got)
	}
	if got := defaultEditors("linux"); got[0][0] != "nano" || got[1][0] != "vi" {
		t.Errorf("on Linux: %v", got)
	}
}

// catchLog collects the lines of the log file while run runs.
func catchLog(t *testing.T, run func()) string {
	t.Helper()
	var logged bytes.Buffer
	orig, level := core.ZLog, zerolog.GlobalLevel()
	defer func() { core.ZLog = orig; zerolog.SetGlobalLevel(level) }()
	captureOutput(func() {
		zerolog.SetGlobalLevel(zerolog.DebugLevel)
		core.ZLog = zerolog.New(&logged).Level(zerolog.DebugLevel)
		run()
	})
	return logged.String()
}

// The debug log has the questions and the answers, but not who a person is.
func TestPromptsLogNobodysName(t *testing.T) {
	defer testSetup(t)()
	origCommand := lastCommand
	defer func() { lastCommand = origCommand }()
	lastCommand = nil
	text := catchLog(t, func() {
		logQuestion("String prompt with message: %s", "Enter HTTP port:")
		logAnswer("Enter HTTP port:", "8081")
		logAnswer("Where do the alerts go?", "jane@example.org, admins@example.org")
		logAnswer(adminFirstNamePrompt, "Jane")
		logAnswer(alertUserPrompt, "jane")
		lastCommand = userActionCmds[3]
		logQuestion("Binary question: %s", "Do you wish to change the firstname for the user (current value is: Jane)")
		logAnswer("Please enter new value of firstname for the user", "Janet")
	})
	if strings.Contains(strings.ToLower(text), "jane") || strings.Contains(text, "example.org") {
		t.Errorf("the log names a person:\n%s", text)
	}
	if !strings.Contains(text, "Enter HTTP port:") || !strings.Contains(text, "8081") {
		t.Errorf("the log lacks an ordinary answer:\n%s", text)
	}
}

// Who gets the alerts and the test e-mail is shown, never logged.
func TestAlertsAndTestMailLogNoAddress(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	defer testSetup(t)()
	stubMailContainer(t, `{"ok":false,"kind":["Net::SMTPFatalError"],"text":"550 <jane@example.org> is unknown"}`)
	if _, err := runCapture("-q", "system", "plugins", "alerts", "mail", "--to", "jane@example.org", "--from", "orc@example.org", "--host", "smtp.example.org", "--username", "jane", "--password-file", secretFile(t, "MAILfake01")); err != nil {
		t.Fatal(err)
	}
	resetCommandFlagsRecursively(rootCmd)
	if _, err := runConfig(t, "set", ".env", "--key", "SMTP_ADDRESS", "--value", "smtp.example.org"); err != nil {
		t.Fatal(err)
	}
	resetCommandFlagsRecursively(rootCmd)
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	text := catchLog(t, func() {
		if err := alertsStatusCmd.RunE(alertsStatusCmd, nil); err != nil {
			t.Error(err)
		}
		err := engine.SendTestMail("testinst", "jane@example.org", nil)
		if err == nil {
			t.Error("the refused test e-mail gave no error")
		} else {
			logCommandFailure(configTestMailCmd, err)
		}
		showTestMailSent("jane@example.org")
	})
	if strings.Contains(text, "jane") || !strings.Contains(text, "smtp.example.org") || !strings.Contains(text, "is unknown") {
		t.Errorf("log:\n%s", text)
	}
}
