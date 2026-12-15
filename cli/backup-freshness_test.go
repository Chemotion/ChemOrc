package cli

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// An instance whose backups are overdue gets one warning line per
// interactive run, beside the cron failure memory; quiet runs and scheduled
// jobs say nothing. `instance check status` shows the ages.
func TestStaleBackupsAreAnnounced(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	planted := &cobra.Command{Use: "plantedfresh", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }}
	rootCmd.AddCommand(planted)
	defer rootCmd.RemoveCommand(planted)

	// testinst was made 30 days ago and never backed up
	compose := core.WorkDir.Join(core.InstancesWord, "testinst-12345", core.ComposeFilename).String()
	if !core.ExistingFile(compose) {
		_ = os.MkdirAll(core.WorkDir.Join(core.InstancesWord, "testinst-12345").String(), 0755)
		if err := os.WriteFile(compose, []byte("services: {}\n"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	made := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(compose, made, made); err != nil {
		t.Fatal(err)
	}
	run := func(cron bool, args ...string) string {
		t.Helper()
		env := ""
		if cron {
			env = core.IfaceCron
		}
		t.Setenv(core.InvokedByEnv, env)
		return captureOutput(func() {
			rootCmd.SetArgs(args)
			_ = Execute()
		})
	}

	console := run(false, "plantedfresh")
	if n := strings.Count(console, "Backups are overdue"); n != 1 || !strings.Contains(console, "testinst: newest backup none yet, none scheduled") {
		t.Errorf("interactive run: %d warnings:\n%s", n, console)
	}
	if console := run(true, "plantedfresh"); strings.Contains(console, "overdue") {
		t.Errorf("a scheduled job warned:\n%s", console)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	if console := run(false, "plantedfresh"); strings.Contains(console, "overdue") {
		t.Errorf("a quiet run warned:\n%s", console)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)

	console = run(false, "instance", "check", "status", "-i", "testinst")
	if !strings.Contains(console, "Backups: newest full snapshot none; newest archive none; overdue after 7 days, no schedule. OVERDUE.") ||
		strings.Count(console, "Backups are overdue") != 1 {
		t.Errorf("status (one warning, the run's; the status line marked):\n%s", console)
	}
}
