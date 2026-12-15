package cli

import (
	"github.com/Chemotion/chemOrc/engine/dozzle"
	"github.com/spf13/cobra"
)

var dozzleAdvancedRootCmd = webToolCmd(dozzle.Tool, "Manage Dozzle log viewer", "setup Dozzle - a docker logs monitoring tool", dozzleConfigureCmd)

var dozzleConfigureCmd = &cobra.Command{
	Use:   "configure",
	Args:  cobra.NoArgs,
	Short: "Set up Dozzle parameters",
	RunE: func(cmd *cobra.Command, _ []string) error {
		port, err := webToolPort(cmd, dozzle.Tool)
		if err != nil {
			return err
		}
		scopeAll, _ := cmd.Flags().GetBool("scope-all")
		scopeChemOrc := !scopeAll
		if !flagChanged(cmd, "scope-all") && !quietMode() {
			if scopeChemOrc, err = prompter.Confirm("Scope logs to chemOrc managed containers only?", true); err != nil {
				return err
			}
		}
		return configureWebTool(cmd, dozzle.Tool, func() error { return dozzle.ConfigureDozzle(port, scopeChemOrc) })
	},
}

func init() {
	webToolFlags(dozzleConfigureCmd, dozzle.Tool)
	dozzleConfigureCmd.Flags().Bool("scope-all", false, "Show logs from all containers, not just chemOrc-managed ones (default: chemOrc only)")
}
