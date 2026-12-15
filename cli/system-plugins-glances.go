package cli

import (
	"github.com/Chemotion/chemOrc/engine/glances"
	"github.com/spf13/cobra"
)

var glancesRootCmd = webToolCmd(glances.Tool, "Manage the System Dashboard (Glances): how busy this machine is", "set up the System Dashboard: processor, memory, disks, processes and containers of this machine", glancesConfigureCmd)

var glancesConfigureCmd = &cobra.Command{
	Use:   "configure",
	Args:  cobra.NoArgs,
	Short: "Set up the System Dashboard",
	Long: `Set up the System Dashboard (Glances): how busy this machine's processor, memory,
disks and network are, which processes and containers run, and what the sensors
say. It only shows; it can't change anything.

chemOrc's dashboard shows it, behind its sign-in. Everyone who can sign in there
sees how the machine's processes were started, which can contain a password.

With Docker Desktop it shows the virtual machine that Docker runs in, and no
network.`,
	RunE: func(cmd *cobra.Command, _ []string) error {
		port, err := webToolPort(cmd, glances.Tool)
		if err != nil {
			return err
		}
		return configureWebTool(cmd, glances.Tool, func() error { return glances.Configure(port) })
	},
}

func init() { webToolFlags(glancesConfigureCmd, glances.Tool) }
