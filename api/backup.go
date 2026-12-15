package api

import (
	"fmt"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/gomarten/marten"
)

func handleGetBackups(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	t := c.Request.URL.Query().Get("type")
	if t == "archive" {
		backups, err := backup.ResticSnapshots(name)
		if err != nil {
			return c.ServerError(err.Error())
		}
		return c.OK(backups)
	}
	if t == "restorable" {
		// The snapshots a rollback can restore (both a dump and a data
		// archive), newest first — the first is the CLI's default.
		snapshots, err := backup.RestorableSnapshots(name)
		if err != nil {
			return c.ServerError(err.Error())
		}
		if snapshots == nil {
			snapshots = []backup.SnapshotInfo{}
		}
		return c.OK(snapshots)
	}
	snapshots, err := backup.GetSnapshotsInfo(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(snapshots)
}

func handlePruneBackups(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	t := c.Request.URL.Query().Get("type")
	if t == "archive" {
		err := backup.ResticPrune(name)
		if err != nil {
			return c.ServerError(err.Error())
		}
		return c.OK(marten.M{
			"message": "Successfully pruned old restic archive snapshots.",
		})
	}
	count, err := backup.PruneSnapshots(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{
		"message":      fmt.Sprintf("Successfully deleted %d old snapshot files.", count),
		"deletedCount": count,
	})
}

// handleGetBackupVerifications answers the recorded results of the last
// `instance backup verify`, by key: "snapshot:<stamp>" for a set,
// "archive" for the archive.
func handleGetBackupVerifications(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(backup.VerifyRecords(name))
}

// handleVerifyBackup reads a backup through without restoring it
// ({"target": a snapshot stamp or an archive ID; empty: the newest set}) and
// answers the result, which is also recorded beside the backups. A backup
// found damaged is a 200 with "ok": false.
func handleVerifyBackup(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req struct {
		Target string `json:"target"`
	}
	if err := bindOptional(c, &req); err != nil {
		return c.BadRequest("invalid request body: " + err.Error())
	}
	res, err := backup.VerifyBackup(name, req.Target)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(res)
}

// scheduleAnswer is a backup schedule with the periodicity table of
// core.SchedulePeriods beside it (job, then period, to cron expression),
// so the dashboard names and matches periods as the CLI does. The schedule's
// own fields keep their place.
type scheduleAnswer struct {
	backup.BackupSchedule
	Periods map[string]map[string]string `json:"periods"`
}

func handleGetBackupSchedule(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	schedule, err := backup.GetBackupSchedule(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(scheduleAnswer{schedule, core.SchedulePeriods})
}

func handleSetBackupSchedule(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req backup.BackupSchedule
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if why := scheduleRefusal(req); why != "" {
		return c.BadRequest(why)
	}
	if err := backup.SetBackupSchedule(name, req); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success"})
}

// handleGetBackupRetention answers what a prune of the instance keeps, with
// the defaults beside it for the dashboard's reset.
func handleGetBackupRetention(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(marten.M{
		"retention":       backup.RetentionOf(name),
		"defaults":        backup.DefaultRetention(),
		"weeklyUntilDays": core.RetentionWeeklyUntilDays,
	})
}

// handleSetBackupRetention sets what a prune of the instance keeps: all four
// numbers ({keepDays, keepWeekly, keepMonthly}); one out of
// range is refused with 400 and nothing is changed.
func handleSetBackupRetention(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	var req backup.Retention
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := req.Validate(); err != nil {
		return c.BadRequest(err.Error())
	}
	if err := backup.SetRetention(name, req); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success", "retention": backup.RetentionOf(name)})
}

func handleGetAllInstancesSchedule(c *marten.Ctx) error {
	schedule, err := backup.GetAllInstancesSchedule()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(scheduleAnswer{schedule, core.SchedulePeriods})
}

func handleSetAllInstancesSchedule(c *marten.Ctx) error {
	var req backup.BackupSchedule
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	if why := scheduleRefusal(req); why != "" {
		return c.BadRequest(why)
	}
	if err := backup.SetAllInstancesSchedule(req); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success"})
}

// handleRunAllInstances runs a backup job for every instance but retired
// ones ({"job": "snapshot"|"archive"|"prune-snapshot"|"prune-archive"}), on
// after a failure, and answers with what was done and what failed.
func handleRunAllInstances(c *marten.Ctx) error {
	var req struct {
		Job string `json:"job"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	run := map[string]func(string) error{
		"snapshot":       func(n string) error { return backup.InstanceSnapshot(n, core.PortionFull) },
		"archive":        backup.ResticBackup,
		"prune-snapshot": func(n string) error { _, err := backup.PruneSnapshots(n); return err },
		"prune-archive":  backup.ResticPrune,
	}[req.Job]
	if run == nil {
		return c.BadRequest("job must be one of: snapshot, archive, prune-snapshot, prune-archive")
	}
	done, failed := []string{}, map[string]string{}
	var names []string
	for _, n := range core.AllInstances() {
		if !core.IsRetired(n) && (req.Job == "prune-snapshot" || core.InstanceStatus(n) != core.StatusCreated) {
			names = append(names, n)
		}
	}
	doing := map[string]string{"snapshot": "Snapshot of", "archive": "Archive of", "prune-snapshot": "Deleting old snapshots of", "prune-archive": "Deleting old archives of"}[req.Job]
	defer core.ProgressCount(doing, len(names)+1, len(names), "")
	for i, n := range names {
		core.ProgressCount(doing, i+1, len(names), n)
		if err := run(n); err != nil {
			failed[n] = err.Error()
			continue
		}
		done = append(done, n)
	}
	core.ZLog.Info().Str("job", req.Job).Str("instance", core.AllInstancesLabel).Strs("done", done).Int("failed", len(failed)).
		Msgf("The %s of %s: %d done, %d failed", req.Job, core.AllInstancesLabel, len(done), len(failed))
	return c.OK(marten.M{"done": done, "failed": failed})
}
