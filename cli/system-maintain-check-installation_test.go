package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
)

// The daily check runs a real, hidden command with flags it accepts (a
// sibling of TestScheduledTelemetryJobResolves).
func TestScheduledInstallationCheckResolves(t *testing.T) {
	args := engine.ScheduledInstallationCheckArgs()
	var path []string
	i := 0
	for ; i < len(args) && !strings.HasPrefix(args[i], "-"); i++ {
		path = append(path, args[i])
	}
	cmd := findCommand(t, strings.Join(path, " "))
	if cmd == nil || !cmd.Runnable() || !cmd.Hidden {
		t.Fatalf("the daily check runs %q, which is not a runnable hidden command", strings.Join(path, " "))
	}
	for _, arg := range args[i:] {
		if strings.HasPrefix(arg, "-") && !flagDefined(cmd, arg) {
			t.Errorf("%q doesn't accept %s", cmd.CommandPath(), arg)
		}
	}
	if !isReadOnly(findCommand(t, strings.Join(path, " "))) {
		t.Error("the daily check must run beside the dashboard")
	}
}

// A run makes the identity key, its copy and the daily check; a damaged
// copy is healed by the next run; the hidden command checks quietly.
func TestRunMakesAndHealsTheInstallationKey(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	cron := ""
	defer core.SetCrontabMocksForTest(
		func() (string, error) { return cron, nil },
		func(c string) error { cron = c; return nil },
	)()

	_ = runCLI(t, "system", "instances")
	id := core.InstallationID()
	if id == "" {
		t.Fatal("the run made no installation key")
	}
	if _, fileID, err := core.ReadInstallationFile(core.InstallationFilePath()); err != nil || fileID != id {
		t.Fatalf("the key's copy: %q, %v", fileID, err)
	}
	if !strings.Contains(cron, "BEGIN CHEMORC "+core.InstallationCronJob) || !strings.Contains(cron, "'check-installation' '-q'") {
		t.Errorf("the daily check was not installed:\n%s", cron)
	}

	if err := os.WriteFile(core.InstallationFilePath(), []byte("key: broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true) // as -q does (see TestTelemetryQuiet*)
	out, err := runCapture("-q", "system", "maintain", "check-installation")
	if err != nil || strings.Contains(out, "installation key") {
		t.Fatalf("quiet check: %v, printed %q", err, out)
	}
	if _, fileID, err := core.ReadInstallationFile(core.InstallationFilePath()); err != nil || fileID != id {
		t.Errorf("the damaged copy was not healed: %q, %v", fileID, err)
	}
}
