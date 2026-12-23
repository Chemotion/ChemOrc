package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
	"github.com/Chemotion/chemOrc/engine/backup"
)

// `instance backup schedule --verify` makes the scheduled snapshot run with
// --verify (and --verify=false takes it off again); it needs a snapshot job.
func TestBackupScheduleVerifyFlag(t *testing.T) {
	coretest.OfferAllInstancesUpkeep(t)
	teardown := testSetup(t)
	defer teardown()
	crontab := ""
	defer core.SetCrontabMocksForTest(func() (string, error) { return crontab, nil }, func(c string) error { crontab = c; return nil })()

	if cmd := findCommand(t, "instance backup schedule"); cmd == nil || cmd.Flags().Lookup("verify") == nil {
		t.Fatal("instance backup schedule lacks --verify")
	}
	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--"+core.AllInstancesFlag, "--snapshot", "daily", "--verify"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(crontab, "'snapshot' '-q' '--"+core.AllInstancesFlag+"' '--verify'") {
		t.Errorf("the scheduled snapshot lacks --verify:\n%s", crontab)
	}
	if sched, _ := backup.GetAllInstancesSchedule(); !sched.SnapshotVerify {
		t.Error("the schedule doesn't read back as verified")
	}

	// off takes the reading through with it
	for _, args := range [][]string{{"--snapshot", "disabled"}, {"--snapshot", "daily", "--verify"}} {
		if err := runSchedule(t, append([]string{"-q", "instance", "backup", "schedule", "--" + core.AllInstancesFlag}, args...)...); err != nil {
			t.Fatal(args, err)
		}
	}

	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--"+core.AllInstancesFlag, "--verify=false"); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(crontab, "--verify") {
		t.Errorf("verify is off but the crontab has it:\n%s", crontab)
	}

	if err := runSchedule(t, "-q", "instance", "backup", "schedule", "--"+core.AllInstancesFlag, "--snapshot", "disabled", "--verify"); err == nil ||
		!strings.Contains(err.Error(), "snapshot") {
		t.Errorf("--verify without a snapshot schedule: %v", err)
	}
}
