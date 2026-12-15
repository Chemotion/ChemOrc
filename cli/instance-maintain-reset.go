package cli

import (
	"flag"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var resetInstanceRootCmd = &cobra.Command{
	Use:   "reset",
	Args:  cobra.NoArgs,
	Short: "Reset the ELN's code: re-create the app volume from its image; its data stays",
	Long: `Removes the app volume of the instance (the ELN's code, eln and worker,
and with them any local patches) and re-creates its containers. The ELN's code comes back
from the ELN's image the next time the instance starts. The database, attachments, spectra,
settings, compose files and backups are kept.

The instance must be off (Exited or Created); reset stops nothing itself. You are asked to
type the instance's name to confirm (not in quiet mode). With --dry-run it only says what
it would do.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if _, shutDown := engine.InstanceShutDownStatus(core.CurrentInstance); !shutDown {
			return toError("cannot reset an instance that is not Exited or Created")
		}
		if !quietMode() && !core.DryRun() && flag.Lookup("test.v") == nil {
			typedName, err := prompter.String(toSprintf("Type %q to confirm reset", core.CurrentInstance), nil)
			if err != nil {
				return err
			}
			if typedName != core.CurrentInstance {
				return toError("instance reset confirmation failed: name mismatch")
			}
		}
		if err := engine.ResetInstance(core.CurrentInstance); err != nil {
			return toError("failed to reset the instance called %s: %w", core.CurrentInstance, err)
		}
		core.ShowDone("Successfully reset the instance called %s.", "", core.CurrentInstance)
		return nil
	},
}

func init() {
}
