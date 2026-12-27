package cli

import (
	"github.com/Chemotion/chemOrc/core"
	"github.com/Chemotion/chemOrc/engine"
	"github.com/Chemotion/chemOrc/engine/proxy"
	"github.com/spf13/cobra"
)

// The proxy routing of one instance: chemOrc's reverse proxy routes every
// instance with a public host name, unless the instance is kept out
// (core.NoProxyKey); then it is reached at its own port. `address` changes
// it with --route and --no-route; `instance new fresh` starts one out with
// --no-proxy.
const (
	flagRoute   = "route"
	flagNoRoute = "no-route"
	flagNoProxy = "no-proxy"
)

// setProxyRouting is engine.InstanceSetProxyRouting; tests replace it.
var setProxyRouting = engine.InstanceSetProxyRouting

// offerRestartFor recreates a running instance's containers after a change of
// its networks or privileges (change), so that its services do what the change
// is for (effect, such as "join their networks"): with --restart, or when the
// user agrees. Quiet mode without --restart leaves it running and logs how.
func offerRestartFor(cmd *cobra.Command, instanceName, effect, change string) error {
	status := core.InstanceStatus(instanceName)
	if core.ElementInSlice(status, &[]string{core.StatusExited, core.StatusCreated}) != -1 {
		core.ZBoth.Info().Msgf("%s is not running: its services %s at its next start.", instanceName, effect)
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
			if restart, err = prompter.Confirm("Restart "+instanceName+" now, so that its services "+effect+"?", true); err != nil {
				return err
			}
		}
	}
	core.ZLog.Info().Str("instance", instanceName).Str("decision", "restart after "+change+" change").Bool("choice", restart).Str("reason", decided).
		Msgf("restart of %s after the %s change: %t", instanceName, change, restart)
	if !restart {
		core.ZBoth.Info().Msgf("Restart needed: the services of %s %s after `%s restart -i %s`.", instanceName, effect, core.CommandForCLI, instanceName)
		return nil
	}
	return restartInstance(instanceName)
}

// restartInstance is engine.InstanceRestart; tests replace it.
var restartInstance = engine.InstanceRestart

// addressInstanceCmd changes the address an instance is reached at.
var addressInstanceCmd = &cobra.Command{
	Use:   "address [<url>]",
	Short: "Change the address (URL) the instance is reached at, and whether the reverse proxy routes it",
	Long: `Change the address of an instance, e.g. when it moves to another host name or
gets one: ` + "`address https://eln.example.org`" + `. The new address is saved in chem_orc.yml and in
the instance's compose.orc.yml (its PUBLIC_URL; behind the managed reverse proxy that is
the proxy's public address), and the proxy's configuration follows. A localhost address
carries the instance's port. A running instance reads the new address when it restarts: chemOrc
asks whether to restart it now (--restart does it without asking, also in quiet mode).

The managed reverse proxy routes every instance with a public host name; --no-route keeps this one
out of it (it is reached at its own port, at its address) and --route routes it again. Either
flag alone leaves the address as it is; asked interactively, the question comes after the address
when a proxy is set up.`,
	Args: cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		instanceName, err := targetInstance(cmd)
		if err != nil {
			return err
		}
		routing, err := routingFlag(cmd)
		if err != nil {
			return err
		}
		var address string
		switch {
		case len(args) > 0 && args[0] != "":
			address = args[0]
		case routing != nil:
			// only the routing changes
		case quietMode():
			return toError("required value not provided: expected 1 positional argument(s), or --%s or --%s, in quiet mode", flagRoute, flagNoRoute)
		default:
			if address, err = promptAddress("Please enter the new address of " + instanceName + " (e.g. https://eln.example.org)"); err != nil {
				return err
			}
		}
		changed := false
		if address != "" {
			if err := core.AddressValidate(address); err != nil {
				return toError("invalid address: %w", err)
			}
			if _, _, err := engine.InstanceSetAddress(instanceName, address); err != nil {
				return toError("failed to change the address: %w", err)
			}
			changed = true
		}
		if routing == nil && len(args) == 0 && !quietMode() {
			if routing, err = askRouting(instanceName); err != nil {
				return err
			}
		}
		if routing != nil {
			if _, ok := proxy.ReadProxySettings(); !ok {
				core.ZBoth.Info().Msg("No reverse proxy is set up: the routing applies once one is (`system plugins proxy configure`).")
			}
			before := core.InstanceNoProxy(instanceName)
			publicURL, err := setProxyRouting(instanceName, *routing)
			if err != nil {
				return toError("failed to change the proxy routing: %w", err)
			}
			if before == *routing {
				changed = true
				core.ZBoth.Info().Msgf("%s is reached at %s.", instanceName, publicURL)
			}
		}
		if core.DryRun() || !changed {
			return nil
		}
		return offerRestartAfterAddress(cmd, instanceName)
	},
}

// routingFlag is the routing --route or --no-route asks for (--route=false
// is --no-route, and the other way round); nil when neither is given.
func routingFlag(cmd *cobra.Command) (*bool, error) {
	route, noRoute := flagChanged(cmd, flagRoute), flagChanged(cmd, flagNoRoute)
	switch {
	case route && noRoute:
		return nil, toError("give --%s or --%s, not both", flagRoute, flagNoRoute)
	case route:
		return new(flagOn(cmd, flagRoute)), nil
	case noRoute:
		return new(!flagOn(cmd, flagNoRoute)), nil
	}
	return nil, nil
}

// askRouting asks, when a proxy is set up, whether it routes the instance;
// nil when there is nothing to ask.
func askRouting(instanceName string) (*bool, error) {
	settings, ok := proxy.ReadProxySettings()
	if !ok {
		return nil, nil
	}
	routed, err := prompter.Confirm("Reach "+instanceName+" through the reverse proxy ("+settings.Type+")? No: at its own port", !core.InstanceNoProxy(instanceName))
	if err != nil {
		return nil, err
	}
	return &routed, nil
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
	return restartInstance(instanceName)
}

func init() {
	addressInstanceCmd.Flags().StringP("name", "n", "", "Name of the instance")
	addressInstanceCmd.Flags().Bool(flagRoute, false, "Route the instance through the reverse proxy (the default for an address with a public host name)")
	addressInstanceCmd.Flags().Bool(flagNoRoute, false, "Keep the instance out of the reverse proxy: it is reached at its own port")
	addressInstanceCmd.Flags().Bool("restart", false, "Restart the instance afterwards if it is running, so that it uses the new address (default: ask, or no in quiet mode)")
}
