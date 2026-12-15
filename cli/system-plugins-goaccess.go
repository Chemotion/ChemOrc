package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/goaccess"
	"github.com/spf13/cobra"
)

var goaccessRootCmd = webToolCmd(goaccess.Tool, "Manage the Network Dashboard (GoAccess): who visits the instances", "set up the Network Dashboard: who visits, from the reverse proxy's log", goaccessConfigureCmd)

var goaccessConfigureCmd = &cobra.Command{
	Use:   "configure",
	Args:  cobra.NoArgs,
	Short: "Set up the Network Dashboard",
	Long: `Set up the Network Dashboard (GoAccess): how many people visit the instances,
when, and which pages they open, read from the reverse proxy's log. It can be
set up before there is a reverse proxy: it shows the visits as soon as one runs,
and keeps working when the proxy's type changes.

The last part of each visitor's address is left out (--full-addresses keeps it).
chemOrc's dashboard shows it, behind its sign-in.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		port, err := webToolPort(cmd, goaccess.Tool)
		if err != nil {
			return err
		}
		anonymize := goaccess.Anonymizes()
		if flagChanged(cmd, "full-addresses") {
			full, _ := cmd.Flags().GetBool("full-addresses")
			anonymize = !full
		} else if !quietMode() {
			if anonymize, err = prompter.Confirm("Leave out the last part of each visitor's address (IP)?", anonymize); err != nil {
				return err
			}
		}
		if err := configureWebTool(cmd, goaccess.Tool, func() error { return goaccess.Configure(port, anonymize) }); err != nil {
			return err
		}
		if !core.ProxyCompanion.IsConfigured() {
			core.ZBoth.Info().Msgf("There is no reverse proxy yet: the %s shows its visits as soon as one runs (`%s system plugins proxy configure`).", core.GoAccessTitle, core.CommandForCLI)
		}
		return nil
	},
}

func init() {
	webToolFlags(goaccessConfigureCmd, goaccess.Tool)
	goaccessConfigureCmd.Flags().Bool("full-addresses", false, "Store and show the visitors' full addresses (default: without the last part)")
}
