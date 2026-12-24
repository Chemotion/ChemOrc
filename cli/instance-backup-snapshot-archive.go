package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

var snapshotInstanceRootCmd = &cobra.Command{
	Use:         "snapshot",
	Annotations: traits(backupJob, belowMinimum),
	Short:       "Take a full snapshot of an instance of " + core.NameProject + " (database, data, its folder and settings), or with --db-only just its database",
	Long: "Takes a snapshot of the instance into its backup folder. When the snapshots have a remote place (instance settings backups snapshots), " +
		"a full snapshot goes there too: the set taken here is sent, together with every full set here that an earlier run could not send. " +
		"Kept only at the remote place, a set is removed here once it is sent. A database-only snapshot stays here. Nothing is pruned: each place has a prune of its own.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		// Full by default: what a restore needs. --db-only is a quick dump
		// for manual use, not restorable on its own.
		portion := core.PortionFull
		if core.ToBool(flagVal(cmd, "db-only")) {
			portion = core.PortionDB
		}
		snapshot := backup.InstanceSnapshot
		if core.ToBool(flagVal(cmd, "verify")) {
			snapshot = backup.InstanceSnapshotVerified
		}
		if allInstances(cmd) {
			return forEachInstance("snapshot", func(givenName string) error {
				if core.InstanceStatus(givenName) == core.StatusCreated {
					core.ZBoth.Info().Msgf("Skipping %s: it was created but never turned on.", givenName)
					return nil
				}
				return snapshot(givenName, portion)
			})
		}
		status := core.InstanceStatus(core.CurrentInstance)
		if status == core.StatusCreated {
			core.ZBoth.Warn().Err(toError("instance never run")).Msgf("The instance called %s was created but never turned on. Backing up such an instance is not a good idea.", core.CurrentInstance)
			if !quietMode() {
				cont, err := prompter.Confirm("Continue", false)
				if err != nil {
					return err
				}
				if !cont {
					core.ZBoth.Debug().Msgf("Backup operation cancelled.")
					return nil
				}
			}
		}
		// The snapshot stops the database again if it had to start it.
		if err := snapshot(core.CurrentInstance, portion); err != nil {
			return toError("backup failed: %w", err)
		}
		return nil
	},
}

var archiveInstanceRootCmd = &cobra.Command{
	Use:         "archive",
	Annotations: traits(backupJob, belowMinimum),
	Short:       "Create an incremental restic archive of an instance of " + core.NameProject + ": what a full snapshot holds, deduplicated",
	Long: "Makes an archive of the instance. Kept on this computer and at a remote place (instance settings backups archives), it is made here, " +
		"and the archives here that are not at the remote place yet are copied there (restic copy, no second database dump). " +
		"Kept only at the remote place, it is made there directly. Nothing is pruned: each place has a prune of its own.",
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		archive := func(givenName string) error {
			if err := backup.InstanceArchive(givenName); err != nil {
				return err
			}
			core.ShowDone("Incremental restic archive created successfully for instance %s.", "create an incremental restic archive of instance %s", givenName)
			core.ZBoth.Info().Msg(backup.ArchivePasswordNotice(givenName, false))
			return nil
		}
		if allInstances(cmd) {
			return forEachInstance("archive", func(givenName string) error {
				if core.InstanceStatus(givenName) == core.StatusCreated {
					core.ZBoth.Info().Msgf("Skipping %s: it was created but never turned on.", givenName)
					return nil
				}
				return archive(givenName)
			})
		}
		if err := archive(core.CurrentInstance); err != nil {
			return toError("archive failed: %w", err)
		}
		return nil
	},
}

func init() {
	snapshotInstanceRootCmd.Flags().Bool("db-only", false, "snapshot only the database (with its keys): quick, for manual use; it can't be restored on its own")
	snapshotInstanceRootCmd.Flags().Bool("verify", false, "read the new snapshot through at once (as `instance check backups` does); a damaged set makes the command fail")
	addAllInstancesFlag(snapshotInstanceRootCmd, "snapshot")
	addAllInstancesFlag(archiveInstanceRootCmd, "archive")
	addAllInstancesUpkeepFlag(backupsPruneCmd, "prune")
	addAllInstancesUpkeepFlag(backupsScheduleCmd, "set the one schedule that backs up")
}
