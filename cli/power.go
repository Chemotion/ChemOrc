package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// requireAnInstance is the answer of a command that acts on an instance when
// there is none yet.
func requireAnInstance() error {
	if len(core.SettledInstances()) == 0 {
		return toError("no instances found to manage; create one first with `%s instance new fresh`", core.CommandForCLI)
	}
	return nil
}

var restartRootCmd = &cobra.Command{
	Use:   "restart [-i <instance_name>]",
	Args:  cobra.NoArgs,
	Short: "Restart the selected instance of " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := requireAnInstance(); err != nil {
			return err
		}
		if err := retiredRefusal(cmd, core.CurrentInstance); err != nil {
			return err
		}
		engine.InstanceRestart(core.CurrentInstance)
		return nil
	},
}

var onRootCmd = &cobra.Command{
	Use:   "on [-i <instance_name>]",
	Args:  cobra.NoArgs,
	Short: "Start the selected instance of " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
		if err := requireAnInstance(); err != nil {
			return err
		}
		if err := retiredRefusal(cmd, core.CurrentInstance); err != nil {
			return err
		}
		engine.InstanceStart(core.CurrentInstance)
		return nil
	},
}

var offRootCmd = &cobra.Command{
	Use:   "off [-i <instance_name>]",
	Args:  cobra.NoArgs,
	Short: "Stop the selected instance of " + core.NameProject,
	RunE: func(_ *cobra.Command, _ []string) error {
		if err := requireAnInstance(); err != nil {
			return err
		}
		engine.InstanceStop(core.CurrentInstance)
		return nil
	},
}

func init() {
	rootCmd.AddCommand(onRootCmd)
	rootCmd.AddCommand(offRootCmd)
	rootCmd.AddCommand(restartRootCmd)
	for _, c := range []*cobra.Command{onRootCmd, restartRootCmd} {
		c.Flags().Bool("force-retired", false, "Turn a retired instance on (one a restore replaced; quiet mode refuses without this)")
	}
}
