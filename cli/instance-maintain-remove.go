package cli

import (
	"strings"
	"testing"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/Chemotion/chemOrc/engine/history"
	"github.com/spf13/cobra"
)

var removeInstanceRootCmd = &cobra.Command{
	Use: "remove",
	// removing an instance was never guarded
	Annotations: traits(belowMinimum),
	Args:        cobra.NoArgs,
	Short:       "Remove an existing instance of " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if len(core.AllInstances()) == 1 {
			return toError("cannot delete the only instance; use `%s system maintain uninstall` to remove %s entirely", core.CommandForCLI, core.NameCLI)
		}
		var givenName string
		if flagChanged(cmd, "name") {
			givenName = flagVal(cmd, "name")
			if err := core.InstanceValidate(givenName); err != nil {
				return err
			}
		} else {
			var err error
			if givenName, err = selectInstanceOrError("remove"); err != nil {
				return err
			}
		}
		if givenName == core.CurrentInstance {
			return toError("cannot delete the currently selected instance; use `%s %s` to select another one first", core.CommandForCLI, switchInstanceRootCmd.Use)
		}
		force := core.ToBool(flagVal(cmd, "force"))
		// An instance docker lists no containers for counts as shut down.
		if status, shutDown := engine.InstanceShutDownStatus(givenName); !shutDown {
			core.ZBoth.Warn().Msgf("The instance %s is %s.", givenName, status)
			if !force {
				if quietMode() {
					return toError("instance %s is %s; pass --force to remove it in quiet mode", givenName, status)
				}
				f, err := prompter.Confirm("Force remove", false)
				if err != nil {
					return err
				}
				if !f {
					return errUserCancelled
				}
				force = f
			}
		}
		// Type-to-confirm guard (skipped in quiet mode and under `go test`).
		if !quietMode() && !core.DryRun() && !testing.Testing() {
			typedName, err := prompter.String(toSprintf("Type %q to confirm removal", givenName), nil)
			if err != nil {
				return err
			}
			if typedName != givenName {
				return toError("instance removal confirmation failed: name mismatch")
			}
		}
		// The backups stay (moved aside) unless --with-backups, which only an
		// interactive run takes: deleting them is never a default.
		archivesAt := ""
		if p, err := backup.PlaceOf(givenName, core.BackupKindArchive); err == nil {
			archivesAt = core.RedactSecrets(p.Location)
		}
		chosen := chosenFoldersText(core.GetInternalName(givenName))
		withBackups := core.ToBool(flagVal(cmd, "with-backups"))
		if withBackups {
			if quietMode() {
				return toError("--with-backups deletes the backups of %s for good; it is taken only interactively, not in quiet mode", givenName)
			}
			question := toSprintf("Delete the snapshots and archives of %s too? They cannot be recovered", givenName)
			if archivesAt != "" {
				question = toSprintf("Delete the snapshots and the archives in the folder of %s too? They cannot be recovered. The archives at %s are not deleted", givenName, archivesAt)
			}
			if chosen != "" {
				question += toSprintf(". The %s are not deleted", chosen)
			}
			sure, err := prompter.Confirm(question, false)
			if err != nil {
				return err
			}
			withBackups = sure
		}
		keptIn, loginsKey, err := engine.RemoveInstanceKeeping(givenName, force, withBackups)
		if err != nil {
			return err
		}
		if keptIn != "" {
			core.ZBoth.Info().Msgf("The backups of %s are kept in %s (with the archive password, if it has an archive). Delete that folder when they are no longer needed.", givenName, keptIn)
			if archivesAt != "" {
				core.ZBoth.Info().Msgf("Its archives are at %s, not in that folder: they stay there, with the logins in that folder; %s deletes nothing at %s.", archivesAt, core.NameCLI, archivesAt)
			}
		}
		if loginsKey != "" {
			core.ZBoth.Info().Msg(engine.RemoteLoginsKeptNotice(givenName, loginsKey))
		}
		if chosen != "" {
			core.ZBoth.Info().Msgf("The %s stay where they are: %s never deletes a folder chosen for backups. Delete it yourself when they are no longer needed.", chosen, core.NameCLI)
		}
		offerHistoryPrune(givenName)
		return nil
	},
}

// chosenFoldersText names the folders chosen for the backups of the
// instance whose internal name is internal ("snapshots in X and archives
// in Y"); "" when it keeps them in its own folder.
func chosenFoldersText(internal string) string {
	chosen := core.ChosenBackupFolders(internal)
	var parts []string
	for _, kind := range []string{core.BackupKindSnapshot, core.BackupKindArchive} {
		if folder := chosen[kind]; folder != "" {
			parts = append(parts, toSprintf("%ss in %s", kind, folder))
		}
	}
	return strings.Join(parts, " and ")
}

// offerHistoryPrune asks, interactively only, whether to prune the history
// of chemOrc's files after an instance was removed: the history still holds
// its compose.orc.yml with the secret keys.
func offerHistoryPrune(givenName string) {
	if quietMode() || core.DryRun() || !history.HistoryEnabled() || !history.HistoryRepoExists() {
		return
	}
	prune, err := prompter.Confirm(toSprintf("The history of chemOrc's files still holds the files of %s, including its secret keys. Prune the history now (it then starts again from the current state)?", givenName), false)
	if err != nil || !prune {
		return
	}
	if err := history.HistoryPrune(historyIface()); err != nil {
		core.ZBoth.Warn().Err(err).Msg("Pruning the history failed; the instance is removed. Try `system history prune` later.")
	}
}

func init() {
	removeInstanceRootCmd.Flags().StringP("name", "n", "", "name of the instance to remove")
	removeInstanceRootCmd.Flags().Bool("force", false, "force remove an instance (very risky)")
	removeInstanceRootCmd.Flags().Bool("with-backups", false, "also delete the instance's snapshots and archives (interactive only; by default they are kept in instances/<name>.removed-<date>/; folders chosen for them are never deleted, nor what is at a remote place; what the backups that stay need, remote logins, archive password and backup keys, stays in the credentials file)")
}
