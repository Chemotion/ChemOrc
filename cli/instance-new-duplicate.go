package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/backup"
	"github.com/spf13/cobra"
)

var duplicateInstanceRootCmd = &cobra.Command{
	Use:         "duplicate",
	Annotations: traits(readOnly),
	Args:        cobra.NoArgs,
	Short:       "Duplicate an instance of " + core.NameCLI + " (local/remote)",
	RunE: func(cmd *cobra.Command, args []string) error {
		// runMenu appends back/exit and re-dispatches the choice through cobra;
		// in quiet mode it errors out with a usage hint instead of prompting.
		return runMenu(cmd, subItems(cmd, "local", "remote"), "Choose local or remote duplication:")
	},
}

var duplicateLocalCmd = &cobra.Command{
	Use:         "local",
	Annotations: traits(namesNewInstance),
	Args:        cobra.NoArgs,
	Short:       "Duplicate an instance of " + core.NameCLI + " on this host",
	RunE: func(cmd *cobra.Command, _ []string) error {
		duplicateName, err := resolveString(cmd, "name", "Please enter the name of the new duplicate instance", newInstanceValidate)
		if err != nil {
			return err
		}
		includeExternal, err := resolveIncludeExternal(cmd)
		if err != nil {
			return err
		}
		if err := ensureOwnBackupKey(cmd, core.CurrentInstance); err != nil {
			return err
		}
		if err := engine.InstanceDuplicate(core.CurrentInstance, duplicateName, includeExternal); err != nil {
			return toError("failed to duplicate instance: %w", err)
		}
		return offerStart(cmd, duplicateName, startNewQuestion)
	},
}

// resolveIncludeExternal resolves whether to include the instance folder
// (its configuration) in a duplicate: the --external flag if set,
// otherwise an interactive confirm defaulting to yes (this is a full copy,
// unlike `instance backup restore`'s overwrite-an-existing-instance flow, which
// defaults the same question to no) - quiet mode with no flag falls back to
// that same default.
func resolveIncludeExternal(cmd *cobra.Command) (bool, error) {
	if flagChanged(cmd, "external") {
		return core.ToBool(flagVal(cmd, "external")), nil
	}
	return resolveConfirm("Include the configuration of the instance (its folder: .env, shared/, services/) in this duplicate?", true)
}

// ensureOwnBackupKey: a duplicate restores a snapshot it has just taken,
// encrypted when the instance's backups are; its key must be here.
func ensureOwnBackupKey(cmd *cobra.Command, givenName string) error {
	if s := backup.GetEncryptionStatus(givenName); s.Enabled && s.KeyID != "" {
		return ensureBackupKeys(cmd, []string{s.KeyID})
	}
	return ensureBackupKeys(cmd, nil)
}

// startNewQuestion is asked after a duplicate or a rollback made a new instance.
const startNewQuestion = "Start the new instance now?"

func init() {
	duplicateInstanceRootCmd.AddCommand(duplicateLocalCmd)
	duplicateInstanceRootCmd.AddCommand(duplicateRemoteCmd)

	addKeyFileFlag(duplicateLocalCmd)
	addKeyFileFlag(duplicateRemoteCmd)
	duplicateLocalCmd.Flags().StringP("name", "n", "", "Name for the new duplicate instance")
	duplicateLocalCmd.Flags().Bool("start", false, "Start the new instance after the copy (default: ask, or no in quiet mode)")
	duplicateLocalCmd.Flags().Bool("external", false, "Include the instance folder (configuration: .env, shared/, services/) and its configuration keys in the duplicate (asked when not given; included in quiet mode)")
}
