package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"

	"github.com/Chemotion/chemOrc/core"
)

// The daily telemetry job is one more job type next to the backup jobs in
// schedule.go (same crontab blocks, same quoting). It runs the
// hidden `system telemetry send`, which sends only when this month's report
// has not gone out, so a failed send is tried again tomorrow and a machine
// that was off on the 1st catches up. On Windows the job is a Task Scheduler
// task (core.Sched); the first command of a month also sends there
// (StartTelemetryBackgroundSend), as the task runs only while its user is
// logged on.

// ScheduledTelemetryArgs are the arguments the daily job runs; the CLI tests
// resolve them against the real command tree.
func ScheduledTelemetryArgs() []string {
	return []string{"system", "telemetry", "send", "-q"}
}

// telemetryCronOwner names the job's blocks in the crontab: a short hash of
// this work folder, so that two chemOrc folders on one machine have a job
// each.
func telemetryCronOwner(workDir string) string {
	sum := sha256.Sum256([]byte(workDir))
	return hex.EncodeToString(sum[:4])
}

// telemetryCronExpr is the daily time: an hour in a small window, a minute
// from the install id (or a fixed one while there is no key yet).
func telemetryCronExpr() string {
	id, _ := hex.DecodeString(TelemetryInstallID())
	minute, hour := 0, core.TelemetryCronHourFrom
	if len(id) >= 2 {
		minute = int(id[0]) % 60
		hour = core.TelemetryCronHourFrom + int(id[1])%core.TelemetryCronHourSpan
	}
	return core.ToSprintf("%d %d * * *", minute, hour)
}

func telemetryWorkDir() string {
	workDir, err := filepath.Abs(core.WorkDir.String())
	if err != nil {
		return "."
	}
	return workDir
}

// SetTelemetrySchedule installs (on) or removes (off) the daily job.
func SetTelemetrySchedule(on bool) error {
	return setWorkFolderCronJob(core.TelemetryCronJob, telemetryCronExpr(), ScheduledTelemetryArgs(), on)
}

// TelemetryScheduleInstalled reports whether this work folder's daily job is
// scheduled.
func TelemetryScheduleInstalled() (bool, error) {
	return workFolderCronJobInstalled(core.TelemetryCronJob)
}

// setWorkFolderCronJob installs (on) or removes (off) this work folder's
// job of the type job, which runs chemOrc with args in the work folder at
// expr. A no-op where there is no scheduler.
func setWorkFolderCronJob(job, expr string, args []string, on bool) error {
	if !core.Sched.Supported() {
		return nil
	}
	workDir := telemetryWorkDir()
	var spec *core.ScheduledJob
	if on {
		spec = &core.ScheduledJob{Cron: expr, Dir: workDir, Commands: [][]string{args}}
	}
	return core.Sched.Set(telemetryCronOwner(workDir), job, spec)
}

// workFolderCronJobInstalled reports whether this work folder has its job
// of the type job.
func workFolderCronJobInstalled(job string) (bool, error) {
	if !core.Sched.Supported() {
		return false, nil
	}
	_, found, err := core.Sched.Get(telemetryCronOwner(telemetryWorkDir()), job)
	return found, err
}
