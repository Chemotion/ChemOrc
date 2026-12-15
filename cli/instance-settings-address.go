package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/spf13/cobra"
)

// restartInstance is engine.InstanceRestart; tests replace it.
var restartInstance = engine.InstanceRestart

// addressInstanceCmd changes the address an instance is reached at.
var addressInstanceCmd = &cobra.Command{
	Use:   "address [<url>]",
	Short: "Change the address (URL) the instance is reached at",
	Long: `Change the address of an instance, e.g. when it moves to another host name or
gets one: ` + "`address https://eln.example.org`" + `. The new address is saved in chem_orc.yml and in
the instance's compose.orc.yml (its PUBLIC_URL; behind the managed reverse proxy that is
the proxy's public address), and the proxy's configuration follows. A localhost address
carries the instance's port. A running instance reads the new address when it restarts: chemOrc
asks whether to restart it now (--restart does it without asking, also in quiet mode).`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := getTargetInstance(cmd)
		if err != nil {
			return err
		}
		address, err := resolvePositionalOrPrompt(args, 0, "Please enter the new address of "+instanceName+" (e.g. https://eln.example.org)")
		if err != nil {
			return err
		}
		if err := core.AddressValidate(address); err != nil {
			return toError("invalid address: %w", err)
		}
		if _, _, err := engine.InstanceSetAddress(instanceName, address); err != nil {
			return toError("failed to change the address: %w", err)
		}
		if core.DryRun() {
			return nil
		}
		return offerRestartAfterAddress(cmd, instanceName)
	},
}

// offerRestartAfterAddress restarts a running instance, so that it reads the
// new PUBLIC_URL: with --restart, or when the user agrees. Quiet mode without
// --restart leaves it running and logs how to restart it.
func offerRestartAfterAddress(cmd *cobra.Command, instanceName string) error {
	status := core.InstanceStatus(instanceName)
	if core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) != -1 {
		core.ZBoth.Info().Msgf("%s is not running: it uses the new address from its next start.", instanceName)
		return nil
	}
	restart, _ := cmd.Flags().GetBool("restart")
	if !cmd.Flags().Changed("restart") {
		if quietMode() {
			core.ZBoth.Info().Msgf("Restart %s to use the new address: `%s restart -i %s` (or pass --restart next time).", instanceName, core.CommandForCLI, instanceName)
			return nil
		}
		var err error
		if restart, err = prompter.Confirm("Restart "+instanceName+" now to use the new address?", true); err != nil {
			return err
		}
	}
	if !restart {
		core.ZBoth.Info().Msgf("Restart needed: %s uses the new address after `%s restart -i %s`.", instanceName, core.CommandForCLI, instanceName)
		return nil
	}
	restartInstance(instanceName)
	return nil
}

func init() {
	addressInstanceCmd.Flags().StringP("name", "n", "", "Name of the instance")
	addressInstanceCmd.Flags().Bool("restart", false, "Restart the instance afterwards if it is running, so that it uses the new address (default: ask, or no in quiet mode)")
}
