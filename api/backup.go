package api

import (
	"errors"
	"fmt"
	"slices"
	"strings"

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
	switch t {
	case typeRemoteSnapshot, typeRemoteArchive:
		kind := remoteKind(t)
		if kind == core.BackupKindSnapshot {
			sets, err := backup.RemoteSnapshotsShared(name)
			if err != nil {
				return placeError(c, err)
			}
			return c.OK(sets)
		}
		archives, err := backup.RemoteArchivesShared(name)
		if err != nil {
			return placeError(c, err)
		}
		if archives == nil {
			archives = []backup.ResticSnapshotInfo{}
		}
		return c.OK(archives)
	}
	if t == core.BackupKindArchive {
		backups, err := backup.ResticSnapshots(name)
		if err != nil {
			return placeError(c, err) // kept only at a remote place, that one failed
		}
		if err := backup.MarkArchivesWhereShared(name, backups); err != nil {
			core.LogWarn(err, "Could not tell which archives of %s are at the remote place too", name)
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
	if err := backup.MarkSnapshotsWhereShared(name, snapshots); err != nil {
		core.LogWarn(err, "Could not tell which snapshots of %s are at the remote place too", name)
	}
	return c.OK(snapshots)
}

func handlePruneBackups(c *marten.Ctx) error {
	name := c.Param("name")
	if err := instanceValidate(name); err != nil {
		return c.BadRequest(err.Error())
	}
	t := c.Request.URL.Query().Get("type")
	if t == typeRemoteSnapshot || t == typeRemoteArchive {
		kind := remoteKind(t)
		if err := backup.PruneRemote(name, kind); err != nil {
			return placeError(c, err)
		}
		return c.OK(marten.M{"message": "Deleted the old " + kind + "s at the remote place."})
	}
	if t == core.BackupKindArchive {
		unsent, err := backup.ResticPrune(name)
		if err != nil {
			return c.ServerError(err.Error())
		}
		message, warnings := "Deleted the old archives.", []string{}
		if !backup.KeptLocally(name, core.BackupKindArchive) {
			message = "Nothing was deleted: the archives are kept only at the remote place."
		}
		if len(unsent) > 0 {
			warnings = append(warnings, backup.UncopiedArchivesWarning(name, unsent))
			message += " " + warnings[0]
		}
		return c.OK(marten.M{
			"message":  message,
			"warnings": warnings,
		})
	}
	count, unsent, err := backup.PruneSnapshots(name)
	if err != nil {
		return c.ServerError(err.Error())
	}
	message, warnings := fmt.Sprintf("Successfully deleted %d old snapshot files.", count), []string{}
	if len(unsent) > 0 {
		warnings = append(warnings, backup.UnsentWarning(name, unsent))
		message += " " + warnings[0]
	}
	return c.OK(marten.M{
		"message":      message,
		"deletedCount": count,
		"warnings":     warnings,
	})
}

// handleGetBackupVerifications answers the recorded results of the last
// `instance check backups`, by key: "snapshot:<stamp>" for a set,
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
		return placeError(c, err)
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
	// PruneJobs is the key in Periods of the prune of each place, and
	// PruneDefaults the period a prune starts with when it is turned on.
	PruneJobs     map[string]string `json:"pruneJobs"`
	PruneDefaults map[string]string `json:"pruneDefaults"`
}

// newScheduleAnswer is sched with the tables beside it.
func newScheduleAnswer(sched backup.BackupSchedule) scheduleAnswer {
	return scheduleAnswer{sched, core.SchedulePeriods, core.SchedulePruneJobs, core.SchedulePruneDefaults}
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
	return c.OK(newScheduleAnswer(schedule))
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
		return placeError(c, err)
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
	place, err := queryPlace(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	return c.OK(marten.M{
		"place":           place,
		"retention":       backup.PlaceRetention(name, place),
		"own":             backup.PlaceRetentionOwn(name, place),
		"defaults":        backup.DefaultRetention(),
		"weeklyUntilDays": core.RetentionWeeklyUntilDays,
	})
}

// queryPlace is the place of backups ?place= names (core.BackupPlaces),
// the snapshots on this computer when it is empty: the retention the other
// places follow until they have their own.
func queryPlace(c *marten.Ctx) (string, error) {
	place := c.Request.URL.Query().Get("place")
	if place == "" {
		return core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceLocal), nil
	}
	if !slices.Contains(core.BackupPlaces, place) {
		return "", fmt.Errorf("place must be one of %s", strings.Join(core.BackupPlaces, ", "))
	}
	return place, nil
}

// The ?type= of the listing and prune routes for a remote place.
const (
	typeRemoteSnapshot = "remote-snapshot"
	typeRemoteArchive  = "remote-archive"
)

// remoteKind is the kind of backups of a remote ?type=.
func remoteKind(t string) string {
	return strings.TrimPrefix(t, "remote-")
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
	place, err := queryPlace(c)
	if err != nil {
		return c.BadRequest(err.Error())
	}
	if err := backup.SetPlaceRetention(name, place, req); err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success", "place": place, "retention": backup.PlaceRetention(name, place)})
}

func handleGetAllInstancesSchedule(c *marten.Ctx) error {
	schedule, err := backup.GetAllInstancesSchedule()
	if err != nil {
		return c.ServerError(err.Error())
	}
	return c.OK(newScheduleAnswer(schedule))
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
		if errors.Is(err, backup.ErrAllInstancesUpkeep) {
			return c.BadRequest(err.Error())
		}
		return c.ServerError(err.Error())
	}
	return c.OK(marten.M{"status": "success"})
}

// handleRunAllInstances runs a backup job for every instance but retired
// ones ({"job": "snapshot"|"archive"|"prune-snapshot"|"prune-archive"|
// "prune-snapshot-remote"|"prune-archive-remote"}), on after a failure, and
// answers with what was done and what failed. A prune of the remote places
// passes over the instances without one; the prunes are refused unless they
// are offered (core.AllInstancesUpkeep).
func handleRunAllInstances(c *marten.Ctx) error {
	var req struct {
		Job string `json:"job"`
	}
	if err := c.Bind(&req); err != nil {
		return c.BadRequest(err.Error())
	}
	run := map[string]func(string) error{
		"snapshot":       func(n string) error { return backup.InstanceSnapshot(n, core.PortionFull) },
		"archive":        backup.InstanceArchive,
		"prune-snapshot": func(n string) error { _, _, err := backup.PruneSnapshots(n); return err },
		"prune-archive":  func(n string) error { _, err := backup.ResticPrune(n); return err },
		"prune-snapshot-remote": func(n string) error {
			return backup.PruneRemote(n, core.BackupKindSnapshot)
		},
		"prune-archive-remote": func(n string) error {
			return backup.PruneRemote(n, core.BackupKindArchive)
		},
	}[req.Job]
	if run == nil {
		jobs := "snapshot, archive"
		if core.AllInstancesUpkeep {
			jobs += ", prune-snapshot, prune-archive, prune-snapshot-remote, prune-archive-remote"
		}
		return c.BadRequest("job must be one of: " + jobs)
	}
	if strings.HasPrefix(req.Job, "prune-") {
		if err := backup.AllInstancesUpkeepRefusal("a prune"); err != nil {
			return c.BadRequest(err.Error())
		}
	}
	kind, remotePrune := strings.CutSuffix(strings.TrimPrefix(req.Job, "prune-"), "-remote")
	done, failed := []string{}, map[string]string{}
	var names []string
	for _, n := range core.AllInstances() {
		switch {
		case core.IsRetired(n):
		case remotePrune:
			if p, err := backup.PlaceOf(n, kind); err != nil || p.Location != "" {
				names = append(names, n)
			}
		case req.Job == "prune-snapshot" || core.InstanceStatus(n) != core.StatusCreated:
			names = append(names, n)
		}
	}
	doing := map[string]string{"snapshot": "Snapshot of", "archive": "Archive of", "prune-snapshot": "Deleting old snapshots of", "prune-archive": "Deleting old archives of",
		"prune-snapshot-remote": "Deleting old snapshots at the remote place of", "prune-archive-remote": "Deleting old archives at the remote place of"}[req.Job]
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
