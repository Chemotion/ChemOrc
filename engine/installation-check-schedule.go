package engine

import (
	"encoding/hex"

	"github.com/Chemotion/chemOrc/core"
)

// The daily check of the installation key is one more job next to the
// telemetry job (telemetry-schedule.go: same scheduler, same owner).
// It runs the hidden `system maintain check-installation`, which checks the
// copies of the key and heals what it can (CheckInstallation with
// InstallationDaily); it starts no container. A host without a scheduler has
// the check at the start of every run only.

// ScheduledInstallationCheckArgs are the arguments the daily job runs; the
// CLI tests resolve them against the real command tree.
func ScheduledInstallationCheckArgs() []string {
	return []string{"system", "maintain", "check-installation", "-q"}
}

// installationCronExpr is the daily time: InstallationCronHour, and a
// minute from the id, so that installations don't all run at once.
func installationCronExpr() string {
	id, _ := hex.DecodeString(core.InstallationID())
	minute := 0
	if len(id) >= 3 {
		minute = int(id[2]) % 60
	}
	return core.ToSprintf("%d %d * * *", minute, core.InstallationCronHour)
}

// SetInstallationSchedule installs (on) or removes (off) the daily check.
func SetInstallationSchedule(on bool) error {
	return setWorkFolderCronJob(core.InstallationCronJob, installationCronExpr(), ScheduledInstallationCheckArgs(), on)
}

// InstallationScheduleInstalled reports whether this work folder's daily
// check is scheduled.
func InstallationScheduleInstalled() (bool, error) {
	return workFolderCronJobInstalled(core.InstallationCronJob)
}

// EnsureInstallationSchedule installs the daily check when it is missing,
// once the work folder holds an instance: when the first instance is made,
// and at the start of later runs that may write the configuration (a folder
// taken over from chemCLI). A folder someone only explores gets no cron job.
// A failure (no scheduler on this host) is logged and never fails the command.
func EnsureInstallationSchedule() {
	if !core.Sched.Supported() || core.DryRun() || core.InstallationID() == "" || !ConfigWritable() || len(core.AllInstances()) == 0 {
		return
	}
	installed, err := InstallationScheduleInstalled()
	if err == nil && !installed {
		if err = SetInstallationSchedule(true); err == nil {
			core.LogInfo("Added a daily self-check of this installation to your scheduled jobs; `%s system maintain uninstall` removes it.", core.CommandForCLI)
		}
	}
	if err != nil {
		core.LogDebugErr(err, "Could not install the daily check of the installation key")
	}
}
