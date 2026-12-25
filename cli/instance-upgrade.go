package cli

import (
	"errors"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/spf13/cobra"
)

// snapshotBeforeUpgrade takes the snapshot an upgrade starts with (a seam
// for tests).
var snapshotBeforeUpgrade = backup.InstanceSnapshot

var upgradeInstanceRootCmd = &cobra.Command{
	Use:         "upgrade",
	Annotations: traits(belowMinimum),
	Args:        cobra.NoArgs,
	Short:       "Upgrade (the selected) instance of " + core.NameCLI,
	RunE: func(cmd *cobra.Command, _ []string) error {
		use := flagVal(cmd, "use")
		check := !flagChanged(cmd, "use")
		pull := core.ToBool(flagVal(cmd, "pull-only"))
		prepare := core.ToBool(flagVal(cmd, "prepare"))
		onlyUpgrade := core.ToBool(flagVal(cmd, "upgrade-only"))
		if n := countTrue(pull, prepare, onlyUpgrade); n > 1 {
			return toError("--pull-only, --prepare and --upgrade-only are alternatives: give at most one")
		}
		noBackup := core.ToBool(flagVal(cmd, "no-backup"))
		if (pull || prepare) && core.ToBool(flagVal(cmd, "start")) {
			return toError("--start starts the upgraded instance, and --pull-only and --prepare upgrade nothing")
		}
		if prepare && noBackup {
			return toError("--prepare takes a snapshot; use --pull-only to download only")
		}
		backup, stop, upgradeOnly := false, false, false
		upgrade := !pull
		switch {
		case prepare:
			// the interactive "preparation": pull and snapshot, upgrade nothing
			pull, backup, upgrade = true, true, false
		case onlyUpgrade:
			// the interactive "upgrade only": the images and the snapshot are
			// there from a preparation
			pull, upgrade, upgradeOnly = false, true, true
		}
		staged := pull || onlyUpgrade
		core.ZLog.Debug().Bool("pull", pull).Bool("backup", backup).Bool("upgrade", upgrade).Bool("upgrade_only", upgradeOnly).Msg("Upgrade stages chosen by flags")
		currentVersion := core.GetELNVersion(core.CurrentInstance)
		if inst, errInst := core.GetInstance(core.CurrentInstance); errInst == nil {
			currentVersion = core.ElnVersionFromImage(inst.Image)
		}
		if !staged && !quietMode() {
			if check {
				u, e := pickComposeToUse(engine.ComposeForUpgrade, currentVersion, "upgrade to")
				if e != nil {
					return e
				}
				use = u
			}
			warnBeforeUpgrade(currentVersion, use)
			now := "download and upgrade now (a snapshot is taken first)"
			if noBackup {
				now = "download and upgrade now (without a snapshot)"
			}
			choice, err := prompter.Select("What do you want to do", []string{now, "prepare: download and take a snapshot, upgrade later", "upgrade now (prepared earlier)", "download only", core.ColoredExit})
			if err != nil {
				return err
			}
			switch choice {
			case now:
				pull, backup, stop, upgrade = true, !noBackup, true, true
			case "prepare: download and take a snapshot, upgrade later":
				pull, backup, stop, upgrade = true, true, false, false
			case "upgrade now (prepared earlier)":
				pull, backup, stop, upgrade = false, false, false, true
				upgradeOnly = true
			case "download only":
				pull, backup, stop, upgrade = true, false, false, false
			case core.ColoredExit:
				return errUserExit
			}
		}
		if quietMode() && upgrade {
			warnBeforeUpgrade(currentVersion, use)
		}
		// before a download, a snapshot or a stop
		if err := engine.CheckUpgradeTarget(core.CurrentInstance, use); err != nil {
			return upgradeError(err)
		}
		if pull {
			if _, err := compose.ParseAndPullCompose(use); err != nil {
				return err
			}
		}
		if backup {
			if err := snapshotBeforeUpgrade(core.CurrentInstance, core.PortionFull); err != nil {
				return toError("backup failed during upgrade preparation: %w", err)
			}
		}
		if stop {
			if err := engine.InstanceStop(core.CurrentInstance); err != nil {
				return err
			}
		}
		if upgrade {
			if status, shutDown := engine.InstanceShutDownStatus(core.CurrentInstance); !shutDown {
				return toError("cannot upgrade an instance that is not properly shut down (it is %s); turn it off first", status)
			}
			// Quiet mode takes the snapshot the interactive "download and upgrade now" takes,
			// once the instance is known to be off (there is no rollback to ELN 3 with chemOrc, so a scripted 3 → 4
			// upgrade must not run without one); --no-backup skips it.
			if quietMode() && !noBackup && !onlyUpgrade {
				if err := snapshotBeforeUpgrade(core.CurrentInstance, core.PortionFull); err != nil {
					return toError("snapshot before the upgrade failed, nothing was upgraded (--no-backup skips the snapshot): %w", err)
				}
			}
			// Pull during the upgrade only if nothing pulled yet: quiet mode
			// goes straight here, while "download and upgrade now" pulled above and
			// "upgrade now (prepared earlier)" means the images are already there.
			if err := engine.InstanceUpgrade(core.CurrentInstance, use, !pull && !upgradeOnly); err != nil {
				return upgradeError(err)
			}
			if err := offerStart(cmd, core.CurrentInstance, startNowQuestion); err != nil {
				return err
			}
			noteStaleImages()
		}
		return nil
	},
}

// upgradeError is what the command returns for an error of the upgrade: one
// that worked and could not be written down is not called failed.
func upgradeError(err error) error {
	if errors.Is(err, engine.ErrUpgradeNotRecorded) {
		return err
	}
	return toError("upgrade failed: %w", err)
}

// countTrue is how many of the flags are set.
func countTrue(flags ...bool) int {
	n := 0
	for _, f := range flags {
		if f {
			n++
		}
	}
	return n
}

// warnBeforeUpgrade shows engine.UpgradeNotice, if any, before the upgrade's
// action menu (or, in quiet mode, before the upgrade runs).
func warnBeforeUpgrade(currentVersion, use string) {
	if notice := engine.UpgradeNotice(currentVersion, engine.ComposeTargetVersion(use)); notice != "" {
		core.ZBoth.Warn().Msg(notice)
	}
}

func init() {
	upgradeInstanceRootCmd.Flags().String("use", core.ComposeEmbedded, composeUseHelp("upgrade to"))
	upgradeInstanceRootCmd.Flags().Bool("pull-only", false, "Pull image for use in upgrade, don't do the upgrade")
	upgradeInstanceRootCmd.Flags().Bool("prepare", false, "Pull the images and take a snapshot, don't do the upgrade (the dashboard's preparation); finish later with --upgrade-only")
	upgradeInstanceRootCmd.Flags().Bool("upgrade-only", false, "Do the upgrade without pulling or taking a snapshot (after --prepare); the instance must be off")
	upgradeInstanceRootCmd.Flags().Bool("start", false, "Start the instance once it is upgraded (default: ask, or don't in quiet mode)")
	upgradeInstanceRootCmd.Flags().Bool("no-backup", false, "Upgrade without taking a snapshot first: there is then no way back")
}
