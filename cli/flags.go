package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/spf13/cobra"
)

// flagChanged checks if a flag is registered and changed on the command.
func flagChanged(cmd *cobra.Command, flagName string) bool {
	if cmd == nil {
		return false
	}
	flag := cmd.Flag(flagName)
	return flag != nil && flag.Changed
}

// flagVal returns the string value of the flag if registered, otherwise empty string.
func flagVal(cmd *cobra.Command, flagName string) string {
	if cmd == nil {
		return ""
	}
	flag := cmd.Flag(flagName)
	if flag == nil {
		return ""
	}
	return flag.Value.String()
}

// invalidBackupType refuses a --type that is no kind of backup.
func invalidBackupType(typeFlag string) error {
	return toError("invalid --type %q: must be '%s' or '%s'", typeFlag, core.BackupKindSnapshot, core.BackupKindArchive)
}

// backupTypeFlag is the --type of the backup commands: "" when it is not
// given, else core.BackupKindSnapshot or core.BackupKindArchive.
func backupTypeFlag(cmd *cobra.Command) (string, error) {
	typeFlag := flagVal(cmd, "type")
	if typeFlag != "" && typeFlag != core.BackupKindSnapshot && typeFlag != core.BackupKindArchive {
		return "", invalidBackupType(typeFlag)
	}
	return typeFlag, nil
}

// warnIfSelectedInstanceIgnored returns a PersistentPreRunE that warns (does
// not error) if -i/--selected-instance was passed under a command tree where
// instance selection has no meaning. Attach directly to a tree's root command
// so it fires for the bare tree AND every descendant subcommand alike (cobra's
// EnableTraverseRunHooks means persistent hooks run for every command in the
// invocation chain, not just the nearest one).
//
// usesSelection names the commands below treeName (paths as commandPath gives
// them) that do read -i: no warning for those.
func warnIfSelectedInstanceIgnored(treeName string, usesSelection ...string) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		for _, path := range usesSelection {
			if commandPath(cmd) == path {
				return nil
			}
		}
		if flagChanged(cmd, "selected-instance") {
			core.ZBoth.Warn().Msgf("You used `-i`/`--selected-instance`. It has no effect on `%s %s` commands.", core.CommandForCLI, treeName)
		}
		return nil
	}
}

// flagOn is whether a bool flag was given and is true: --off=false is given
// but not on.
func flagOn(cmd *cobra.Command, flagName string) bool {
	if !flagChanged(cmd, flagName) {
		return false
	}
	on, err := cmd.Flags().GetBool(flagName)
	return err == nil && on
}
