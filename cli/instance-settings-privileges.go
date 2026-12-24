package cli

import (
	"strings"

	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine/compose"
	"github.com/spf13/cobra"
)

// instance settings privileges switches the instance between minimal Linux
// privileges and the images' own settings (standard, the default). The
// level is recorded in chem_orc.yml; chemOrc writes the keys into the
// instance's compose.orc.yml.

const privilegesLong = `Run the services of an instance with minimal Linux privileges, or with the images'
own settings (standard, the default).

minimal writes into the instance's compose.orc.yml that every service drops all Linux
capabilities, may not gain new ones (no-new-privileges) and gets back only those it was
found to need. Switch it on when you want less exposure, for example after a
vulnerability in one of the images is disclosed. standard takes those keys out again.

Your compose.override.yml is merged last and has the final say. Docker Compose adds the
cap_add, cap_drop and security_opt entries there to chemOrc's: a plain
"cap_add: [NET_ADMIN]" under a service gives it one more capability; to drop fewer or to
lift no-new-privileges, tag the key "!override" (replace the list) or "!reset []" (empty
it). The status names your keys and warns what they take away.

Containers take the change when they are created again: chemOrc asks whether to restart
a running instance (--restart does it without asking, also in quiet mode).`

var privilegesInstanceCmd = &cobra.Command{
	Use:         "privileges",
	Annotations: traits(readOnly),
	Short:       "Run the services with minimal Linux privileges, or with the images' own (standard)",
	Long:        privilegesLong,
	Args:        cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		title := "Choose the privileges of " + core.CurrentInstance + ":"
		if state, err := compose.ReadPrivileges(core.CurrentInstance); err == nil {
			title = "The privileges of " + core.CurrentInstance + " are " + describePrivileges(state) + ". Choose:"
		}
		return runMenu(cmd, labeledSubItems(cmd,
			[2]string{core.PrivilegesMinimal, "minimal - drop every capability a service doesn't need"},
			[2]string{core.PrivilegesStandard, "standard - the images' own settings (default)"},
		), title)
	},
}

var privilegesMinimalCmd = &cobra.Command{
	Use:   core.PrivilegesMinimal,
	Short: "Drop every Linux capability the services don't need (written into compose.orc.yml)",
	Long:  privilegesLong,
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, _ []string) error { return setPrivileges(cmd, core.PrivilegesMinimal) },
}

var privilegesStandardCmd = &cobra.Command{
	Use:   core.PrivilegesStandard,
	Short: "Run the services with the images' own privileges (the default)",
	Long:  privilegesLong,
	Args:  cobra.NoArgs,
	RunE:  func(cmd *cobra.Command, _ []string) error { return setPrivileges(cmd, core.PrivilegesStandard) },
}

// describePrivileges is the state in a few words, for menus and status.
func describePrivileges(state compose.PrivilegesState) string {
	if state.Level == core.PrivilegesStandard {
		return core.PrivilegesStandard + " (the images' own)"
	}
	return core.PrivilegesMinimal
}

func setPrivileges(cmd *cobra.Command, level string) error {
	instanceName, err := targetInstance(cmd)
	if err != nil {
		return err
	}
	state, changed, err := compose.SetPrivileges(instanceName, level)
	if err != nil {
		return toError("failed to set the privileges of %s: %w", instanceName, err)
	}
	if level == core.PrivilegesMinimal && len(state.Services) > 0 {
		core.ZBoth.Info().Msgf("Minimal privileges for: %s.", strings.Join(state.Services, ", "))
	}
	if !changed || core.DryRun() {
		return nil
	}
	return offerRestartAfterPrivileges(cmd, instanceName)
}

// offerRestartAfterPrivileges recreates a running instance's containers,
// so that they take the new privileges: with --restart, or when the user
// agrees. Quiet mode without --restart leaves it running and logs how.
func offerRestartAfterPrivileges(cmd *cobra.Command, instanceName string) error {
	status := core.InstanceStatus(instanceName)
	if core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) != -1 {
		core.ZBoth.Info().Msgf("%s is not running: its services take the new privileges at its next start.", instanceName)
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
			if restart, err = prompter.Confirm("Restart "+instanceName+" now, so that its services take the new privileges?", true); err != nil {
				return err
			}
		}
	}
	core.ZLog.Info().Str("instance", instanceName).Str("decision", "restart after privileges").Bool("choice", restart).Str("reason", decided).
		Msgf("restart of %s after the privilege change: %t", instanceName, restart)
	if !restart {
		core.ZBoth.Info().Msgf("Restart needed: the services of %s take the new privileges after `%s restart -i %s`.", instanceName, core.CommandForCLI, instanceName)
		return nil
	}
	return restartInstance(instanceName)
}

func init() {
	for _, c := range []*cobra.Command{privilegesMinimalCmd, privilegesStandardCmd} {
		c.Flags().StringP("name", "n", "", "Name of the instance")
		c.Flags().Bool("restart", false, "Restart the instance afterwards if it is running, so that its services take the new privileges (default: ask, or no in quiet mode)")
	}
	privilegesInstanceCmd.AddCommand(privilegesMinimalCmd, privilegesStandardCmd)
}
