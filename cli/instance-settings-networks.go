package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/spf13/cobra"
)

// instance settings networks switches the networks of an instance between
// compose.yml's one shared network (the default) and one network per link
// of chemOrc's link table (per-link, opt-in): instances.<name>.networks in
// chem_orc.yml, and compose.orc.yml generated from it.

const networksLong = `Put the services of an instance on one shared network (shared, the default: as the
ELN release's compose.yml does), or give each pair of services that talk to each other a
network of their own (per-link).

With per-link, a service reaches only the services it needs: eln and worker reach the
database, spectra, the converter, Ketcher and Indigo; eln also pdftext; spectra reaches
msconvert. The database, Ketcher, Indigo, pdftext and msconvert get no internet access;
eln, worker, spectra (NMR prediction) and the converter keep it. A compromised companion
service can then reach far less. Each instance uses about eight Docker networks instead
of one: with Docker's default address pools (room for about 30 networks) set
default-address-pools in Docker's daemon.json before you switch it on for many instances.
A network or network_mode your compose.override.yml sets for a service is in the way:
per-link is refused while one is tagged !override or !reset.

Containers take the change when they are created again: chemOrc asks whether to restart
a running instance (--restart does it without asking, also in quiet mode).`

var networksInstanceCmd = &cobra.Command{
	Use: "networks",
	// a menu: the choice is checked on its own
	Annotations: traits(readOnly),
	Short:       "Put the services on one shared network (default) or on one network per link",
	Long:        networksLong,
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		title := "The networks of " + core.CurrentInstance + " are " + core.InstanceNetworks(core.CurrentInstance) + ". Choose:"
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{core.NetworksShared, "shared - one network for all services (default)"},
			[2]string{core.NetworksPerLink, "per-link - a network per pair of services that talk"},
		), title)
	},
}

var networksSharedCmd = &cobra.Command{
	Use:   core.NetworksShared,
	Short: "Put all services on the one network of compose.yml (the default)",
	Long:  networksLong,
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, _ []string) error { return setNetworks(cmd, core.NetworksShared) },
}

var networksPerLinkCmd = &cobra.Command{
	Use:   core.NetworksPerLink,
	Short: "Give each pair of services that talk a network of their own",
	Long:  networksLong,
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, _ []string) error { return setNetworks(cmd, core.NetworksPerLink) },
}

func setNetworks(cmd *cobra.Command, mode string) error {
	instanceName, err := targetInstance(cmd)
	if err != nil {
		return err
	}
	changed, err := compose.SetNetworks(instanceName, mode)
	if err != nil {
		return toError("failed to set the networks of %s: %w", instanceName, err)
	}
	if !changed {
		core.ZBoth.Info().Msgf("The networks of %s are %s already.", instanceName, mode)
		return nil
	}
	core.ShowDone("The networks of %s are now %s.", "make the networks of %s %s", instanceName, mode)
	if core.DryRun() {
		return nil
	}
	return offerRestartAfterNetworks(cmd, instanceName)
}

// offerRestartAfterNetworks recreates a running instance's containers, so
// that they join their new networks: with --restart, or when the user
// agrees. Quiet mode without --restart leaves it running and logs how.
func offerRestartAfterNetworks(cmd *cobra.Command, instanceName string) error {
	status := core.InstanceStatus(instanceName)
	if core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) != -1 {
		core.ZBoth.Info().Msgf("%s is not running: its services join their networks at its next start.", instanceName)
		return nil
	}
	restart, _ := cmd.Flags().GetBool("restart")
	decided := "flag"
	if !cmd.Flags().Changed("restart") {
		decided = "asked"
		if quietMode() {
			decided = "quiet default"
		} else {
			var err error
			if restart, err = prompter.Confirm("Restart "+instanceName+" now, so that its services join their networks?", true); err != nil {
				return err
			}
		}
	}
	core.ZLog.Info().Str("instance", instanceName).Str("decision", "restart after networks").Bool("choice", restart).Str("reason", decided).
		Msgf("restart of %s after the networks change: %t", instanceName, restart)
	if !restart {
		core.ZBoth.Info().Msgf("Restart needed: the services of %s join their networks after `%s restart -i %s`.", instanceName, core.CommandForCLI, instanceName)
		return nil
	}
	return restartInstance(instanceName)
}

func init() {
	for _, c := range []*cobra.Command{networksSharedCmd, networksPerLinkCmd} {
		c.Flags().StringP("name", "n", "", "Name of the instance")
		c.Flags().Bool("restart", false, "Restart the instance afterwards if it is running, so that its services join their networks (default: ask, or no in quiet mode)")
	}
	networksInstanceCmd.AddCommand(networksSharedCmd, networksPerLinkCmd)
	instanceSettingsCmd.AddCommand(networksInstanceCmd)
}
