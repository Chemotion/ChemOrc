package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/core/coretest"
)

// On Windows the telemetry job and the installation's daily check are Task
// Scheduler tasks in the installation's folder, the same jobs as the crontab
// blocks elsewhere; turning them off, or a clean uninstall, removes them.
func TestWorkFolderJobsOnTheTaskScheduler(t *testing.T) {
	telemetryFixture(t) // its crontab stand-in stays unused
	f := coretest.UseFakeSchtasks(t)
	key, _, err := core.NewInstallationKey()
	if err != nil {
		t.Fatal(err)
	}
	if err := core.SetInstallation(key, nil); err != nil {
		t.Fatal(err)
	}
	id := core.InstallationID()
	folder := `\` + core.SchtasksRootFolder + `\` + id + `\`
	if id == "" {
		t.Fatal("the fixture has no installation id")
	}

	if err := SetTelemetrySchedule(true); err != nil {
		t.Fatal(err)
	}
	if err := SetInstallationSchedule(true); err != nil {
		t.Fatal(err)
	}
	owner := telemetryCronOwner(telemetryWorkDir())
	wantNames := []string{folder + core.InstallationCronJob + "." + owner, folder + core.TelemetryCronJob + "." + owner}
	if got := f.Names(); !slices.Equal(got, wantNames) {
		t.Fatalf("tasks = %v, want %v", got, wantNames)
	}
	for _, name := range wantNames {
		if when := f.When(name); !strings.HasSuffix(when, " * * *") || strings.Count(when, "*") != 3 {
			t.Errorf("%s runs %q, want daily", name, when)
		}
	}
	if action := f.Action(wantNames[0]); !strings.Contains(action, `"system" "maintain" "check-installation" "-q"`) {
		t.Errorf("installation action: %s", action)
	}
	if action := f.Action(wantNames[1]); !strings.Contains(action, `"system" "telemetry" "send" "-q"`) || !strings.Contains(action, core.InvokedByEnv+"="+core.IfaceCron) {
		t.Errorf("telemetry action: %s", action)
	}
	if on, err := TelemetryScheduleInstalled(); err != nil || !on {
		t.Errorf("TelemetryScheduleInstalled = %v, %v", on, err)
	}
	if on, err := InstallationScheduleInstalled(); err != nil || !on {
		t.Errorf("InstallationScheduleInstalled = %v, %v", on, err)
	}

	// scheduling again rewrites the same tasks, it adds none
	if err := SetTelemetrySchedule(true); err != nil || len(f.Names()) != 2 {
		t.Errorf("a second SetTelemetrySchedule left %v (%v)", f.Names(), err)
	}

	if err := SetTelemetrySchedule(false); err != nil {
		t.Fatal(err)
	}
	if on, _ := TelemetryScheduleInstalled(); on || len(f.Names()) != 1 {
		t.Errorf("after turning telemetry off: %v", f.Names())
	}

	// a clean uninstall takes whatever else is left in the folder
	if n, err := core.RemoveCronJobsInFolder(core.WorkDir.String()); err != nil || n != 1 || len(f.Names()) != 0 {
		t.Errorf("RemoveCronJobsInFolder = %d, %v; tasks left %v", n, err, f.Names())
	}
}
