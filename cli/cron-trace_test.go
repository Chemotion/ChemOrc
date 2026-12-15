package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/rs/zerolog"
	"github.com/spf13/cobra"
)

// A scheduled job leaves one summary line; a failure is remembered and the
// next interactive run says it once; a later success of the job forgets it.
func TestScheduledJobsLeaveATraceAHumanSees(t *testing.T) {
	teardown := testSetup(t)
	defer teardown()
	fail := true
	planted := &cobra.Command{Use: "plantedjob", Hidden: true, RunE: func(*cobra.Command, []string) error {
		if fail {
			return toError("the disk is full")
		}
		return nil
	}}
	quiet := &cobra.Command{Use: "plantedquiet", Hidden: true, RunE: func(*cobra.Command, []string) error { return nil }}
	rootCmd.AddCommand(planted, quiet)
	defer rootCmd.RemoveCommand(planted, quiet)
	origLog := core.ZLog
	defer func() { core.ZLog = origLog }()

	run := func(cron bool, args ...string) (log []map[string]any, console string) {
		t.Helper()
		if cron {
			t.Setenv(core.InvokedByEnv, core.IfaceCron)
		} else {
			t.Setenv(core.InvokedByEnv, "")
		}
		var buf bytes.Buffer
		console = captureOutput(func() {
			core.ZLog = zerolog.New(&buf) // captureOutput rebuilds the loggers
			rootCmd.SetArgs(args)
			_ = Execute()
		})
		for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
			var m map[string]any
			if json.Unmarshal([]byte(line), &m) == nil {
				log = append(log, m)
			}
		}
		return log, console
	}
	summary := func(log []map[string]any) map[string]any {
		for _, line := range log {
			if line["job"] == "plantedjob" && line["result"] != nil {
				return line
			}
		}
		return nil
	}

	log, _ := run(true, "plantedjob")
	line := summary(log)
	if line == nil || line["result"] != "failed" || line["instance"] != "testinst" || line["duration_ms"] == nil || line["ref"] == nil {
		t.Fatalf("cron summary %v", line)
	}
	if got, _ := core.CronFailures(); len(got) != 1 || got[0].Ref != line["ref"] || got[0].Job != "plantedjob" {
		t.Fatalf("failure not remembered: %+v", got)
	}

	// a quiet run prints nothing: the failure waits
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), true)
	if _, console := run(false, "plantedquiet"); strings.Contains(console, "plantedjob") {
		t.Errorf("a quiet run told about the failure: %s", console)
	}
	if got, _ := core.CronFailures(); len(got) != 1 {
		t.Fatalf("a quiet run forgot the failure: %+v", got)
	}
	core.Conf.Set(core.JoinKey(core.StateWord, "quiet"), false)

	_, console := run(false, "plantedquiet")
	if !strings.Contains(console, "The scheduled job `plantedjob` of testinst failed") || !strings.Contains(console, "the disk is full") {
		t.Errorf("the next interactive run did not say it:\n%s", console)
	}
	if got, _ := core.CronFailures(); len(got) != 0 {
		t.Errorf("still remembered after it was shown: %+v", got)
	}
	if _, console = run(false, "plantedquiet"); strings.Contains(console, "plantedjob") {
		t.Errorf("said twice:\n%s", console)
	}

	// failed again, then succeeded: forgotten without being shown
	_, _ = run(true, "plantedjob")
	fail = false
	log, _ = run(true, "plantedjob")
	if line := summary(log); line == nil || line["result"] != "done" {
		t.Errorf("success summary %v", line)
	}
	if got, _ := core.CronFailures(); len(got) != 0 {
		t.Errorf("a success did not forget the failure: %+v", got)
	}
}
