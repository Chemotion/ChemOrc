package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

var restartRootCmd = &cobra.Command{
	Use:   "restart [-i <instance_name>]",
	Args:  cobra.NoArgs,
	Short: "Restart the selected instance of " + core.NameProject,
	RunE: func(cmd *cobra.Command, _ []string) error {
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
