package cli

import (
	"fmt"
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

// backupsCmd is the menu of `instance backup`.
var backupsCmd = &cobra.Command{
	Use:   "backup",
	Short: "List, create, schedule, prune and restore the backups of an instance",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{"list", "list - the snapshots and archives, which ones a prune would remove, and whether they read back intact (see instance check backups)"},
			[2]string{"snapshot", "snapshot - file-based backup of the database and the data"},
			[2]string{"archive", "archive - incremental restic archive (kept in the folder, or elsewhere: instance settings archives)"},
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
	if p, err := backup.ArchivePlaceOf(instanceName); err == nil && p.Location != "" {
		where = " at " + core.RedactSecrets(p.Location)
	}
	core.ZBoth.Info().Msgf("Existing restic archives in instance %s%s:", instanceName, where)
	core.ZBoth.Info().Msg(backup.ArchivePasswordNotice(instanceName, false))
	if r := backup.ArchiveVerifyResult(instanceName); r != nil {
		core.ZBoth.Info().Msgf("  The archive was last checked %s.", strings.TrimSpace(verifiedNote(r)[2:]))
	}
	pruneCount := 0
	for _, s := range snapshots {
		statusStr := "KEEP"
		if !s.Keep {
			statusStr = "PRUNE"
			pruneCount++
		}
		core.ZBoth.Info().Msgf("  - ID: %s, Time: %s, Host: %s: %s (%s)", s.ID, s.Time.Format("2006-01-02 15:04:05"), s.Hostname, statusStr, s.Reason)
	}
	return pruneCount, nil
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
	for _, b := range snapshots {
		statusStr := "KEEP"
		if !b.Keep {
			statusStr = "PRUNE"
			pruneCount++
		}
		line := toSprintf("  - %s: %s (%s)", b.TimestampStr, statusStr, b.Reason)
		line += verifiedNote(b.Verified)
		if b.Encrypted {
			encrypted = true
			key := b.KeyID
			if key == "" {
				key = "unknown"
			}
			line += ", encrypted, key " + key
			if !b.KeyPresent {
				line += " (NOT in " + backup.BackupKeysDir() + ")"
			}
		}
		core.ZBoth.Info().Msg(line)
	}
	if encrypted {
		core.ZBoth.Warn().Msg(core.BackupKeyLossWarning)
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
	Use:   "backups [<stamp> | <archive id>]",
	Short: "Read a snapshot set or the archive through without restoring it, and record whether it is intact",
	Long: "Reads a backup to its end without restoring anything: a snapshot set's files are decompressed and checked (an encrypted set is decrypted with its key, nothing plain is written), " +
		"the archive is checked with `restic check` (its structure and index; the data packs are not read back). " +
		"Without an argument the newest snapshot set is verified (the archive, when there is no snapshot). " +
		"The result, with its time, is kept beside the backups: `instance backup list` and the dashboard show it. " +
		"A backup found damaged makes the command fail.",
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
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
	Use:   "list",
	Short: "List the snapshots and restic archives of an instance, marked KEEP or PRUNE (deletes nothing)",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		typeFlag := flagVal(cmd, "type")
		if typeFlag != "" && typeFlag != "snapshot" && typeFlag != "archive" {
			return toError("invalid --type %q: must be 'snapshot' or 'archive'", typeFlag)
		}
		if typeFlag != "archive" {
			if _, err := listSnapshots(instanceName); err != nil {
				return err
			}
		}
		if typeFlag != "snapshot" {
			if _, err := listArchives(instanceName); err != nil {
				return err
			}
		}
		return nil
	},
}

// backupsPruneCmd applies the retention rules (it was `instance backup list`; the
// schedule has its own subcommand).
var backupsPruneCmd = &cobra.Command{
	Use:   "prune",
	Short: "Apply age-based retention rules to prune older snapshots or restic archives",
	Long: `Apply the instance's retention rules: delete the snapshots, or forget the restic archives,
that are past them. It asks first. Quiet mode can't ask: it prunes only with --force, and
fails without it.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		force := core.ToBool(flagVal(cmd, "force"))
		typeFlag := flagVal(cmd, "type")

		if typeFlag == "" {
			if quietMode() {
				typeFlag = "snapshot"
			} else {
				choice, err := prompter.Select("Choose backups management action:", []string{
					"Prune old snapshots",
					"Prune old restic archives",
				})
				if err != nil {
					return err
				}
				if choice == "Prune old restic archives" {
					typeFlag = "archive"
				} else {
					typeFlag = "snapshot"
				}
			}
		}

		if typeFlag != "snapshot" && typeFlag != "archive" {
			return toError("invalid --type %q: must be 'snapshot' or 'archive'", typeFlag)
		}
		if allInstances(cmd) {
			// one question for all of them; each instance's list is shown
			if !force {
				sure, err := confirmAction(toSprintf("Prune the %ss past their retention in every instance?", typeFlag), false, "pass --force to prune without asking")
				if err != nil {
					return err
				}
				if !sure {
					core.ZBoth.Info().Msg("Cleanup aborted.")
					return nil
				}
			}
			return forEachInstance("prune of the "+typeFlag+"s", func(givenName string) error {
				return pruneInstance(givenName, typeFlag, true)
			})
		}
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		return pruneInstance(instanceName, typeFlag, force)
	},
}

// pruneInstance prunes the snapshots or archives (typeFlag) of one instance
// past their retention, asking first unless force.
func pruneInstance(instanceName, typeFlag string, force bool) error {
	if typeFlag == "archive" {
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
		if err := backup.ResticPrune(instanceName); err != nil {
			return toError("failed to prune restic archives: %w", err)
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
	deleted, err := backup.PruneSnapshots(instanceName)
	if err != nil {
		return toError("failed to prune snapshots: %w", err)
	}
	core.ZBoth.Info().Msgf("Cleanup successful! Deleted %d old snapshot files.", deleted)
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

// describeJob renders one schedule entry as "daily (0 3 * * *)" or "disabled".
func describeJob(job string, enabled bool, cron string) string {
	if !enabled {
		return "disabled"
	}
	for period, expr := range core.SchedulePeriods[job] {
		if expr == cron {
			return toSprintf("%s (%s)", period, cron)
		}
	}
	return toSprintf("custom (%s)", cron)
}

// applyPeriod updates one job's enabled/cron pair from a periodicity word.
func applyPeriod(job, period string, enabled *bool, cron *string) error {
	if period == "disabled" {
		*enabled = false
		return nil
	}
	expr, ok := core.SchedulePeriods[job][period]
	if !ok {
		return toError("invalid periodicity %q for %s; use one of: disabled, hourly, daily, weekly, monthly", period, job)
	}
	*enabled = true
	*cron = expr
	return nil
}

// backupsScheduleCmd edits an instance's backup policy: when the snapshot,
// archive and prune jobs run (each disabled/hourly/daily/weekly/monthly, as
// in the dashboard), and what a prune keeps (the --keep-* numbers, per
// instance). Flags set what they name; without any, an interactive run
// offers an editor.
var backupsScheduleCmd = &cobra.Command{
	Use:   "schedule",
	Short: "View or set when backups and prunes run, and what a prune keeps",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		// the one schedule of every instance, or that of one instance
		all := allInstances(cmd)
		get, set := backup.GetAllInstancesSchedule, backup.SetAllInstancesSchedule
		instanceName := ""
		var retention backup.Retention
		retentionChanged := false
		if all {
			for _, f := range append(retentionFields, retentionField{flag: "default-retention"}) {
				if flagChanged(cmd, f.flag) {
					return toError("--%s: the retention is set per instance; give --name instead of --all-instances", f.flag)
				}
			}
		} else {
			var err error
			if instanceName, err = getTargetInstance(cmd); err != nil {
				return err
			}
			get = func() (backup.BackupSchedule, error) { return backup.GetBackupSchedule(instanceName) }
			set = func(s backup.BackupSchedule) error { return backup.SetBackupSchedule(instanceName, s) }
			retention = backup.RetentionOf(instanceName)
			if retentionChanged, err = retentionFromFlags(cmd, &retention); err != nil {
				return err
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

		jobs := []struct {
			name    string
			enabled *bool
			cron    *string
		}{
			{"snapshot", &sched.SnapshotEnabled, &sched.SnapshotCron},
			{"archive", &sched.ArchiveEnabled, &sched.ArchiveCron},
			{"prune", &sched.PruneEnabled, &sched.PruneCron},
		}

		changed := false
		for _, job := range jobs {
			if flagChanged(cmd, job.name) {
				if !sched.Supported {
					return toError("--%s: %s", job.name, noCrontab)
				}
				if err := applyPeriod(job.name, flagVal(cmd, job.name), job.enabled, job.cron); err != nil {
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
						labels = append(labels, toSprintf("%s: %s", job.name, describeJob(job.name, *job.enabled, *job.cron)))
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
						period, err := prompter.Select(toSprintf("Periodicity for %s:", job.name),
							[]string{"disabled", "hourly", "daily", "weekly", "monthly"})
						if err != nil {
							return err
						}
						if err := applyPeriod(job.name, period, job.enabled, job.cron); err != nil {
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
			if err := backup.SetRetention(instanceName, retention); err != nil {
				return toError("failed to update the backup retention: %w", err)
			}
			core.ShowDone("Backup retention updated.", "update the backup retention")
		}
		if sched.Supported {
			for _, job := range jobs {
				core.ZBoth.Info().Msgf("  %s: %s%s", job.name, describeJob(job.name, *job.enabled, *job.cron), verifiedNoteOf(job.name, sched))
			}
		} else {
			core.ZBoth.Info().Msgf("  No schedule: %s; prune by hand with `instance backup prune`.", noCrontab)
		}
		if !all {
			core.ZBoth.Info().Msgf("Backup retention of %s:", instanceName)
			describeRetention(backup.RetentionOf(instanceName))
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
	backupsScheduleCmd.Flags().StringP("name", "n", "", "Name of the instance")
	backupsScheduleCmd.Flags().String("snapshot", "", "snapshot periodicity: disabled|hourly|daily|weekly|monthly")
	backupsScheduleCmd.Flags().Bool("verify", false, "run each scheduled snapshot with --verify, so it reads itself through (--verify=false takes it off); needs a snapshot schedule")
	backupsScheduleCmd.Flags().String("archive", "", "restic archive periodicity: disabled|hourly|daily|weekly|monthly")
	backupsScheduleCmd.Flags().String("prune", "", "prune periodicity: disabled|hourly|daily|weekly|monthly")
	addRetentionFlags(backupsScheduleCmd)
}
