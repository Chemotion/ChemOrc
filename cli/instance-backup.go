package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// backupsCmd is the menu of `instance backup`.
var backupsCmd = &cobra.Command{
	Use:         "backup",
	Annotations: traits(readOnly, belowMinimum),
	Short:       "List, create, schedule, prune and restore the backups of an instance",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"list", "list - the snapshots and archives, which ones a prune would remove, and whether they read back intact (see instance check backups)"},
			[2]string{"snapshot", "snapshot - file-based backup of the database and the data"},
			[2]string{"archive", "archive - incremental restic archive (kept in the folder, or elsewhere: instance settings backups archives)"},
			[2]string{"schedule", "schedule - backups and prunes on a timetable, and what a prune keeps"},
			[2]string{"prune", "prune - delete the backups past their retention"},
			[2]string{"restore", "restore - put a backup back into the instance"},
			[2]string{"encryption", "encryption - encrypt the snapshots (off by default), export the key"},
		), "Choose a backup operation:")
	},
}

// listArchives prints the instance's restic archives with their KEEP/PRUNE
// marks and returns how many a prune would delete. It deletes nothing.
func listArchives(instanceName string) (int, error) {
	snapshots, err := backup.ResticSnapshots(instanceName)
	if err != nil {
		return 0, toError("failed to retrieve restic archives for instance %s: %w", instanceName, err)
	}
	if len(snapshots) == 0 {
		core.ZBoth.Info().Msgf("No restic archives found for instance %s.", instanceName)
		return 0, nil
	}
	where := ""
	if p, err := backup.PlaceOf(instanceName, core.BackupKindArchive); err == nil && p.Location != "" {
		where = " at " + core.RedactSecrets(p.Location)
	}
	core.ZBoth.Info().Msgf("Existing restic archives in instance %s%s:", instanceName, where)
	core.ZBoth.Info().Msg(backup.ArchivePasswordNotice(instanceName, false))
	if r := backup.ArchiveVerifyResult(instanceName); r != nil {
		core.ZBoth.Info().Msgf("  The archive was last checked %s.", strings.TrimSpace(verifiedNote(r)[2:]))
	}
	if err := backup.MarkArchivesWhere(instanceName, snapshots); err != nil {
		whereNotChecked(err)
	}
	pruneCount := 0
	for _, s := range snapshots {
		statusStr := "KEEP"
		if !s.Keep {
			statusStr = "PRUNE"
			pruneCount++
		}
		core.ZBoth.Info().Msgf("  - ID: %s, Time: %s, Host: %s: %s (%s)%s", s.ID, s.Time.Format("2006-01-02 15:04:05"), s.Hostname, statusStr, s.Reason, whereNote(s.Where, false))
	}
	return pruneCount, nil
}

// whereNotChecked says, in one line, that a list could not tell where each
// backup is: the remote place did not answer in time, or failed.
func whereNotChecked(err error) {
	if errors.Is(err, backup.ErrPlaceNotReadDryRun) {
		core.ZBoth.Info().Msg("  [DRY-RUN] The remote place is not read, so where each backup is was not checked.")
		return
	}
	var slow backup.WhereTimeoutError
	if errors.As(err, &slow) {
		core.ZBoth.Warn().Msgf("  %v; where each backup is was not checked.", slow)
		return
	}
	core.ZBoth.Warn().Msgf("  The remote place could not be read, so where each backup is was not checked: %v", err)
}

// whereNote words where a listed backup is (core.BackupWhere*), with a
// leading ", ": only where that tells something, as when its kind has a
// remote place. there: the listing is of a remote place.
func whereNote(where string, there bool) string {
	switch where {
	case core.BackupWhereBoth:
		return ", here and there"
	case core.BackupWhereUnsent:
		return ", NOT YET SENT to the remote place"
	case core.BackupWhereThere:
		if there {
			return ", there only"
		}
	}
	return ""
}

// listSnapshots prints the instance's snapshots with their KEEP/PRUNE marks
// and returns how many a prune would delete. It deletes nothing.
func listSnapshots(instanceName string) (int, error) {
	snapshots, err := backup.GetSnapshotsInfo(instanceName)
	if err != nil {
		return 0, toError("failed to retrieve snapshots for instance %s: %w", instanceName, err)
	}
	if len(snapshots) == 0 {
		core.ZBoth.Info().Msgf("No snapshots found in instance %s.", instanceName)
		return 0, nil
	}
	pruneCount := 0
	encrypted := false
	core.ZBoth.Info().Msgf("Existing snapshots in instance %s:", instanceName)
	if err := backup.MarkSnapshotsWhere(instanceName, snapshots); err != nil {
		whereNotChecked(err)
	}
	for _, b := range snapshots {
		statusStr := "KEEP"
		if !b.Keep {
			statusStr = "PRUNE"
			pruneCount++
		}
		line := toSprintf("  - %s: %s (%s)", b.TimestampStr, statusStr, b.Reason)
		line += verifiedNote(b.Verified) + whereNote(b.Where, false)
		if b.Encrypted {
			encrypted = true
			key := b.KeyID
			if key == "" {
				key = "unknown"
			}
			line += ", encrypted, key " + key
			if !b.KeyPresent {
				line += " (NOT in " + core.CredentialsFilename + ")"
			}
		}
		core.ZBoth.Info().Msg(line)
	}
	if encrypted {
		core.ZBoth.Warn().Msg(core.BackupKeyLossWarning)
	}
	if unsent := backup.UnsentStamps(snapshots); len(unsent) > 0 {
		core.ZBoth.Warn().Msg(backup.UnsentWarning(instanceName, unsent))
	}
	return pruneCount, nil
}

// verifiedNote words the last verification of a backup for the listing, with
// a leading ", "; empty when it never was verified.
func verifiedNote(r *backup.VerifyResult) string {
	switch {
	case r == nil:
		return ""
	case r.OK:
		return ", verified intact " + r.Time.Format("2006-01-02 15:04")
	default:
		return ", verification FAILED " + r.Time.Format("2006-01-02 15:04") + ": " + r.Reason
	}
}

// backupsVerifyCmd reads a backup through without restoring it. It lives
// under `instance check` (the instance backup menu holds at most 7 items,
// and verifying is a look, not a change): list shows what is there, check
// backups says whether it reads back.
var backupsVerifyCmd = &cobra.Command{
	Use: "backups [<stamp> | <archive id>]",
	// the result of the check is kept next to the backups
	Annotations: traits(readOnly, belowMinimum),
	Short:       "Read a snapshot set or the archive through without restoring it, and record whether it is intact",
	Long: "Reads a backup to its end without restoring anything: a snapshot set's files are decompressed and checked (an encrypted set is decrypted with its key, nothing plain is written), " +
		"the archive is checked with `restic check` (its structure and index; the data packs are not read back). " +
		"Without an argument the newest snapshot set is verified (the archive, when there is no snapshot). " +
		"The result, with its time, is kept beside the backups: `instance backup list` and the dashboard show it. " +
		"A backup found damaged makes the command fail.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		target := ""
		if len(args) > 0 {
			target = args[0]
		}
		res, err := backup.VerifyBackup(instanceName, target)
		if err != nil {
			return err
		}
		if core.DryRun() {
			return nil
		}
		what := "snapshot " + res.Target
		if res.Kind == core.VerifyKindArchive {
			what = "the archive"
		}
		if !res.OK {
			return toError("%s of %s failed its verification: %s", what, instanceName, res.Reason)
		}
		core.ShowDone("%s of %s read back intact.", "verify %s of %s", what, instanceName)
		return nil
	},
}

// backupsListCmd shows what is there and what a prune would remove; read-only.
var backupsListCmd = &cobra.Command{
	Use:         "list",
	Annotations: traits(readOnly, belowMinimum),
	Short:       "List the snapshots and restic archives of an instance, here or at their remote places, marked KEEP or PRUNE (deletes nothing)",
	Long: "Lists the snapshots and restic archives of an instance, marked KEEP or PRUNE by the retention of their place; it deletes nothing. " +
		"When a kind has a remote place, each backup also says where it is: \"here and there\", or, at the place (--remote), \"there only\". " +
		"A full snapshot set or an archive on this computer that is not at the place yet is marked NOT YET SENT: the next run of its kind sends it. " +
		"A database-only snapshot is never sent.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		typeFlag, err := backupTypeFlag(cmd)
		if err != nil {
			return err
		}
		if core.ToBool(flagVal(cmd, core.RemoteFlag)) {
			return listRemote(instanceName, typeFlag)
		}
		if typeFlag != core.BackupKindArchive {
			if _, err := listSnapshots(instanceName); err != nil {
				return err
			}
			remotePlaceNote(instanceName, core.BackupKindSnapshot)
		}
		if typeFlag != core.BackupKindSnapshot {
			if _, err := listArchives(instanceName); err != nil {
				return err
			}
			remotePlaceNote(instanceName, core.BackupKindArchive)
		}
		return nil
	},
}

// backupsPruneCmd applies the retention rules.
var backupsPruneCmd = &cobra.Command{
	Use:         "prune",
	Annotations: traits(backupJob, belowMinimum),
	Short:       "Apply age-based retention rules to prune older snapshots or restic archives",
	Long: `Apply the retention rules of one place of the backups: delete the snapshots, or forget the
restic archives, on this computer or, with --remote, at the remote place of their kind, that
are past the place's retention. It asks first. Quiet mode can't ask: it prunes only with
--force, and fails without it.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if allInstances(cmd) {
			if err := backup.AllInstancesUpkeepRefusal("a prune"); err != nil {
				return err
			}
		}
		force := core.ToBool(flagVal(cmd, "force"))
		typeFlag, err := backupTypeFlag(cmd)
		if err != nil {
			return err
		}
		remote := core.ToBool(flagVal(cmd, core.RemoteFlag))

		if typeFlag == "" {
			if quietMode() {
				typeFlag = core.BackupKindSnapshot
			} else {
				choice, err := prompter.Select("Choose backups management action:", []string{
					"Prune old snapshots",
					"Prune old restic archives",
				})
				if err != nil {
					return err
				}
				if choice == "Prune old restic archives" {
					typeFlag = core.BackupKindArchive
				} else {
					typeFlag = core.BackupKindSnapshot
				}
			}
		}

		where := ""
		if remote {
			where = " at their remote places"
		}
		if allInstances(cmd) {
			// one question for all of them; each instance's list is shown
			if !force {
				sure, err := confirmAction(toSprintf("Prune the %ss past their retention in every instance%s?", typeFlag, where), false, "pass --force to prune without asking")
				if err != nil {
					return err
				}
				if !sure {
					core.ZBoth.Info().Msg("Cleanup aborted.")
					return nil
				}
			}
			return forEachInstance("prune of the "+typeFlag+"s"+where, func(givenName string) error {
				if !remote {
					return pruneInstance(givenName, typeFlag, true)
				}
				err := pruneRemote(givenName, typeFlag, true)
				if errors.Is(err, backup.ErrNoRemotePlace) {
					core.ZBoth.Info().Msgf("Skipping %s: its %ss have no remote place.", givenName, typeFlag)
					return nil
				}
				return err
			})
		}
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		if remote {
			return pruneRemote(instanceName, typeFlag, force)
		}
		return pruneInstance(instanceName, typeFlag, force)
	},
}

// pruneInstance prunes the snapshots or archives (typeFlag) of one instance
// past their retention, asking first unless force.
func pruneInstance(instanceName, typeFlag string, force bool) error {
	if typeFlag == core.BackupKindArchive {
		if !backup.KeptLocally(instanceName, core.BackupKindArchive) {
			core.ZBoth.Info().Msgf("The archives of %s are kept only at their remote place; prune them there with --%s.", instanceName, core.RemoteFlag)
			return nil
		}
		pruneCount, err := listArchives(instanceName)
		if err != nil {
			return err
		}
		if pruneCount == 0 {
			core.ZBoth.Info().Msg("All existing restic archives are within the retention limit. Nothing to prune.")
			return nil
		}
		confirm := force
		if !confirm {
			if confirm, err = confirmAction(fmt.Sprintf("Are you sure you want to prune older restic archives (forgetting %d archives past the retention)?", pruneCount), false, "pass --force to prune without asking"); err != nil {
				return err
			}
		}
		if !confirm {
			core.ZBoth.Info().Msg("Cleanup aborted.")
			return nil
		}
		unsent, err := backup.ResticPrune(instanceName)
		if err != nil {
			return toError("failed to prune restic archives: %w", err)
		}
		if len(unsent) > 0 {
			core.ZBoth.Warn().Msg(backup.UncopiedArchivesWarning(instanceName, unsent))
		}
		core.ShowDone("Restic archive pruning completed successfully.", "prune the restic archives")
		return nil
	}

	pruneCount, err := listSnapshots(instanceName)
	if err != nil {
		return err
	}
	if pruneCount == 0 {
		core.ZBoth.Info().Msg("All existing snapshots are within the retention limit (or there are none). Nothing to prune.")
		return nil
	}
	confirm := force
	if !confirm {
		if confirm, err = confirmAction(toSprintf("Are you sure you want to delete these %d older snapshots?", pruneCount), false, "pass --force to prune without asking"); err != nil {
			return err
		}
	}
	if !confirm {
		core.ZBoth.Info().Msg("Cleanup aborted.")
		return nil
	}
	deleted, _, err := backup.PruneSnapshots(instanceName)
	if err != nil {
		return toError("failed to prune snapshots: %w", err)
	}
	core.ShowDone("Cleanup successful! Deleted %d old snapshot files.", "delete %d old snapshot files", deleted)
	return nil
}

// onOff is "on" or "off".
func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// verifiedNoteOf is ", each snapshot verified" for the snapshot job of a
// schedule that verifies, else "".
func verifiedNoteOf(job string, sched backup.BackupSchedule) string {
	if job == "snapshot" && sched.SnapshotEnabled && sched.SnapshotVerify {
		return ", each snapshot verified"
	}
	return ""
}

// scheduleLabel names what a schedule is for in the log.
func scheduleLabel(instanceName string, all bool) string {
	if all {
		return core.AllInstancesLabel
	}
	return instanceName
}

// describeJob renders one schedule entry as "daily (0 3 * * *)" or
// "disabled"; key is the job's key in core.SchedulePeriods.
func describeJob(key string, enabled bool, cron string) string {
	if !enabled {
		return "disabled"
	}
	for period, expr := range core.SchedulePeriods[key] {
		if expr == cron {
			return toSprintf("%s (%s)", period, cron)
		}
	}
	return toSprintf("custom (%s)", cron)
}

// applyPeriod updates one job's enabled/cron pair from a periodicity word;
// key is the job's key in core.SchedulePeriods.
func applyPeriod(job, key, period string, enabled *bool, cron *string) error {
	if period == "disabled" {
		*enabled = false
		return nil
	}
	expr, ok := core.SchedulePeriods[key][period]
	if !ok {
		return toError("invalid periodicity %q for %s; use one of: disabled, hourly, daily, weekly, monthly", period, job)
	}
	*enabled = true
	*cron = expr
	return nil
}

// scheduleJob is one job of `instance backup schedule`: its flag (and name
// in the editor), its key in core.SchedulePeriods, and its fields in the
// schedule.
type scheduleJob struct {
	name, key string
	enabled   *bool
	cron      *string
}

// pruneFlag is the flag of the prune of place.
func pruneFlag(place string) string { return "prune-" + place }

// scheduleJobsOf are the jobs of sched that `instance backup schedule`
// shows and sets: the snapshot and archive runs, and the prune of each
// place; the prune of a remote place only when the instance has that place,
// or the prune is on or asked for (an "all instances" schedule shows all).
func scheduleJobsOf(sched *backup.BackupSchedule, instanceName string, all bool, cmd *cobra.Command) []scheduleJob {
	jobs := []scheduleJob{
		{"snapshot", core.ScheduleJobSnapshot, &sched.SnapshotEnabled, &sched.SnapshotCron},
		{"archive", core.ScheduleJobArchive, &sched.ArchiveEnabled, &sched.ArchiveCron},
	}
	var places map[string]backup.KindPlaces
	if !all {
		places, _ = backup.PlacesOf(instanceName)
	}
	for _, place := range core.BackupPlaces {
		j := sched.Prunes.Of(place)
		kind, where := core.PlaceParts(place)
		if !all && where == core.BackupPlaceRemote && places[kind].Remote.Location == "" && !j.Enabled && !flagChanged(cmd, pruneFlag(place)) {
			continue
		}
		jobs = append(jobs, scheduleJob{pruneFlag(place), core.SchedulePruneJobs[place], &j.Enabled, &j.Cron})
	}
	return jobs
}

// backupsScheduleCmd edits an instance's backup policy: when the snapshot,
// archive and prune jobs run (each disabled/hourly/daily/weekly/monthly, as
// in the dashboard), and what a prune keeps (the --keep-* numbers, per
// instance). Flags set what they name; without any, an interactive run
// offers an editor.
var backupsScheduleCmd = &cobra.Command{
	Use:   "schedule",
	Short: "View or set when backups and the prune of each place run, and what a prune keeps",
	Long: "The snapshot and archive runs (--snapshot, --archive) each write to every place their kind is kept: on this computer, at the remote place, or both. " +
		"Each place is pruned by a job of its own (--prune-snapshot-local, --prune-snapshot-remote, --prune-archive-local, --prune-archive-remote), by the place's own retention (--place with the --keep-* flags). " +
		"A prune turned on in the dashboard starts daily for the snapshots and weekly for the archives: a prune of a restic repository rewrites its packs and is heavy.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		// the one schedule of every instance, or that of one instance
		all := allInstances(cmd)
		get, set := backup.GetAllInstancesSchedule, backup.SetAllInstancesSchedule
		instanceName := ""
		var retention backup.Retention
		retentionChanged := false
		place := flagVal(cmd, flagPlace)
		if all {
			for _, f := range append(retentionFields, retentionField{flag: "default-retention"}, retentionField{flag: flagPlace}) {
				if flagChanged(cmd, f.flag) {
					return toError("--%s: the retention is set per instance; give --name instead of --all-instances", f.flag)
				}
			}
		} else {
			var err error
			if instanceName, err = targetInstance(cmd); err != nil {
				return err
			}
			get = func() (backup.BackupSchedule, error) { return backup.GetBackupSchedule(instanceName) }
			set = func(s backup.BackupSchedule) error { return backup.SetBackupSchedule(instanceName, s) }
			if place == "" {
				place = core.PlaceName(core.BackupKindSnapshot, core.BackupPlaceLocal)
			}
			if !slices.Contains(core.BackupPlaces, place) {
				return toError("invalid --%s %q: one of %s", flagPlace, place, strings.Join(core.BackupPlaces, ", "))
			}
			retention = backup.PlaceRetention(instanceName, place)
			if retentionChanged, err = retentionFromFlags(cmd, &retention); err != nil {
				return err
			}
			if retentionChanged { // before the schedule is saved
				if err := retention.Validate(); err != nil {
					return err
				}
			}
		}
		sched, err := get()
		if err != nil {
			return toError("failed to retrieve current backup schedule: %w", err)
		}
		// without a scheduler only the retention can be set (it still applies
		// to the prunes run by hand)
		const noCrontab = "scheduled backups are not supported on this system (no crontab or Task Scheduler)"
		if !sched.Supported && all {
			return toError(noCrontab)
		}

		jobs := scheduleJobsOf(&sched, instanceName, all, cmd)

		changed := false
		for _, job := range jobs {
			if flagChanged(cmd, job.name) {
				if !sched.Supported {
					return toError("--%s: %s", job.name, noCrontab)
				}
				if err := applyPeriod(job.name, job.key, flagVal(cmd, job.name), job.enabled, job.cron); err != nil {
					return err
				}
				changed = true
			}
		}

		if flagChanged(cmd, "verify") {
			if !sched.Supported {
				return toError("--verify: %s", noCrontab)
			}
			sched.SnapshotVerify = core.ToBool(flagVal(cmd, "verify"))
			changed = true
			core.LogDecision(scheduleLabel(instanceName, all), "scheduled snapshot verify").Bool("choice", sched.SnapshotVerify).
				Str("reason", "given with --verify").Msg("Chose whether the scheduled snapshot reads itself through")
		}
		if !sched.SnapshotEnabled && !flagChanged(cmd, "verify") {
			sched.SnapshotVerify = false // goes with the snapshot it reads through
		}
		if sched.SnapshotVerify && !sched.SnapshotEnabled && changed {
			return toError("--verify: the snapshot is not scheduled; give --snapshot too")
		}

		if !changed && !retentionChanged && !quietMode() {
			// interactive editor: pick a job or a retention number, change
			// it, repeat
			for {
				var labels []string
				if sched.Supported {
					for _, job := range jobs {
						labels = append(labels, toSprintf("%s: %s", job.name, describeJob(job.key, *job.enabled, *job.cron)))
					}
					if sched.SnapshotEnabled {
						labels = append(labels, toSprintf("snapshot verify: %s", onOff(sched.SnapshotVerify)))
					}
				}
				if !all {
					labels = append(labels, retentionLabels(retention)...)
				}
				labels = append(labels, "done")
				choice, err := prompter.Select("Backup schedule and retention (choose one to change):", labels)
				if err != nil {
					return err
				}
				if choice == "done" {
					break
				}
				if strings.HasPrefix(choice, "snapshot verify:") {
					sched.SnapshotVerify = !sched.SnapshotVerify
					changed = true
					core.LogDecision(scheduleLabel(instanceName, all), "scheduled snapshot verify").Bool("choice", sched.SnapshotVerify).
						Str("reason", "picked in the editor").Msg("Chose whether the scheduled snapshot reads itself through")
					continue
				}
				for _, job := range jobs {
					if strings.HasPrefix(choice, job.name+":") {
						periods := []string{"disabled", "hourly", "daily", "weekly", "monthly"}
						if all && !core.AllInstancesUpkeep {
							periods = periods[:1] // it can only be turned off
						}
						period, err := prompter.Select(toSprintf("Periodicity for %s:", job.name), periods)
						if err != nil {
							return err
						}
						if err := applyPeriod(job.name, job.key, period, job.enabled, job.cron); err != nil {
							return err
						}
						changed = true
					}
				}
				if !all {
					edited, err := editRetention(choice, &retention)
					if err != nil {
						return err
					}
					retentionChanged = retentionChanged || edited
				}
			}
		}

		if changed {
			if err := set(sched); err != nil {
				return toError("failed to update backup schedule: %w", err)
			}
			core.ShowDone("Backup schedule updated.", "update the backup schedule")
		}
		if retentionChanged {
			if err := backup.SetPlaceRetention(instanceName, place, retention); err != nil {
				return toError("failed to update the backup retention: %w", err)
			}
			core.ShowDone("Backup retention of %s updated.", "update the backup retention of %s", place)
		}
		if sched.Supported {
			for _, job := range jobs {
				core.ZBoth.Info().Msgf("  %s: %s%s", job.name, describeJob(job.key, *job.enabled, *job.cron), verifiedNoteOf(job.name, sched))
			}
		} else {
			core.ZBoth.Info().Msgf("  No schedule: %s; prune by hand with `instance backup prune`.", noCrontab)
		}
		if !all {
			core.ZBoth.Info().Msgf("Backup retention of %s:", instanceName)
			describeRetention(backup.RetentionOf(instanceName))
			describePlaceRetentions(instanceName)
		}
		return nil
	},
}

func init() {
	backupsPruneCmd.Flags().StringP("name", "n", "", "Name of the instance")
	backupsPruneCmd.Flags().Bool("force", false, "Force execution without confirmation prompt")
	backupsPruneCmd.Flags().String("type", "", "The type of backups to manage ('snapshot' or 'archive')")
	backupsListCmd.Flags().StringP("name", "n", "", "Name of the instance")
	backupsListCmd.Flags().String("type", "", "List only this type of backups ('snapshot' or 'archive'; default: both)")
	backupsListCmd.Flags().Bool(core.RemoteFlag, false, "list what is at the remote places of the snapshots and archives (instance settings backups) instead of what is here")
	backupsPruneCmd.Flags().Bool(core.RemoteFlag, false, "prune the remote place of the snapshots or archives by its own retention instead of this computer")
	backupsScheduleCmd.Flags().StringP("name", "n", "", "Name of the instance")
	backupsScheduleCmd.Flags().String("snapshot", "", "snapshot periodicity: disabled|hourly|daily|weekly|monthly")
	backupsScheduleCmd.Flags().Bool("verify", false, "run each scheduled snapshot with --verify, so it reads itself through (--verify=false takes it off); needs a snapshot schedule")
	backupsScheduleCmd.Flags().String("archive", "", "restic archive periodicity: disabled|hourly|daily|weekly|monthly")
	for _, place := range core.BackupPlaces {
		backupsScheduleCmd.Flags().String(pruneFlag(place), "", "periodicity of the prune of the "+placeWords[place]+", by its own retention: disabled|hourly|daily|weekly|monthly")
	}
	backupsScheduleCmd.Flags().String(flagPlace, "", "the place whose retention the --keep-* flags set: "+strings.Join(core.BackupPlaces, ", ")+" (default snapshot-local, the retention every place without its own follows)")
	addRetentionFlags(backupsScheduleCmd)
}
