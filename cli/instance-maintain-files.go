package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var maintainFilesCmd = &cobra.Command{
	Use:         "files",
	Annotations: traits(readOnly),
	Short:       "Copy files or directories between the host and an instance (in/out)",
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		// runMenu appends back/exit and re-dispatches the choice through cobra;
		// in quiet mode it errors out with a usage hint instead of prompting.
		return runMenu(cmd, subItems(cmd, "in", "out"), "Choose a copy direction:")
	},
}

var instanceFilesInCmd = &cobra.Command{
	Use:   "in <host-src-path> <instance-dest-path>",
	Short: "Copy a file or directory from the host system into an instance folder",
	Args:  cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		givenName, err := filesInstance(cmd, "Enter the name of the instance to copy into")
		if err != nil {
			return err
		}
		hostSrc, err := resolvePositionalOrPrompt(args, 0, "Enter the host source path:")
		if err != nil {
			return err
		}
		instanceDest, err := resolvePositionalOrPrompt(args, 1, "Enter the destination path inside the instance:")
		if err != nil {
			return err
		}

		if err := engine.CopyIntoInstance(givenName, hostSrc, instanceDest); err != nil {
			return toError("failed to copy file into instance: %w", err)
		}
		core.ShowDone("Successfully copied %s to %s inside instance %s", "copy %s to %s inside instance %s", hostSrc, instanceDest, givenName)
		return nil
	},
}

var instanceFilesOutCmd = &cobra.Command{
	Use:         "out <instance-src-path> <host-dest-path>",
	Annotations: traits(readOnly),
	Short:       "Copy a file or directory from an instance folder to the host system",
	Args:        cobra.MaximumNArgs(2),
	RunE: func(cmd *cobra.Command, args []string) error {
		givenName, err := filesInstance(cmd, "Enter the name of the instance to copy out of")
		if err != nil {
			return err
		}
		instanceSrc, err := resolvePositionalOrPrompt(args, 0, "Enter the source path inside the instance:")
		if err != nil {
			return err
		}
		hostDest, err := resolvePositionalOrPrompt(args, 1, "Enter the host destination path:")
		if err != nil {
			return err
		}

		if err := engine.CopyOutInstance(givenName, instanceSrc, hostDest); err != nil {
			return toError("failed to copy file out of instance: %w", err)
		}
		core.ShowDone("Successfully copied %s from instance %s to %s", "copy %s from instance %s to %s", instanceSrc, givenName, hostDest)
		return nil
	},
}

// filesInstance is the instance to copy into or out of: the one --name or -i
// names, else the one an interactive run is asked for. The pre-run has only
// seen the selected instance, so the ELN minimum is checked here again.
func filesInstance(cmd *cobra.Command, question string) (givenName string, err error) {
	if !flagChanged(cmd, "name") && flagChanged(cmd, "selected-instance") {
		givenName, err = targetInstance(cmd)
	} else {
		givenName, err = resolveString(cmd, "name", question, instanceValidate)
	}
	if err != nil {
		return "", err
	}
	return givenName, refuseBelowMinimumELN(cmd.Root(), commandPath(cmd), givenName)
}

func init() {
	instanceFilesInCmd.Flags().StringP("name", "n", "", "name of the instance to copy into")
	instanceFilesOutCmd.Flags().StringP("name", "n", "", "name of the instance to copy out of")
	maintainFilesCmd.AddCommand(instanceFilesInCmd, instanceFilesOutCmd)

}
